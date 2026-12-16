//! A small subset of Go `text/template` plus the Helm (sprig) functions that
//! charts use most. It is the fallback renderer when no `helm` binary exists.
//!
//! Anything outside the subset is not guessed. A construct that cannot be
//! evaluated yields the unknown value, which prints as [`PLACEHOLDER`], and
//! the reason is recorded in [`Rendered::limited`]. A condition or a range
//! whose input is unknown drops its whole body, so no output (and no
//! finding) depends on a guess (Req 23.5).
//!
//! Supported: text and trim markers, comments, `if / else if / else`,
//! `range` (lists and maps, with `$k, $v :=`), `with`, `define`, `template`,
//! `include`, variables (`:=` and `=`), pipelines, parentheses, and the
//! functions listed in `call`. Output lines are tagged with the template
//! line that produced them, so spans can point at template source.
use std::collections::{BTreeSet, HashMap};
use std::time::Instant;

use serde_json::{Map, Number, Value};

use crate::{is_unknown, unknown};

/// Text printed for an unknown value. [`crate::render`] turns YAML values
/// that contain it back into the unknown sentinel.
pub const PLACEHOLDER: &str = "__bellu_unknown__";

const MAX_OUTPUT: usize = 8 * 1024 * 1024;
const MAX_DEPTH: usize = 32;

/// Why a template could not be rendered at all.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct TemplateError(pub String);

#[derive(Debug)]
enum Piece {
    Text(String, usize),
    Action(String, usize),
}

fn skip_quoted(b: &[u8], mut i: usize) -> Option<usize> {
    let q = b[i];
    i += 1;
    while i < b.len() {
        if b[i] == b'\\' && q != b'`' {
            i += 2;
            continue;
        }
        if b[i] == q {
            return Some(i + 1);
        }
        i += 1;
    }
    None
}

fn lex(src: &str) -> Result<Vec<Piece>, TemplateError> {
    let b = src.as_bytes();
    let mut pieces = Vec::new();
    let mut i = 0;
    let mut line = 1usize;
    let mut rtrim = false;
    let push_text =
        |pieces: &mut Vec<Piece>, s: &str, mut line: usize, rtrim: bool, ltrim: bool| {
            let mut s = s;
            if rtrim {
                let t = s.trim_start();
                line += s[..s.len() - t.len()].matches('\n').count();
                s = t;
            }
            if ltrim {
                s = s.trim_end();
            }
            if !s.is_empty() {
                pieces.push(Piece::Text(s.to_owned(), line));
            }
        };
    while i < src.len() {
        let Some(off) = src[i..].find("{{") else {
            push_text(&mut pieces, &src[i..], line, rtrim, false);
            break;
        };
        let open = i + off;
        let mut cs = open + 2;
        let ltrim = b.get(cs) == Some(&b'-') && b.get(cs + 1).is_some_and(u8::is_ascii_whitespace);
        if ltrim {
            cs += 1;
        }
        push_text(&mut pieces, &src[i..open], line, rtrim, ltrim);
        line += src[i..open].matches('\n').count();
        let action_line = line;
        let mut j = cs;
        let close = loop {
            if j + 1 >= b.len() {
                return Err(TemplateError(format!(
                    "unclosed action starting on line {action_line}"
                )));
            }
            match b[j] {
                b'"' | b'`' | b'\'' => {
                    j = skip_quoted(b, j).ok_or_else(|| {
                        TemplateError(format!("unterminated string on line {action_line}"))
                    })?;
                }
                b'}' if b[j + 1] == b'}' => break j,
                _ => j += 1,
            }
        };
        let mut content = &src[cs..close];
        rtrim = content.len() > 1
            && content.ends_with('-')
            && content[..content.len() - 1]
                .chars()
                .next_back()
                .is_some_and(char::is_whitespace);
        if rtrim {
            content = &content[..content.len() - 1];
        }
        let content = content.trim();
        line += src[open..close + 2].matches('\n').count();
        i = close + 2;
        if content.starts_with("/*") && content.ends_with("*/") {
            continue;
        }
        pieces.push(Piece::Action(content.to_owned(), action_line));
    }
    Ok(pieces)
}

#[derive(Debug, Clone, PartialEq)]
enum Tok {
    Lit(Value),
    Ident(String),
    Field(Vec<String>),
    Var(String, Vec<String>),
    Lp,
    Rp,
    Bar,
    Declare,
    Assign,
    Comma,
}

fn is_ident_char(c: char) -> bool {
    c.is_alphanumeric() || c == '_'
}

fn read_path(chars: &[char], i: &mut usize) -> Vec<String> {
    let mut path = Vec::new();
    while *i < chars.len() && chars[*i] == '.' {
        let s = *i + 1;
        let mut e = s;
        while e < chars.len() && is_ident_char(chars[e]) {
            e += 1;
        }
        if e == s {
            break;
        }
        path.push(chars[s..e].iter().collect());
        *i = e;
    }
    path
}

