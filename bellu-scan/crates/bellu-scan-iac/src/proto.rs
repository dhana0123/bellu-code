//! Protocol Buffers (`.proto`) loader for gRPC service definitions
//! (Requirement 24.10, task 21.52). Own tokenizer and a lenient parser: a
//! construct it does not understand is skipped, never fatal.
//!
//! Shape of the value:
//! `{ "syntax", "package", "imports": [{"path"}], "options": {name: value},
//!   "messages": [{"name", "fields": [{"name", "type", "label", "number",
//!   "options": {name: value}, "in_oneof"}]}], "enums": [{"name", "values":
//!   [{"name", "number"}]}], "services": [{"name", "rpcs": [{"name",
//!   "request", "response", "client_streaming", "server_streaming"}]}] }`.
//! Nested messages and enums are flattened with dotted names. Every entry has
//! a span under its pointer (`/messages/0/fields/1`).
use serde_json::{Map, Value, json};

use crate::span::{Span, SpanIndex};

const MAX_DEPTH: usize = 32;

#[derive(Debug, Clone, PartialEq)]
enum T {
    Id(String),
    Num(String),
    Str(String),
    Sym(char),
}

#[derive(Debug, Clone)]
struct Tok {
    t: T,
    line: usize,
}

fn lex(text: &str) -> Vec<Tok> {
    let chars: Vec<char> = text.chars().collect();
    let mut out = Vec::new();
    let mut i = 0;
    let mut line = 1;
    while i < chars.len() {
        let c = chars[i];
        if c == '\n' {
            line += 1;
            i += 1;
        } else if c.is_whitespace() {
            i += 1;
        } else if c == '/' && chars.get(i + 1) == Some(&'/') {
            while i < chars.len() && chars[i] != '\n' {
                i += 1;
            }
        } else if c == '/' && chars.get(i + 1) == Some(&'*') {
            i += 2;
            while i < chars.len() && !(chars[i] == '*' && chars.get(i + 1) == Some(&'/')) {
                if chars[i] == '\n' {
                    line += 1;
                }
                i += 1;
            }
            i = (i + 2).min(chars.len());
        } else if c == '"' || c == '\'' {
            let start = line;
            let mut s = String::new();
            i += 1;
            while i < chars.len() && chars[i] != c && chars[i] != '\n' {
                if chars[i] == '\\' && i + 1 < chars.len() {
                    i += 1;
                }
                s.push(chars[i]);
                i += 1;
            }
            i += 1;
            out.push(Tok {
                t: T::Str(s),
                line: start,
            });
        } else if c.is_ascii_digit()
            || (c == '-' && chars.get(i + 1).is_some_and(char::is_ascii_digit))
        {
            let mut s = String::from(c);
            i += 1;
            while i < chars.len() && (chars[i].is_ascii_alphanumeric() || chars[i] == '.') {
                s.push(chars[i]);
                i += 1;
            }
            out.push(Tok { t: T::Num(s), line });
        } else if c.is_alphabetic()
            || c == '_'
            || (c == '.'
                && chars
                    .get(i + 1)
                    .is_some_and(|n| n.is_alphabetic() || *n == '_'))
        {
            let mut s = String::from(c);
            i += 1;
            while i < chars.len()
                && (chars[i].is_alphanumeric() || chars[i] == '_' || chars[i] == '.')
            {
                s.push(chars[i]);
                i += 1;
            }
            out.push(Tok { t: T::Id(s), line });
        } else {
            out.push(Tok { t: T::Sym(c), line });
            i += 1;
        }
    }
    out
}

struct Parser {
    toks: Vec<Tok>,
    i: usize,
    last_line: usize,
    messages: Vec<Value>,
    enums: Vec<Value>,
    spans: SpanIndex,
}

fn span(start: usize, end: usize) -> Span {
    Span {
        file: None,
        start,
        end: end.max(start),
    }
}

impl Parser {
    fn peek(&self) -> Option<&T> {
        self.toks.get(self.i).map(|t| &t.t)
    }

    fn line(&self) -> usize {
        self.toks.get(self.i).map_or(self.last_line, |t| t.line)
    }

    fn prev_line(&self) -> usize {
        self.i
            .checked_sub(1)
            .and_then(|j| self.toks.get(j))
            .map_or(self.last_line, |t| t.line)
    }

