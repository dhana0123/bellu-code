//! YAML (and JSON, which is a YAML subset) to `serde_json::Value` with a span
//! pass. Multi-document streams give one result per document. Anchors and
//! merge keys are resolved; custom `!Tag` forms become `{"Fn::Tag": ...}`
//! (CloudFormation short form). Alias expansion is bounded.

use std::collections::HashMap;
use std::rc::Rc;

use saphyr_parser::{Event, Parser, ScalarStyle, Span as YSpan, Tag};
use serde_json::{Map, Value};

use crate::span::{Span, SpanIndex, push_token};

const MAX_DEPTH: usize = 128;
const MAX_NODES: usize = 1_000_000;

/// One YAML document.
#[derive(Debug, Clone)]
pub struct YamlDoc {
    pub value: Value,
    pub spans: SpanIndex,
}

enum Kind {
    Scalar(Value),
    Seq(Vec<Rc<Node>>),
    Map(Vec<(Rc<Node>, Rc<Node>)>),
}

struct Node {
    kind: Kind,
    start: usize,
    end: usize,
    /// Raw scalar text, used for map keys and merge-key detection.
    text: Option<String>,
    plain: bool,
}

struct Builder<'a> {
    events: Parser<'a, saphyr_parser::StrInput<'a>>,
    anchors: HashMap<usize, Rc<Node>>,
    nodes: usize,
}

type Ev<'a> = (Event<'a>, YSpan);

impl<'a> Builder<'a> {
    fn next(&mut self) -> Result<Ev<'a>, String> {
        match self.events.next() {
            Some(Ok(e)) => Ok(e),
            Some(Err(e)) => Err(e.to_string()),
            None => Err("unexpected end of YAML event stream".into()),
        }
    }

    fn node(&mut self, ev: Ev<'a>, depth: usize) -> Result<Rc<Node>, String> {
        if depth > MAX_DEPTH {
            return Err(format!("YAML nesting deeper than {MAX_DEPTH}"));
        }
        self.nodes += 1;
        if self.nodes > MAX_NODES {
            return Err("YAML document has too many nodes".into());
        }
        let (event, span) = ev;
        let start = span.start.line();
        match event {
            Event::Alias(id) => self
                .anchors
                .get(&id)
                .cloned()
                .ok_or_else(|| "alias to unknown anchor".to_string()),
            Event::Scalar(text, style, anchor, tag) => {
                let mut end = span.end.line();
                let block = matches!(style, ScalarStyle::Literal | ScalarStyle::Folded);
                // A block scalar ends where the next token starts, so its
                // span stops one line short of that token.
                if end > start && (span.end.col() == 0 || block) {
                    end -= 1;
                }
                let value = scalar_value(&text, style, tag.as_deref());
                let n = Rc::new(Node {
                    kind: Kind::Scalar(value),
                    start,
                    end: end.max(start),
                    text: Some(text.into_owned()),
                    plain: style == ScalarStyle::Plain,
                });
                if anchor != 0 {
                    self.anchors.insert(anchor, n.clone());
                }
                Ok(n)
            }
            Event::SequenceStart(anchor, tag) => {
                let mut items = Vec::new();
                let mut end = start;
                loop {
                    let e = self.next()?;
                    if matches!(e.0, Event::SequenceEnd) {
                        break;
                    }
                    let c = self.node(e, depth + 1)?;
                    end = end.max(c.end);
                    items.push(c);
                }
                let n = Rc::new(wrap_tag(Kind::Seq(items), tag.as_deref(), start, end));
                if anchor != 0 {
                    self.anchors.insert(anchor, n.clone());
                }
                Ok(n)
            }
            Event::MappingStart(anchor, tag) => {
                let mut pairs = Vec::new();
                let mut end = start;
                loop {
                    let e = self.next()?;
                    if matches!(e.0, Event::MappingEnd) {
                        break;
                    }
                    let k = self.node(e, depth + 1)?;
                    let ve = self.next()?;
                    let v = self.node(ve, depth + 1)?;
                    end = end.max(v.end).max(k.end);
                    pairs.push((k, v));
                }
                let n = Rc::new(wrap_tag(Kind::Map(pairs), tag.as_deref(), start, end));
                if anchor != 0 {
                    self.anchors.insert(anchor, n.clone());
                }
                Ok(n)
            }
            other => Err(format!("unexpected YAML event {other:?}")),
        }
    }
}

fn wrap_tag(kind: Kind, tag: Option<&Tag>, start: usize, end: usize) -> Node {
    let kind = match custom_tag(tag) {
        Some(name) => {
            // Re-wrap as a single-entry map so the walk emits {"Fn::X": inner}.
            let key = Rc::new(Node {
                kind: Kind::Scalar(Value::String(name.clone())),
                start,
                end: start,
                text: Some(name),
                plain: false,
            });
            let inner = Rc::new(Node {
                kind,
                start,
                end,
                text: None,
                plain: false,
            });
            Kind::Map(vec![(key, inner)])
        }
        None => kind,
    };
    Node {
        kind,
        start,
        end,
        text: None,
        plain: false,
    }
}

/// `!Ref` -> `Ref`, `!Condition` -> `Condition`, `!Sub` -> `Fn::Sub`.
fn custom_tag(tag: Option<&Tag>) -> Option<String> {
    let t = tag?;
    if t.handle != "!" || t.suffix.is_empty() {
        return None;
    }
    Some(match t.suffix.as_str() {
        "Ref" | "Condition" => t.suffix.clone(),
        s => format!("Fn::{s}"),
    })
}