fn tokenize(src: &str) -> Result<Vec<Tok>, String> {
    let chars: Vec<char> = src.chars().collect();
    let mut out = Vec::new();
    let mut i = 0;
    while i < chars.len() {
        let c = chars[i];
        match c {
            c if c.is_whitespace() => i += 1,
            '(' => {
                out.push(Tok::Lp);
                i += 1;
            }
            ')' => {
                out.push(Tok::Rp);
                i += 1;
            }
            '|' => {
                out.push(Tok::Bar);
                i += 1;
            }
            ',' => {
                out.push(Tok::Comma);
                i += 1;
            }
            ':' if chars.get(i + 1) == Some(&'=') => {
                out.push(Tok::Declare);
                i += 2;
            }
            '=' => {
                out.push(Tok::Assign);
                i += 1;
            }
            '"' | '\'' | '`' => {
                let q = c;
                let mut s = String::new();
                i += 1;
                loop {
                    let Some(&d) = chars.get(i) else {
                        return Err("unterminated string".into());
                    };
                    i += 1;
                    if d == q {
                        break;
                    }
                    if d == '\\' && q != '`' {
                        let Some(&e) = chars.get(i) else {
                            return Err("unterminated string".into());
                        };
                        i += 1;
                        s.push(match e {
                            'n' => '\n',
                            't' => '\t',
                            'r' => '\r',
                            other => other,
                        });
                    } else {
                        s.push(d);
                    }
                }
                out.push(Tok::Lit(Value::String(s)));
            }
            '.' => {
                let path = read_path(&chars, &mut i);
                if path.is_empty() {
                    i += 1;
                }
                out.push(Tok::Field(path));
            }
            '$' => {
                let s = i;
                i += 1;
                while i < chars.len() && is_ident_char(chars[i]) {
                    i += 1;
                }
                let name: String = chars[s..i].iter().collect();
                out.push(Tok::Var(name, read_path(&chars, &mut i)));
            }
            c if c.is_ascii_digit()
                || (c == '-' && chars.get(i + 1).is_some_and(char::is_ascii_digit)) =>
            {
                let s = i;
                i += 1;
                while i < chars.len() && (chars[i].is_ascii_digit() || chars[i] == '.') {
                    i += 1;
                }
                let t: String = chars[s..i].iter().collect();
                let n = t
                    .parse::<i64>()
                    .ok()
                    .map(Number::from)
                    .or_else(|| t.parse::<f64>().ok().and_then(Number::from_f64))
                    .ok_or_else(|| format!("bad number {t}"))?;
                out.push(Tok::Lit(Value::Number(n)));
            }
            c if is_ident_char(c) => {
                let s = i;
                while i < chars.len() && is_ident_char(chars[i]) {
                    i += 1;
                }
                let w: String = chars[s..i].iter().collect();
                out.push(match w.as_str() {
                    "true" => Tok::Lit(Value::Bool(true)),
                    "false" => Tok::Lit(Value::Bool(false)),
                    "nil" => Tok::Lit(Value::Null),
                    _ => Tok::Ident(w),
                });
            }
            other => return Err(format!("unexpected character '{other}'")),
        }
    }
    Ok(out)
}

#[derive(Debug, Clone)]
enum Arg {
    Lit(Value),
    Dot(Vec<String>),
    Var(String, Vec<String>),
    Func(String),
    Sub(Pipe),
}
type Cmd = Vec<Arg>;
type Pipe = Vec<Cmd>;

fn parse_pipe(toks: &[Tok], pos: &mut usize, nested: bool) -> Result<Pipe, String> {
    let mut pipe = Vec::new();
    let mut cmd: Cmd = Vec::new();
    while *pos < toks.len() {
        let t = toks[*pos].clone();
        *pos += 1;
        match t {
            Tok::Rp => {
                if !nested {
                    return Err("unexpected )".into());
                }
                if !cmd.is_empty() {
                    pipe.push(cmd);
                }
                return Ok(pipe);
            }
            Tok::Bar => {
                if cmd.is_empty() {
                    return Err("empty command before |".into());
                }
                pipe.push(std::mem::take(&mut cmd));
            }
            Tok::Lp => cmd.push(Arg::Sub(parse_pipe(toks, pos, true)?)),
            Tok::Lit(v) => cmd.push(Arg::Lit(v)),
            Tok::Ident(n) => cmd.push(Arg::Func(n)),
            Tok::Field(p) => cmd.push(Arg::Dot(p)),
            Tok::Var(n, p) => cmd.push(Arg::Var(n, p)),
            Tok::Declare | Tok::Assign | Tok::Comma => {
                return Err("unexpected assignment".into());
            }
        }
    }
    if nested {
        return Err("missing )".into());
    }
    if !cmd.is_empty() {
        pipe.push(cmd);
    }
    if pipe.is_empty() {
        return Err("empty pipeline".into());
    }
    Ok(pipe)
}

fn pipe_of(src: &str) -> Result<Pipe, String> {
    let toks = tokenize(src)?;
    let mut pos = 0;
    parse_pipe(&toks, &mut pos, false)
}

#[derive(Debug, Clone)]
enum Node {
    Text(String, usize),
    Print(Pipe, usize),
    Assign {
        name: String,
        declare: bool,
        pipe: Pipe,
    },
    If {
        cond: Pipe,
        then: Vec<Node>,
        els: Vec<Node>,
    },
    Range {
        key: Option<String>,
        val: Option<String>,
        pipe: Pipe,
        body: Vec<Node>,
        els: Vec<Node>,
    },
    With {
        pipe: Pipe,
        body: Vec<Node>,
        els: Vec<Node>,
    },
    Template {
        name: String,
        arg: Option<Pipe>,
        line: usize,
    },
    Unsupported(String),
}

struct Parser {
    pieces: Vec<Piece>,
    pos: usize,
    defines: HashMap<String, Vec<Node>>,
}

fn first_word(s: &str) -> &str {
    s.split(char::is_whitespace).next().unwrap_or("")
}