    fn eat_sym(&mut self, c: char) -> bool {
        if self.peek() == Some(&T::Sym(c)) {
            self.i += 1;
            true
        } else {
            false
        }
    }

    fn eat_id(&mut self) -> Option<String> {
        if let Some(T::Id(s)) = self.peek() {
            let s = s.clone();
            self.i += 1;
            Some(s)
        } else {
            None
        }
    }

    /// Skip to the end of a statement: a `;`, or a balanced `{ ... }` block.
    fn skip_statement(&mut self) {
        let mut depth = 0usize;
        while let Some(t) = self.peek().cloned() {
            self.i += 1;
            match t {
                T::Sym('{') => depth += 1,
                T::Sym('}') => {
                    depth = depth.saturating_sub(1);
                    if depth == 0 {
                        return;
                    }
                }
                T::Sym(';') if depth == 0 => return,
                _ => {}
            }
        }
    }

    fn text(t: &T) -> String {
        match t {
            T::Id(s) | T::Num(s) | T::Str(s) => s.clone(),
            T::Sym(c) => c.to_string(),
        }
    }

    /// `[a = b, (c).d = "x"]` after the opening bracket was seen.
    fn options(&mut self) -> Map<String, Value> {
        let mut out = Map::new();
        let (mut name, mut val, mut in_val) = (String::new(), String::new(), false);
        let mut depth = 0usize;
        let flush = |name: &mut String, val: &mut String, out: &mut Map<String, Value>| {
            if !name.is_empty() {
                out.insert(std::mem::take(name), Value::String(std::mem::take(val)));
            }
            val.clear();
        };
        while let Some(t) = self.peek().cloned() {
            self.i += 1;
            match t {
                T::Sym(']') if depth == 0 => break,
                T::Sym(',') if depth == 0 => {
                    flush(&mut name, &mut val, &mut out);
                    in_val = false;
                }
                T::Sym('=') if depth == 0 && !in_val => in_val = true,
                T::Sym(c @ ('{' | '(')) => {
                    depth += 1;
                    if in_val { val.push(c) } else { name.push(c) }
                }
                T::Sym(c @ ('}' | ')')) => {
                    depth = depth.saturating_sub(1);
                    if in_val { val.push(c) } else { name.push(c) }
                }
                other => {
                    let s = Self::text(&other);
                    if in_val {
                        val.push_str(&s)
                    } else {
                        name.push_str(&s)
                    }
                }
            }
        }
        flush(&mut name, &mut val, &mut out);
        out
    }

    /// One field statement; the cursor is on its first token.
    fn field(&mut self, in_oneof: bool) -> Option<Value> {
        let first = self.line();
        let mut label = String::new();
        if let Some(T::Id(s)) = self.peek()
            && matches!(s.as_str(), "repeated" | "optional" | "required")
        {
            label = s.clone();
            self.i += 1;
        }
        let ty = if self.peek() == Some(&T::Id("map".into()))
            && self.toks.get(self.i + 1).map(|t| &t.t) == Some(&T::Sym('<'))
        {
            self.i += 2;
            let mut s = String::from("map<");
            while let Some(t) = self.peek().cloned() {
                self.i += 1;
                if t == T::Sym('>') {
                    break;
                }
                s.push_str(&Self::text(&t));
            }
            s.push('>');
            s
        } else {
            self.eat_id()?
        };
        let name = self.eat_id()?;
        if !self.eat_sym('=') {
            self.skip_statement();
            return None;
        }
        let number = match self.peek() {
            Some(T::Num(n)) => {
                let n = n.clone();
                self.i += 1;
                n
            }
            _ => {
                self.skip_statement();
                return None;
            }
        };
        let options = if self.eat_sym('[') {
            self.options()
        } else {
            Map::new()
        };
        // A field with a group body or trailing tokens ends at `;`.
        self.skip_statement();
        let end = self.prev_line();
        Some(
            json!({"name": name, "type": ty, "label": label, "number": number,
            "options": options, "in_oneof": in_oneof, "_start": first, "_end": end}),
        )
    }