fn scalar_value(text: &str, style: ScalarStyle, tag: Option<&Tag>) -> Value {
    if let Some(name) = custom_tag(tag) {
        let inner = if name == "Fn::GetAtt" {
            // `!GetAtt Res.Attr` is shorthand for the two-element list.
            match text.split_once('.') {
                Some((a, b)) => Value::Array(vec![a.into(), b.into()]),
                None => Value::String(text.to_owned()),
            }
        } else {
            Value::String(text.to_owned())
        };
        let mut m = Map::new();
        m.insert(name, inner);
        return Value::Object(m);
    }
    if let Some(t) = tag
        && t.handle == "!!"
        && t.suffix == "str"
    {
        return Value::String(text.to_owned());
    }
    if style != ScalarStyle::Plain {
        return Value::String(text.to_owned());
    }
    plain_scalar(text)
}

fn plain_scalar(s: &str) -> Value {
    match s {
        "" | "~" | "null" | "Null" | "NULL" => return Value::Null,
        "true" | "True" | "TRUE" => return Value::Bool(true),
        "false" | "False" | "FALSE" => return Value::Bool(false),
        _ => {}
    }
    let b = s.as_bytes();
    let numeric_start = b[0].is_ascii_digit()
        || (matches!(b[0], b'-' | b'+' | b'.')
            && b.len() > 1
            && (b[1].is_ascii_digit() || b[1] == b'.'));
    if !numeric_start {
        return Value::String(s.to_owned());
    }
    if let Some(h) = s.strip_prefix("0x")
        && let Ok(i) = i64::from_str_radix(h, 16)
    {
        return Value::from(i);
    }
    if let Some(o) = s.strip_prefix("0o")
        && let Ok(i) = i64::from_str_radix(o, 8)
    {
        return Value::from(i);
    }
    if let Ok(i) = s.parse::<i64>() {
        return Value::from(i);
    }
    if s.bytes().any(|c| c.is_ascii_digit())
        && s.bytes()
            .all(|c| c.is_ascii_digit() || matches!(c, b'.' | b'e' | b'E' | b'-' | b'+'))
        && let Ok(f) = s.parse::<f64>()
        && let Some(n) = serde_json::Number::from_f64(f)
    {
        return Value::Number(n);
    }
    Value::String(s.to_owned())
}

struct Walk<'a> {
    spans: &'a mut SpanIndex,
    nodes: usize,
}

fn key_string(k: &Node) -> String {
    match (&k.text, &k.kind) {
        (Some(t), _) => t.clone(),
        (None, Kind::Scalar(v)) => v.to_string(),
        (None, _) => "<complex>".to_owned(),
    }
}

fn record(w: &mut Walk, emit: bool, path: &str, start: usize, end: usize) {
    if emit {
        w.spans.insert(
            path,
            Span {
                file: None,
                start,
                end,
            },
        );
    }
}

fn to_json(n: &Node, path: &str, emit: bool, w: &mut Walk) -> Result<Value, String> {
    w.nodes += 1;
    if w.nodes > MAX_NODES {
        return Err("YAML alias expansion is too large".into());
    }
    Ok(match &n.kind {
        Kind::Scalar(v) => v.clone(),
        Kind::Seq(items) => {
            let mut out = Vec::with_capacity(items.len());
            for (i, c) in items.iter().enumerate() {
                let p = push_token(path, &i.to_string());
                record(w, emit, &p, c.start, c.end);
                out.push(to_json(c, &p, emit, w)?);
            }
            Value::Array(out)
        }
        Kind::Map(pairs) => {
            let mut out = Map::new();
            for (k, v) in pairs {
                if k.plain && k.text.as_deref() == Some("<<") {
                    continue;
                }
                let ks = key_string(k);
                let p = push_token(path, &ks);
                record(w, emit, &p, k.start, v.end.max(k.end));
                out.insert(ks, to_json(v, &p, emit, w)?);
            }
            // Merge keys never override explicit keys; earlier merges win.
            for (k, v) in pairs {
                if k.plain && k.text.as_deref() == Some("<<") {
                    let sources: Vec<&Rc<Node>> = match &v.kind {
                        Kind::Seq(items) => items.iter().collect(),
                        _ => vec![v],
                    };
                    for s in sources {
                        if let Value::Object(m) = to_json(s, path, false, w)? {
                            for (mk, mv) in m {
                                out.entry(mk).or_insert(mv);
                            }
                        }
                    }
                }
            }
            Value::Object(out)
        }
    })
}

/// Parse a YAML or JSON text into one result per non-empty document.
///
/// # Errors
/// Returns the parser message (with line and column) on malformed input.
pub fn parse_yaml(text: &str) -> Result<Vec<YamlDoc>, String> {
    let mut b = Builder {
        events: Parser::new_from_str(text),
        anchors: HashMap::new(),
        nodes: 0,
    };
    let mut docs = Vec::new();
    loop {
        let (ev, sp) = b.next()?;
        match ev {
            Event::StreamStart => {}
            Event::StreamEnd => break,
            Event::DocumentStart(_) => {
                b.anchors.clear();
                b.nodes = 0;
                let first = b.next()?;
                let root = b.node(first, 0)?;
                let (end, _) = b.next()?;
                if !matches!(end, Event::DocumentEnd) {
                    return Err("expected end of YAML document".into());
                }
                let mut spans = SpanIndex::new();
                let mut w = Walk {
                    spans: &mut spans,
                    nodes: 0,
                };
                let value = to_json(&root, "", true, &mut w)?;
                if !value.is_null() {
                    docs.push(YamlDoc { value, spans });
                }
            }
            other => {
                return Err(format!(
                    "unexpected YAML event {other:?} at line {}",
                    sp.start.line()
                ));
            }
        }
    }
    Ok(docs)
}