impl Parser {
    /// Nodes up to `end` or `else`; returns that terminator's text.
    fn list(&mut self) -> Result<(Vec<Node>, Option<String>), String> {
        let mut nodes = Vec::new();
        while self.pos < self.pieces.len() {
            let idx = self.pos;
            self.pos += 1;
            let (src, line) = match &self.pieces[idx] {
                Piece::Text(t, l) => {
                    nodes.push(Node::Text(t.clone(), *l));
                    continue;
                }
                Piece::Action(a, l) => (a.clone(), *l),
            };
            let word = first_word(&src);
            let rest = src[word.len()..].trim();
            match word {
                "end" | "else" => return Ok((nodes, Some(src))),
                "if" => nodes.push(self.if_node(rest)?),
                "with" => nodes.push(self.with_node(rest)?),
                "range" => nodes.push(self.range_node(rest)?),
                "define" => {
                    let name = pipe_of(rest)
                        .ok()
                        .and_then(|p| match p.first().and_then(|c| c.first()) {
                            Some(Arg::Lit(Value::String(s))) => Some(s.clone()),
                            _ => None,
                        })
                        .ok_or("define needs a literal name")?;
                    let (body, term) = self.list()?;
                    if term.as_deref() != Some("end") {
                        return Err("define not closed by end".into());
                    }
                    self.defines.insert(name, body);
                }
                "template" => {
                    let toks = tokenize(rest)?;
                    let Some(Tok::Lit(Value::String(name))) = toks.first().cloned() else {
                        return Err("template needs a literal name".into());
                    };
                    let arg = if toks.len() > 1 {
                        let mut p = 1;
                        Some(parse_pipe(&toks, &mut p, false)?)
                    } else {
                        None
                    };
                    nodes.push(Node::Template { name, arg, line });
                }
                "block" => {
                    let (_, term) = self.list()?;
                    if term.as_deref() != Some("end") {
                        return Err("block not closed by end".into());
                    }
                    nodes.push(Node::Unsupported("block".into()));
                }
                "break" | "continue" => nodes.push(Node::Unsupported(word.to_owned())),
                _ => nodes.push(self.action(&src, line)?),
            }
        }
        Ok((nodes, None))
    }

    fn action(&self, src: &str, line: usize) -> Result<Node, String> {
        let toks = tokenize(src)?;
        if let Some(Tok::Var(name, path)) = toks.first()
            && path.is_empty()
            && let Some(op) = toks.get(1)
            && matches!(op, Tok::Declare | Tok::Assign)
        {
            let mut p = 2;
            return Ok(Node::Assign {
                name: name.clone(),
                declare: *op == Tok::Declare,
                pipe: parse_pipe(&toks, &mut p, false)?,
            });
        }
        let mut p = 0;
        Ok(Node::Print(parse_pipe(&toks, &mut p, false)?, line))
    }

    fn else_part(&mut self, term: Option<String>, kind: &str) -> Result<Vec<Node>, String> {
        let Some(term) = term else {
            return Err(format!("{kind} not closed by end"));
        };
        if term == "end" {
            return Ok(Vec::new());
        }
        let rest = term["else".len()..].trim();
        if rest.is_empty() {
            let (els, t2) = self.list()?;
            if t2.as_deref() != Some("end") {
                return Err(format!("{kind} not closed by end"));
            }
            return Ok(els);
        }
        let w = first_word(rest);
        let tail = rest[w.len()..].trim();
        match w {
            "if" => Ok(vec![self.if_node(tail)?]),
            "with" => Ok(vec![self.with_node(tail)?]),
            _ => Err(format!("unexpected else {w}")),
        }
    }

    fn if_node(&mut self, cond: &str) -> Result<Node, String> {
        let cond = pipe_of(cond)?;
        let (then, term) = self.list()?;
        let els = self.else_part(term, "if")?;
        Ok(Node::If { cond, then, els })
    }

    fn with_node(&mut self, pipe: &str) -> Result<Node, String> {
        let pipe = pipe_of(pipe)?;
        let (body, term) = self.list()?;
        let els = self.else_part(term, "with")?;
        Ok(Node::With { pipe, body, els })
    }

    fn range_node(&mut self, src: &str) -> Result<Node, String> {
        let toks = tokenize(src)?;
        let mut vars = Vec::new();
        let mut p = 0;
        while let Some(Tok::Var(n, path)) = toks.get(p) {
            if !path.is_empty() {
                break;
            }
            vars.push(n.clone());
            p += 1;
            if toks.get(p) == Some(&Tok::Comma) {
                p += 1;
            } else {
                break;
            }
        }
        if vars.is_empty() {
            p = 0;
        } else if toks.get(p) == Some(&Tok::Declare) {
            p += 1;
        } else {
            return Err("range variables need :=".into());
        }
        let pipe = parse_pipe(&toks, &mut p, false)?;
        let (body, term) = self.list()?;
        let els = self.else_part(term, "range")?;
        let (key, val) = match vars.len() {
            0 => (None, None),
            1 => (None, vars.first().cloned()),
            _ => (vars.first().cloned(), vars.get(1).cloned()),
        };
        Ok(Node::Range {
            key,
            val,
            pipe,
            body,
            els,
        })
    }
}

/// A parsed template file.
#[derive(Debug, Clone)]
pub struct Template {
    nodes: Vec<Node>,
    defines: HashMap<String, Vec<Node>>,
}

/// Parse one template file.
///
/// # Errors
/// Returns the syntax problem when the file is not a valid template.
pub fn parse(src: &str) -> Result<Template, TemplateError> {
    let pieces = lex(src)?;
    let mut p = Parser {
        pieces,
        pos: 0,
        defines: HashMap::new(),
    };
    let (nodes, term) = p.list().map_err(TemplateError)?;
    if let Some(t) = term {
        return Err(TemplateError(format!("unexpected {{{{ {t} }}}}")));
    }
    Ok(Template {
        nodes,
        defines: p.defines,
    })
}