    fn message(&mut self, prefix: &str, depth: usize) {
        let start = self.prev_line();
        let Some(short) = self.eat_id() else {
            self.skip_statement();
            return;
        };
        let name = if prefix.is_empty() {
            short
        } else {
            format!("{prefix}.{short}")
        };
        if !self.eat_sym('{') || depth > MAX_DEPTH {
            self.skip_statement();
            return;
        }
        let idx = self.messages.len();
        self.messages.push(Value::Null);
        let mut fields: Vec<Value> = Vec::new();
        self.message_body(&name, depth, &mut fields, false);
        let end = self.prev_line();
        self.finish_fields(&format!("/messages/{idx}"), &mut fields);
        self.spans
            .insert(format!("/messages/{idx}"), span(start, end));
        self.messages[idx] = json!({"name": name, "fields": fields});
    }

    fn finish_fields(&mut self, base: &str, fields: &mut [Value]) {
        for (j, f) in fields.iter_mut().enumerate() {
            let s = f.get("_start").and_then(Value::as_u64).unwrap_or(1) as usize;
            let e = f.get("_end").and_then(Value::as_u64).unwrap_or(1) as usize;
            self.spans.insert(format!("{base}/fields/{j}"), span(s, e));
            if let Value::Object(m) = f {
                m.remove("_start");
                m.remove("_end");
            }
        }
    }

    fn message_body(&mut self, name: &str, depth: usize, fields: &mut Vec<Value>, in_oneof: bool) {
        while let Some(t) = self.peek().cloned() {
            match t {
                T::Sym('}') => {
                    self.i += 1;
                    return;
                }
                T::Sym(_) | T::Num(_) | T::Str(_) => self.i += 1,
                T::Id(word) => match word.as_str() {
                    "message" => {
                        self.i += 1;
                        self.message(name, depth + 1);
                    }
                    "enum" => {
                        self.i += 1;
                        self.enumeration(name);
                    }
                    "oneof" => {
                        self.i += 1;
                        let _ = self.eat_id();
                        if self.eat_sym('{') {
                            self.message_body(name, depth, fields, true);
                        } else {
                            self.skip_statement();
                        }
                    }
                    "option" | "reserved" | "extensions" | "extend" | "group" => {
                        self.i += 1;
                        self.skip_statement();
                    }
                    _ => {
                        let before = self.i;
                        if let Some(f) = self.field(in_oneof) {
                            fields.push(f);
                        }
                        if self.i == before {
                            self.i += 1;
                        }
                    }
                },
            }
        }
    }

    fn enumeration(&mut self, prefix: &str) {
        let start = self.prev_line();
        let Some(short) = self.eat_id() else {
            self.skip_statement();
            return;
        };
        let name = if prefix.is_empty() {
            short
        } else {
            format!("{prefix}.{short}")
        };
        if !self.eat_sym('{') {
            self.skip_statement();
            return;
        }
        let idx = self.enums.len();
        let mut values = Vec::new();
        while let Some(t) = self.peek().cloned() {
            match t {
                T::Sym('}') => {
                    self.i += 1;
                    break;
                }
                T::Id(w) if w == "option" || w == "reserved" => {
                    self.i += 1;
                    self.skip_statement();
                }
                T::Id(vname) => {
                    let first = self.line();
                    self.i += 1;
                    let ok = self.eat_sym('=');
                    let number = match self.peek() {
                        Some(T::Num(n)) if ok => {
                            let n = n.clone();
                            self.i += 1;
                            n
                        }
                        _ => String::new(),
                    };
                    if self.eat_sym('[') {
                        let _ = self.options();
                    }
                    self.skip_statement();
                    if !number.is_empty() {
                        let j = values.len();
                        self.spans.insert(
                            format!("/enums/{idx}/values/{j}"),
                            span(first, self.prev_line()),
                        );
                        values.push(json!({"name": vname, "number": number}));
                    }
                }
                _ => self.i += 1,
            }
        }
        self.spans
            .insert(format!("/enums/{idx}"), span(start, self.prev_line()));
        self.enums.push(json!({"name": name, "values": values}));
    }

    /// One `(stream? Type)` of an rpc; `None` when malformed.
    fn rpc_type(&mut self) -> Option<(bool, String)> {
        if !self.eat_sym('(') {
            return None;
        }
        let mut stream = false;
        let mut ty = self.eat_id()?;
        if ty == "stream"
            && let Some(real) = self.eat_id()
        {
            stream = true;
            ty = real;
        }
        self.eat_sym(')').then_some((stream, ty))
    }