/// Output text and the template line behind every output line.
#[derive(Debug, Clone, Default)]
pub struct Rendered {
    pub text: String,
    /// `lines[i]` is the 1-based template line that produced output line `i`.
    pub lines: Vec<usize>,
    /// Constructs that could not be evaluated (deduplicated).
    pub limited: BTreeSet<String>,
}

#[derive(Default)]
struct Out {
    text: String,
    lines: Vec<usize>,
    cur: usize,
}

impl Out {
    fn push(&mut self, s: &str, line: usize, advance: bool) {
        let mut l = line;
        for c in s.chars() {
            if self.lines.len() == self.cur {
                self.lines.push(l);
            }
            self.text.push(c);
            if c == '\n' {
                self.cur += 1;
                if advance {
                    l += 1;
                }
            }
        }
    }
}

enum Fail {
    Limited(String),
    Stop(String),
}
type R<T> = Result<T, Fail>;

fn limited<T>(m: impl Into<String>) -> R<T> {
    Err(Fail::Limited(m.into()))
}

/// Rendering state shared by every template of one chart.
pub struct Engine<'a> {
    defines: HashMap<String, &'a Vec<Node>>,
    deadline: Instant,
    steps: u64,
    depth: usize,
    limited: BTreeSet<String>,
}

type Vars = Vec<(String, Value)>;

/// Make the unknown sentinel from a [`Fail`] reason, remembering the reason.
impl<'a> Engine<'a> {
    #[must_use]
    pub fn new(templates: &'a [Template], deadline: Instant) -> Self {
        let mut defines = HashMap::new();
        for t in templates {
            for (k, v) in &t.defines {
                defines.insert(k.clone(), v);
            }
        }
        Engine {
            defines,
            deadline,
            steps: 0,
            depth: 0,
            limited: BTreeSet::new(),
        }
    }

    /// Render `t` with `data` as `.` and `$`.
    ///
    /// # Errors
    /// Returns a message when the time limit or the output size limit is hit.
    pub fn render(&mut self, t: &Template, data: &Value) -> Result<Rendered, TemplateError> {
        self.limited.clear();
        let mut out = Out::default();
        let mut vars: Vars = vec![("$".into(), data.clone())];
        self.exec(&t.nodes, data, &mut vars, &mut out)
            .map_err(|f| match f {
                Fail::Stop(m) | Fail::Limited(m) => TemplateError(m),
            })?;
        Ok(Rendered {
            text: out.text,
            lines: out.lines,
            limited: std::mem::take(&mut self.limited),
        })
    }

    fn tick(&mut self, out_len: usize) -> R<()> {
        self.steps += 1;
        if self.steps.is_multiple_of(256) && Instant::now() >= self.deadline {
            return Err(Fail::Stop("rendering ran past the time limit".into()));
        }
        if out_len > MAX_OUTPUT {
            return Err(Fail::Stop("rendered output is too large".into()));
        }
        Ok(())
    }

    fn note(&mut self, why: &str) {
        self.limited.insert(why.to_owned());
    }

    fn exec(&mut self, nodes: &[Node], dot: &Value, vars: &mut Vars, out: &mut Out) -> R<()> {
        for n in nodes {
            self.tick(out.text.len())?;
            match n {
                Node::Text(t, line) => out.push(t, *line, true),
                Node::Print(p, line) => {
                    let s = match self.eval_pipe(p, dot, vars) {
                        Ok(v) => display(&v),
                        Err(Fail::Limited(m)) => {
                            self.note(&m);
                            PLACEHOLDER.to_owned()
                        }
                        Err(stop) => return Err(stop),
                    };
                    out.push(&s, *line, false);
                }
                Node::Assign {
                    name,
                    declare,
                    pipe,
                } => {
                    let v = match self.eval_pipe(pipe, dot, vars) {
                        Ok(v) => v,
                        Err(Fail::Limited(m)) => {
                            self.note(&m);
                            unknown()
                        }
                        Err(stop) => return Err(stop),
                    };
                    if *declare {
                        vars.push((name.clone(), v));
                    } else if let Some(slot) = vars.iter_mut().rev().find(|(n, _)| n == name) {
                        slot.1 = v;
                    }
                }
                Node::If { cond, then, els } => match self.truth(cond, dot, vars)? {
                    Some(true) => self.scoped(then, dot, vars, out)?,
                    Some(false) => self.scoped(els, dot, vars, out)?,
                    None => {}
                },
                Node::With { pipe, body, els } => match self.eval_pipe(pipe, dot, vars) {
                    Ok(v) if is_unknown(&v) => self.note("`with` on an unknown value"),
                    Ok(v) if truthy(&v) => self.scoped(body, &v, vars, out)?,
                    Ok(_) => self.scoped(els, dot, vars, out)?,
                    Err(Fail::Limited(m)) => self.note(&m),
                    Err(stop) => return Err(stop),
                },
                Node::Range {
                    key,
                    val,
                    pipe,
                    body,
                    els,
                } => self.range(key.as_ref(), val.as_ref(), pipe, body, els, dot, vars, out)?,
                Node::Template { name, arg, line } => {
                    let data = match arg {
                        Some(p) => self.eval_pipe(p, dot, vars),
                        None => Ok(Value::Null),
                    };
                    let text = data.and_then(|d| self.include(name, &d));
                    match text {
                        Ok(t) => out.push(&t, *line, false),
                        Err(Fail::Limited(m)) => {
                            self.note(&m);
                            out.push(PLACEHOLDER, *line, false);
                        }
                        Err(stop) => return Err(stop),
                    }
                }
                Node::Unsupported(what) => self.note(&format!("`{what}` is not supported")),
            }
        }
        Ok(())
    }

    fn scoped(&mut self, nodes: &[Node], dot: &Value, vars: &mut Vars, out: &mut Out) -> R<()> {
        let mark = vars.len();
        let r = self.exec(nodes, dot, vars, out);
        vars.truncate(mark);
        r
    }

    /// `Some(bool)`, or `None` when the condition is unknown (body dropped).
    fn truth(&mut self, p: &Pipe, dot: &Value, vars: &mut Vars) -> R<Option<bool>> {
        match self.eval_pipe(p, dot, vars) {
            Ok(v) if is_unknown(&v) => {
                self.note("condition depends on an unknown value");
                Ok(None)
            }
            Ok(v) => Ok(Some(truthy(&v))),
            Err(Fail::Limited(m)) => {
                self.note(&m);
                Ok(None)
            }
            Err(stop) => Err(stop),
        }
    }

    #[allow(clippy::too_many_arguments)]
    fn range(
        &mut self,
        key: Option<&String>,
        val: Option<&String>,
        pipe: &Pipe,
        body: &[Node],
        els: &[Node],
        dot: &Value,
        vars: &mut Vars,
        out: &mut Out,
    ) -> R<()> {
        let items: Vec<(Value, Value)> = match self.eval_pipe(pipe, dot, vars) {
            Ok(Value::Array(a)) => a
                .into_iter()
                .enumerate()
                .map(|(i, v)| (Value::from(i), v))
                .collect(),
            Ok(Value::Object(m)) if !is_unknown(&Value::Object(m.clone())) => {
                m.into_iter().map(|(k, v)| (Value::String(k), v)).collect()
            }
            Ok(Value::Null) => Vec::new(),
            Ok(Value::Object(_)) => {
                self.note("`range` over an unknown value");
                return Ok(());
            }
            Ok(_) => {
                self.note("`range` over a value that is not a list or map");
                return Ok(());
            }
            Err(Fail::Limited(m)) => {
                self.note(&m);
                return Ok(());
            }
            Err(stop) => return Err(stop),
        };
        if items.is_empty() {
            return self.scoped(els, dot, vars, out);
        }
        for (k, v) in items {
            let mark = vars.len();
            if let Some(n) = key {
                vars.push((n.clone(), k));
            }
            if let Some(n) = val {
                vars.push((n.clone(), v.clone()));
            }
            let r = self.exec(body, &v, vars, out);
            vars.truncate(mark);
            r?;
        }
        Ok(())
    }

    fn include(&mut self, name: &str, data: &Value) -> R<String> {
        let Some(body) = self.defines.get(name).copied() else {
            return limited(format!("template \"{name}\" is not defined"));
        };
        if self.depth >= MAX_DEPTH {
            return limited(format!("template \"{name}\" nests too deeply"));
        }
        self.depth += 1;
        let mut out = Out::default();
        let mut vars: Vars = vec![("$".into(), data.clone())];
        let r = self.exec(body, data, &mut vars, &mut out);
        self.depth -= 1;
        r?;
        Ok(out.text)
    }

    fn eval_pipe(&mut self, p: &Pipe, dot: &Value, vars: &mut Vars) -> R<Value> {
        let mut prev: Option<Value> = None;
        for cmd in p {
            prev = Some(self.eval_cmd(cmd, prev, dot, vars)?);
        }
        prev.map_or_else(|| limited("empty pipeline"), Ok)
    }

    fn eval_arg(&mut self, a: &Arg, dot: &Value, vars: &mut Vars) -> R<Value> {
        match a {
            Arg::Lit(v) => Ok(v.clone()),
            Arg::Dot(path) => field(dot, path),
            Arg::Var(name, path) => match vars.iter().rev().find(|(n, _)| n == name) {
                Some((_, v)) => field(v, path),
                None => limited(format!("variable {name} is not defined")),
            },
            Arg::Sub(p) => self.eval_pipe(p, dot, vars),
            Arg::Func(name) => self.call(name, Vec::new(), dot, vars),
        }
    }

    fn eval_cmd(
        &mut self,
        cmd: &Cmd,
        piped: Option<Value>,
        dot: &Value,
        vars: &mut Vars,
    ) -> R<Value> {
        self.tick(0)?;
        if let Some(Arg::Func(name)) = cmd.first() {
            let mut args = Vec::new();
            for a in &cmd[1..] {
                args.push(self.eval_arg(a, dot, vars)?);
            }
            if let Some(p) = piped {
                args.push(p);
            }
            return self.call(name, args, dot, vars);
        }
        let first = self.eval_arg(&cmd[0], dot, vars)?;
        if cmd.len() == 1 && piped.is_none() {
            return Ok(first);
        }
        if is_unknown(&first) {
            return Ok(first);
        }
        limited("method call on a value")
    }