    fn service(&mut self, idx: usize, out: &mut Vec<Value>) {
        let start = self.prev_line();
        let Some(name) = self.eat_id() else {
            self.skip_statement();
            return;
        };
        if !self.eat_sym('{') {
            self.skip_statement();
            return;
        }
        let mut rpcs = Vec::new();
        while let Some(t) = self.peek().cloned() {
            match t {
                T::Sym('}') => {
                    self.i += 1;
                    break;
                }
                T::Id(w) if w == "rpc" => {
                    let first = self.line();
                    self.i += 1;
                    let rname = self.eat_id();
                    let req = self.rpc_type();
                    let returns = self.eat_id().is_some_and(|r| r == "returns");
                    let resp = if returns { self.rpc_type() } else { None };
                    self.skip_statement();
                    if let (Some(rname), Some((cs, request)), Some((ss, response))) =
                        (rname, req, resp)
                    {
                        let j = rpcs.len();
                        self.spans.insert(
                            format!("/services/{idx}/rpcs/{j}"),
                            span(first, self.prev_line()),
                        );
                        rpcs.push(
                            json!({"name": rname, "request": request, "response": response,
                            "client_streaming": cs, "server_streaming": ss}),
                        );
                    }
                }
                T::Id(_) => {
                    self.i += 1;
                    self.skip_statement();
                }
                _ => self.i += 1,
            }
        }
        self.spans
            .insert(format!("/services/{idx}"), span(start, self.prev_line()));
        out.push(json!({"name": name, "rpcs": rpcs}));
    }
}

/// Parse a `.proto` file. Never fails.
#[must_use]
pub fn load_proto(text: &str) -> (Value, SpanIndex) {
    let toks = lex(text);
    let last_line = text.lines().count().max(1);
    let mut p = Parser {
        toks,
        i: 0,
        last_line,
        messages: Vec::new(),
        enums: Vec::new(),
        spans: SpanIndex::new(),
    };
    let (mut syntax, mut package) = (Value::Null, Value::Null);
    let mut imports = Vec::new();
    let mut options = Map::new();
    let mut services = Vec::new();
    while let Some(t) = p.peek().cloned() {
        let T::Id(word) = t else {
            p.i += 1;
            continue;
        };
        let line = p.line();
        p.i += 1;
        match word.as_str() {
            "syntax" | "edition" => {
                if p.eat_sym('=')
                    && let Some(T::Str(s)) = p.peek().cloned()
                {
                    p.i += 1;
                    syntax = Value::String(if word == "edition" {
                        format!("edition-{s}")
                    } else {
                        s
                    });
                    p.spans.insert("/syntax", span(line, line));
                }
                p.skip_statement();
            }
            "package" => {
                if let Some(n) = p.eat_id() {
                    package = Value::String(n);
                    p.spans.insert("/package", span(line, line));
                }
                p.skip_statement();
            }
            "import" => {
                let mut path = None;
                while let Some(t) = p.peek().cloned() {
                    match t {
                        T::Str(s) => {
                            path = Some(s);
                            p.i += 1;
                            break;
                        }
                        T::Id(_) => p.i += 1,
                        _ => break,
                    }
                }
                if let Some(path) = path {
                    p.spans
                        .insert(format!("/imports/{}", imports.len()), span(line, line));
                    imports.push(json!({"path": path}));
                }
                p.skip_statement();
            }
            "option" => {
                let name = p.eat_id();
                if let Some(name) = name
                    && p.eat_sym('=')
                {
                    let val = p.peek().map(Parser::text).unwrap_or_default();
                    options.insert(name, Value::String(val));
                }
                p.skip_statement();
            }
            "message" => p.message("", 0),
            "enum" => p.enumeration(""),
            "service" => {
                let idx = services.len();
                p.service(idx, &mut services);
            }
            _ => p.skip_statement(),
        }
    }
    p.spans.insert("", span(1, last_line));
    let value = json!({
        "syntax": syntax,
        "package": package,
        "imports": imports,
        "options": options,
        "messages": p.messages,
        "enums": p.enums,
        "services": services,
    });
    (value, p.spans)
}