    #[allow(clippy::too_many_lines)]
    fn call(&mut self, name: &str, args: Vec<Value>, _dot: &Value, _vars: &mut Vars) -> R<Value> {
        let passthrough = matches!(name, "list" | "dict" | "include" | "tuple");
        if !passthrough && args.iter().any(is_unknown) {
            return Ok(unknown());
        }
        let s = |i: usize| -> R<String> {
            args.get(i)
                .map(as_string)
                .map_or_else(|| limited(format!("{name}: missing argument")), Ok)
        };
        let n = |i: usize| -> R<i64> {
            match args.get(i) {
                Some(Value::Number(x)) => Ok(x.as_i64().unwrap_or(0)),
                Some(Value::String(t)) => t
                    .trim()
                    .parse()
                    .map_or_else(|_| limited(format!("{name}: not a number")), Ok),
                _ => limited(format!("{name}: missing number")),
            }
        };
        let last = args.last();
        Ok(match name {
            "include" => {
                let nm = s(0)?;
                let data = args.get(1).cloned().unwrap_or(Value::Null);
                Value::String(self.include(&nm, &data)?)
            }
            "quote" => Value::String(
                args.iter()
                    .filter(|a| !a.is_null())
                    .map(|a| quote(&as_string(a)))
                    .collect::<Vec<_>>()
                    .join(" "),
            ),
            "squote" => Value::String(
                args.iter()
                    .filter(|a| !a.is_null())
                    .map(|a| format!("'{}'", as_string(a)))
                    .collect::<Vec<_>>()
                    .join(" "),
            ),
            "default" => {
                let v = args.get(1).cloned().unwrap_or(Value::Null);
                if truthy(&v) {
                    v
                } else {
                    args.first().cloned().unwrap_or(Value::Null)
                }
            }
            "coalesce" => args
                .iter()
                .find(|a| truthy(a))
                .cloned()
                .unwrap_or(Value::Null),
            "ternary" => {
                let c = args.get(2).is_some_and(truthy);
                args.get(usize::from(!c)).cloned().unwrap_or(Value::Null)
            }
            "empty" => Value::Bool(!last.is_some_and(truthy)),
            "not" => Value::Bool(!last.is_some_and(truthy)),
            "and" => args
                .iter()
                .find(|a| !truthy(a))
                .or(args.last())
                .cloned()
                .unwrap_or(Value::Null),
            "or" => args
                .iter()
                .find(|a| truthy(a))
                .or(args.last())
                .cloned()
                .unwrap_or(Value::Null),
            "required" => {
                let v = args.get(1).cloned().unwrap_or(Value::Null);
                if truthy(&v) {
                    v
                } else {
                    return limited("`required` value is not set");
                }
            }
            "eq" | "ne" => {
                let a = args.first().cloned().unwrap_or(Value::Null);
                let mut hit = false;
                for b in args.iter().skip(1) {
                    hit |= equal(&a, b)?;
                }
                Value::Bool(hit == (name == "eq"))
            }
            "lt" | "le" | "gt" | "ge" => {
                let (a, b) = (
                    args.first().cloned().unwrap_or(Value::Null),
                    args.get(1).cloned().unwrap_or(Value::Null),
                );
                let ord = compare(&a, &b)?;
                Value::Bool(match name {
                    "lt" => ord.is_lt(),
                    "le" => ord.is_le(),
                    "gt" => ord.is_gt(),
                    _ => ord.is_ge(),
                })
            }
            "len" => Value::from(match args.first() {
                Some(Value::String(t)) => t.chars().count(),
                Some(Value::Array(a)) => a.len(),
                Some(Value::Object(m)) => m.len(),
                _ => 0,
            }),
            "index" => {
                let mut cur = args.first().cloned().unwrap_or(Value::Null);
                for k in &args[1..] {
                    cur = match (&cur, k) {
                        (Value::Object(m), k) => {
                            m.get(&as_string(k)).cloned().unwrap_or(Value::Null)
                        }
                        (Value::Array(a), Value::Number(i)) => i
                            .as_u64()
                            .and_then(|i| a.get(usize::try_from(i).unwrap_or(usize::MAX)))
                            .cloned()
                            .unwrap_or(Value::Null),
                        _ => return limited("index: unsupported operands"),
                    };
                }
                cur
            }
            "hasKey" => Value::Bool(
                matches!(args.first(), Some(Value::Object(m)) if m.contains_key(&s(1)?)),
            ),
            "list" | "tuple" => Value::Array(args.clone()),
            "dict" => {
                let mut m = Map::new();
                for pair in args.chunks(2) {
                    if let [k, v] = pair {
                        m.insert(as_string(k), v.clone());
                    } else {
                        return limited("dict: odd number of arguments");
                    }
                }
                Value::Object(m)
            }
            "merge" | "mergeOverwrite" => {
                let mut dest = args.first().cloned().unwrap_or(Value::Null);
                for src in &args[1..] {
                    if name == "merge" {
                        merge_into(&mut dest, src, false);
                    } else {
                        merge_into(&mut dest, src, true);
                    }
                }
                dest
            }
            "toYaml" => {
                let v = args.first().cloned().unwrap_or(Value::Null);
                Value::String(to_yaml(&v))
            }
            "toJson" | "toRawJson" => Value::String(
                serde_json::to_string(args.first().unwrap_or(&Value::Null)).unwrap_or_default(),
            ),
            "toString" | "print" | "cat" => {
                let parts: Vec<String> = args.iter().map(as_string).collect();
                Value::String(if name == "cat" {
                    parts.join(" ")
                } else {
                    parts.concat()
                })
            }
            "printf" => Value::String(printf(&s(0)?, &args[1..])?),
            "int" | "int64" => Value::from(n(0).unwrap_or(0)),
            "trim" => Value::String(s(0)?.trim().to_owned()),
            "trimSuffix" => {
                let (suf, v) = (s(0)?, s(1)?);
                Value::String(v.strip_suffix(&suf).unwrap_or(&v).to_owned())
            }
            "trimPrefix" => {
                let (pre, v) = (s(0)?, s(1)?);
                Value::String(v.strip_prefix(&pre).unwrap_or(&v).to_owned())
            }
            "trunc" => {
                let (k, v) = (n(0)?, s(1)?);
                let chars: Vec<char> = v.chars().collect();
                let cnt = usize::try_from(k.unsigned_abs())
                    .unwrap_or(usize::MAX)
                    .min(chars.len());
                Value::String(if k >= 0 {
                    chars[..cnt].iter().collect()
                } else {
                    chars[chars.len() - cnt..].iter().collect()
                })
            }
            "lower" => Value::String(s(0)?.to_lowercase()),
            "upper" => Value::String(s(0)?.to_uppercase()),
            "title" => Value::String(title(&s(0)?)),
            "replace" => Value::String(s(2)?.replace(&s(0)?, &s(1)?)),
            "contains" => Value::Bool(s(1)?.contains(&s(0)?)),
            "hasPrefix" => Value::Bool(s(1)?.starts_with(&s(0)?)),
            "hasSuffix" => Value::Bool(s(1)?.ends_with(&s(0)?)),
            "join" => Value::String(match args.get(1) {
                Some(Value::Array(a)) => a.iter().map(as_string).collect::<Vec<_>>().join(&s(0)?),
                _ => return limited("join: not a list"),
            }),
            "splitList" => Value::Array(
                s(1)?
                    .split(&s(0)?)
                    .map(|p| Value::String(p.to_owned()))
                    .collect(),
            ),
            "indent" | "nindent" => {
                let pad = " ".repeat(usize::try_from(n(0)?.max(0)).unwrap_or(0));
                let body: String = s(1)?
                    .split('\n')
                    .map(|l| format!("{pad}{l}"))
                    .collect::<Vec<_>>()
                    .join("\n");
                Value::String(if name == "nindent" {
                    format!("\n{body}")
                } else {
                    body
                })
            }
            "b64enc" => Value::String(base64(s(0)?.as_bytes())),
            "kindIs" => Value::Bool(kind_of(args.get(1).unwrap_or(&Value::Null)) == s(0)?),
            "kindOf" => Value::String(kind_of(args.first().unwrap_or(&Value::Null)).to_owned()),
            "fail" => return limited("`fail` was called"),
            other => return limited(format!("function `{other}` is not supported")),
        })
    }
}

/// Field chain on a value. Missing map keys are null; a field of null is an
/// error (Go: nil pointer), which makes the part unknown.
fn field(v: &Value, path: &[String]) -> R<Value> {
    let mut cur = v.clone();
    for seg in path {
        if is_unknown(&cur) {
            return Ok(cur);
        }
        cur = match &cur {
            Value::Object(m) => m.get(seg).cloned().unwrap_or(Value::Null),
            _ => return limited(format!("cannot read .{seg} of a value that is not a map")),
        };
    }
    Ok(cur)
}

fn truthy(v: &Value) -> bool {
    match v {
        Value::Null => false,
        Value::Bool(b) => *b,
        Value::Number(n) => n.as_f64().is_some_and(|f| f != 0.0),
        Value::String(s) => !s.is_empty(),
        Value::Array(a) => !a.is_empty(),
        Value::Object(m) => !m.is_empty(),
    }
}

fn num_text(n: &Number) -> String {
    if let Some(f) = n.as_f64()
        && n.is_f64()
        && f.fract() == 0.0
        && f.abs() < 1e15
    {
        return format!("{f:.0}");
    }
    n.to_string()
}

/// Go `%v`-style text of a value.
fn as_string(v: &Value) -> String {
    match v {
        Value::Null => String::new(),
        Value::Bool(b) => b.to_string(),
        Value::Number(n) => num_text(n),
        Value::String(s) => s.clone(),
        Value::Array(a) => format!(
            "[{}]",
            a.iter().map(as_string).collect::<Vec<_>>().join(" ")
        ),
        Value::Object(m) => {
            if is_unknown(v) {
                return PLACEHOLDER.to_owned();
            }
            format!(
                "map[{}]",
                m.iter()
                    .map(|(k, v)| format!("{k}:{}", as_string(v)))
                    .collect::<Vec<_>>()
                    .join(" ")
            )
        }
    }
}

fn display(v: &Value) -> String {
    if is_unknown(v) {
        PLACEHOLDER.to_owned()
    } else {
        as_string(v)
    }
}

fn quote(s: &str) -> String {
    serde_json::to_string(s).unwrap_or_else(|_| format!("\"{s}\""))
}

fn title(s: &str) -> String {
    let mut up = true;
    s.chars()
        .map(|c| {
            let r = if up {
                c.to_uppercase().next().unwrap_or(c)
            } else {
                c
            };
            up = !c.is_alphanumeric();
            r
        })
        .collect()
}

fn kind_of(v: &Value) -> &'static str {
    match v {
        Value::Null => "invalid",
        Value::Bool(_) => "bool",
        Value::Number(n) if n.is_f64() => "float64",
        Value::Number(_) => "int64",
        Value::String(_) => "string",
        Value::Array(_) => "slice",
        Value::Object(_) => "map",
    }
}

fn equal(a: &Value, b: &Value) -> R<bool> {
    match (a, b) {
        (Value::Number(x), Value::Number(y)) => Ok(x.as_f64() == y.as_f64()),
        (Value::String(x), Value::String(y)) => Ok(x == y),
        (Value::Bool(x), Value::Bool(y)) => Ok(x == y),
        (Value::Null, Value::Null) => Ok(true),
        (Value::Null, _) | (_, Value::Null) => Ok(false),
        _ if kind_of(a) == kind_of(b) => Ok(a == b),
        _ => limited("eq: incompatible types"),
    }
}

fn compare(a: &Value, b: &Value) -> R<std::cmp::Ordering> {
    match (a, b) {
        (Value::Number(x), Value::Number(y)) => x
            .as_f64()
            .partial_cmp(&y.as_f64())
            .map_or_else(|| limited("compare: not comparable"), Ok),
        (Value::String(x), Value::String(y)) => Ok(x.cmp(y)),
        _ => limited("compare: incompatible types"),
    }
}

fn merge_into(dest: &mut Value, src: &Value, overwrite: bool) {
    let (Value::Object(d), Value::Object(s)) = (dest, src) else {
        return;
    };
    for (k, v) in s {
        match d.get_mut(k) {
            Some(slot) if slot.is_object() && v.is_object() => merge_into(slot, v, overwrite),
            Some(slot) => {
                if overwrite || !truthy(slot) {
                    *slot = v.clone();
                }
            }
            None => {
                d.insert(k.clone(), v.clone());
            }
        }
    }
}

/// Block-style YAML with sorted keys and no trailing newline (as `toYaml`).
fn to_yaml(v: &Value) -> String {
    if matches!(v, Value::Null) {
        return "null".into();
    }
    if let Value::Object(m) = v
        && m.is_empty()
    {
        return "{}".into();
    }
    if let Value::Array(a) = v
        && a.is_empty()
    {
        return "[]".into();
    }
    let text = serde_yaml_ng::to_string(v).unwrap_or_default();
    text.trim_end_matches('\n').to_owned()
}

fn printf(fmt: &str, args: &[Value]) -> R<String> {
    let mut out = String::new();
    let chars: Vec<char> = fmt.chars().collect();
    let mut i = 0;
    let mut next = 0;
    while i < chars.len() {
        if chars[i] != '%' {
            out.push(chars[i]);
            i += 1;
            continue;
        }
        i += 1;
        let mut left = false;
        let mut zero = false;
        while let Some(&f) = chars.get(i) {
            match f {
                '-' => left = true,
                '0' => zero = true,
                _ => break,
            }
            i += 1;
        }
        let mut width = 0usize;
        while let Some(d) = chars.get(i).and_then(|c| c.to_digit(10)) {
            width = width * 10 + d as usize;
            i += 1;
        }
        let Some(&verb) = chars.get(i) else {
            return limited("printf: dangling %");
        };
        i += 1;
        if verb == '%' {
            out.push('%');
            continue;
        }
        let Some(arg) = args.get(next) else {
            return limited("printf: missing argument");
        };
        next += 1;
        let text = match verb {
            's' | 'v' | 'd' | 't' => as_string(arg),
            'q' => quote(&as_string(arg)),
            _ => return limited(format!("printf: verb %{verb} is not supported")),
        };
        let pad = width.saturating_sub(text.chars().count());
        if left {
            out.push_str(&text);
            out.push_str(&" ".repeat(pad));
        } else {
            out.push_str(&(if zero { "0" } else { " " }).repeat(pad));
            out.push_str(&text);
        }
    }
    Ok(out)
}

fn base64(data: &[u8]) -> String {
    const T: &[u8; 64] = b"ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";
    let mut out = String::new();
    for c in data.chunks(3) {
        let n = (u32::from(c[0]) << 16)
            | (u32::from(*c.get(1).unwrap_or(&0)) << 8)
            | u32::from(*c.get(2).unwrap_or(&0));
        for k in 0..4 {
            if k <= c.len() {
                out.push(char::from(T[((n >> (18 - 6 * k)) & 63) as usize]));
            } else {
                out.push('=');
            }
        }
    }
    out
}

#[cfg(test)]
mod tests {
    use serde_json::json;

    use super::*;

    fn run(src: &str, data: &Value) -> Rendered {
        let t = parse(src).unwrap();
        let ts = [t];
        let mut e = Engine::new(&ts, Instant::now() + std::time::Duration::from_secs(5));
        e.render(&ts[0], data).unwrap()
    }

    #[test]
    fn values_pipes_and_trim() {
        let d = json!({"Values": {"name": "web", "n": 3, "on": true}});
        let r = run(
            "a: {{ .Values.name | quote }}\nb: {{ .Values.missing | default \"x\" }}\n{{- if .Values.on }}\nc: {{ .Values.n }}\n{{- end }}\n",
            &d,
        );
        assert_eq!(r.text, "a: \"web\"\nb: x\nc: 3\n");
        assert!(r.limited.is_empty());
    }

    #[test]
    fn range_with_define_and_include() {
        let d = json!({"Values": {"l": ["a", "b"], "m": {"k": "v"}}});
        let r = run(
            "{{- define \"x\" -}}n={{ . }}{{- end -}}\n{{ range $i, $e := .Values.l }}{{ $i }}{{ $e }} {{ end }}|{{ range $k, $v := .Values.m }}{{ $k }}={{ $v }}{{ end }}|{{ include \"x\" 5 }}",
            &d,
        );
        assert_eq!(r.text, "0a 1b |k=v|n=5");
    }

    #[test]
    fn nindent_toyaml_and_line_map() {
        let d = json!({"Values": {"r": {"b": 2, "a": "x"}}});
        let r = run("k:\n  v: {{ .Values.r | toYaml | nindent 4 }}\nz: 1\n", &d);
        assert_eq!(r.text, "k:\n  v: \n    a: x\n    b: 2\nz: 1\n");
        assert_eq!(r.lines[..3], [1, 2, 2]);
        assert_eq!(r.lines[3], 2);
        assert_eq!(r.lines[4], 3);
    }

    #[test]
    fn unsupported_is_unknown_and_unknown_condition_drops_body() {
        let d = json!({"Values": {}});
        let r = run(
            "a: {{ lookup \"v1\" \"Secret\" \"\" \"x\" }}\n{{ if (semverCompare \">1\" \"2\") }}b: 1\n{{ end }}c: 2\n",
            &d,
        );
        assert!(r.text.contains(PLACEHOLDER));
        assert!(!r.text.contains("b: 1"));
        assert!(r.text.contains("c: 2"));
        assert_eq!(r.limited.len(), 2);
    }

    #[test]
    fn syntax_error_is_reported() {
        assert!(parse("{{ if .x }}").is_err());
        assert!(parse("{{ .x ").is_err());
    }
}
