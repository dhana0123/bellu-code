//! CloudFormation templates (JSON or YAML). Intrinsic functions are resolved
//! in the property tree; anything that cannot be resolved at scan time becomes
//! the unknown sentinel (Req 23.5 applies to every format).
//!
//! Output shape, shared with Terraform: `{ "resources": [ { "format", "type",
//! "name", "address", "attributes" } ] }`.

use std::collections::HashMap;

use serde_json::{Map, Value, json};

use crate::span::{Span, SpanIndex, push_token};
use crate::{is_unknown, unknown};

const MAX_DEPTH: usize = 64;

/// A template has a `Resources` mapping, and either the format version key or
/// at least one resource with a string `Type`.
#[must_use]
pub fn is_cloudformation(v: &Value) -> bool {
    let Some(res) = v.get("Resources").and_then(Value::as_object) else {
        return false;
    };
    v.get("AWSTemplateFormatVersion").is_some()
        || res
            .values()
            .any(|r| r.get("Type").is_some_and(Value::is_string))
}

struct Ctx<'a> {
    params: HashMap<String, Value>,
    mappings: &'a Value,
    conditions: &'a Value,
}

fn pseudo(name: &str) -> Option<Option<Value>> {
    // Some(None) = AWS::NoValue; None = not a pseudo parameter.
    Some(match name {
        "AWS::Region" => Some(json!("us-east-1")),
        "AWS::AccountId" => Some(json!("123456789012")),
        "AWS::StackName" => Some(json!("stack")),
        "AWS::Partition" => Some(json!("aws")),
        "AWS::URLSuffix" => Some(json!("amazonaws.com")),
        "AWS::NoValue" => None,
        "AWS::StackId" | "AWS::NotificationARNs" => Some(unknown()),
        _ => return None,
    })
}

fn scalar_text(v: &Value) -> Option<String> {
    match v {
        Value::String(s) => Some(s.clone()),
        Value::Number(n) => Some(n.to_string()),
        Value::Bool(b) => Some(b.to_string()),
        _ => None,
    }
}

fn args(v: &Value, n: usize) -> Option<&Vec<Value>> {
    v.as_array().filter(|a| a.len() == n)
}

fn base64(input: &[u8]) -> String {
    const T: &[u8; 64] = b"ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";
    let mut out = String::new();
    for c in input.chunks(3) {
        let n = (u32::from(c[0]) << 16)
            | (u32::from(*c.get(1).unwrap_or(&0)) << 8)
            | u32::from(*c.get(2).unwrap_or(&0));
        out.push(T[(n >> 18) as usize & 63] as char);
        out.push(T[(n >> 12) as usize & 63] as char);
        out.push(if c.len() > 1 {
            T[(n >> 6) as usize & 63] as char
        } else {
            '='
        });
        out.push(if c.len() > 2 {
            T[n as usize & 63] as char
        } else {
            '='
        });
    }
    out
}

impl Ctx<'_> {
    fn condition(&self, name: &str, depth: usize) -> Value {
        match self.conditions.get(name) {
            Some(expr) => self.resolve(expr, depth + 1).unwrap_or_else(unknown),
            None => unknown(),
        }
    }

    fn sub(&self, text: &str, extra: &Map<String, Value>, depth: usize) -> Value {
        let mut out = String::new();
        let mut rest = text;
        while let Some(p) = rest.find("${") {
            out.push_str(&rest[..p]);
            let Some(close) = rest[p..].find('}') else {
                out.push_str(&rest[p..]);
                rest = "";
                break;
            };
            let name = &rest[p + 2..p + close];
            rest = &rest[p + close + 1..];
            if let Some(lit) = name.strip_prefix('!') {
                out.push_str("${");
                out.push_str(lit);
                out.push('}');
                continue;
            }
            let v = if let Some(v) = extra.get(name) {
                self.resolve(v, depth + 1).unwrap_or_else(unknown)
            } else if name.contains('.') {
                unknown()
            } else {
                self.resolve(&json!({ "Ref": name }), depth + 1)
                    .unwrap_or_else(unknown)
            };
            match scalar_text(&v) {
                Some(t) => out.push_str(&t),
                None => return unknown(),
            }
        }
        out.push_str(rest);
        Value::String(out)
    }

    /// `None` means `AWS::NoValue`: the property is removed.
    fn resolve(&self, v: &Value, depth: usize) -> Option<Value> {
        if depth > MAX_DEPTH {
            return Some(unknown());
        }
        match v {
            Value::Array(a) => Some(Value::Array(
                a.iter()
                    .filter_map(|x| self.resolve(x, depth + 1))
                    .collect(),
            )),
            Value::Object(m) if m.len() == 1 => {
                let (k, arg) = m.iter().next()?;
                if k == "Ref" || k == "Condition" || k.starts_with("Fn::") {
                    return self.intrinsic(k, arg, depth);
                }
                let mut out = Map::new();
                if let Some(r) = self.resolve(arg, depth + 1) {
                    out.insert(k.clone(), r);
                }
                Some(Value::Object(out))
            }
            Value::Object(m) => {
                let mut out = Map::new();
                for (k, x) in m {
                    if let Some(r) = self.resolve(x, depth + 1) {
                        out.insert(k.clone(), r);
                    }
                }
                Some(Value::Object(out))
            }
            other => Some(other.clone()),
        }
    }

    fn intrinsic(&self, name: &str, arg: &Value, depth: usize) -> Option<Value> {
        let d = depth + 1;
        let res = |x: &Value| self.resolve(x, d).unwrap_or_else(unknown);
        let out = match name {
            "Ref" => {
                let n = arg.as_str()?;
                if let Some(p) = pseudo(n) {
                    return p;
                }
                match self.params.get(n) {
                    Some(v) => v.clone(),
                    // A resource reference is a physical id: unknown.
                    None => unknown(),
                }
            }
            "Condition" => self.condition(arg.as_str().unwrap_or(""), depth),
            "Fn::Sub" => match arg {
                Value::String(s) => self.sub(s, &Map::new(), d),
                Value::Array(a) if a.len() == 2 && a[0].is_string() => self.sub(
                    a[0].as_str().unwrap_or(""),
                    a[1].as_object().unwrap_or(&Map::new()),
                    d,
                ),
                _ => unknown(),
            },
            "Fn::Join" => match args(arg, 2) {
                Some(a) => match (res(&a[0]), res(&a[1])) {
                    (Value::String(sep), Value::Array(items)) => {
                        let parts: Option<Vec<String>> = items.iter().map(scalar_text).collect();
                        parts.map_or_else(unknown, |p| Value::String(p.join(&sep)))
                    }
                    _ => unknown(),
                },
                None => unknown(),
            },
            "Fn::Select" => match args(arg, 2) {
                Some(a) => {
                    let idx = match res(&a[0]) {
                        Value::Number(n) => n.as_u64().map(|x| x as usize),
                        Value::String(s) => s.parse().ok(),
                        _ => None,
                    };
                    match (idx, res(&a[1])) {
                        (Some(i), Value::Array(l)) => l.get(i).cloned().unwrap_or_else(unknown),
                        _ => unknown(),
                    }
                }
                None => unknown(),
            },
            "Fn::Split" => match args(arg, 2) {
                Some(a) => match (res(&a[0]), res(&a[1])) {
                    (Value::String(sep), Value::String(s)) if !sep.is_empty() => Value::Array(
                        s.split(sep.as_str())
                            .map(|p| Value::String(p.to_owned()))
                            .collect(),
                    ),
                    _ => unknown(),
                },
                None => unknown(),
            },
            "Fn::If" => match args(arg, 3) {
                Some(a) => {
                    let c = match &a[0] {
                        Value::String(n) => self.condition(n, d),
                        other => res(other),
                    };
                    return match c {
                        Value::Bool(true) => self.resolve(&a[1], d),
                        Value::Bool(false) => self.resolve(&a[2], d),
                        _ => Some(unknown()),
                    };
                }
                None => unknown(),
            },
            "Fn::Equals" => match args(arg, 2) {
                Some(a) => {
                    let (x, y) = (res(&a[0]), res(&a[1]));
                    if is_unknown(&x)
                        || is_unknown(&y)
                        || contains_unknown(&x)
                        || contains_unknown(&y)
                    {
                        unknown()
                    } else {
                        Value::Bool(x == y)
                    }
                }
                None => unknown(),
            },
            "Fn::And" | "Fn::Or" => match arg.as_array() {
                Some(a) => {
                    let and = name == "Fn::And";
                    let vals: Vec<Value> = a.iter().map(res).collect();
                    let decisive = Value::Bool(!and);
                    if vals.contains(&decisive) {
                        decisive
                    } else if vals.iter().all(|v| *v == Value::Bool(and)) {
                        Value::Bool(and)
                    } else {
                        unknown()
                    }
                }
                None => unknown(),
            },
            "Fn::Not" => match arg.as_array().and_then(|a| a.first()).map(res) {
                Some(Value::Bool(b)) => Value::Bool(!b),
                _ => unknown(),
            },
            "Fn::FindInMap" => match arg.as_array().filter(|a| a.len() == 3) {
                Some(a) => {
                    let (m, k1, k2) = (res(&a[0]), res(&a[1]), res(&a[2]));
                    match (m.as_str(), k1.as_str(), k2.as_str()) {
                        (Some(m), Some(k1), Some(k2)) => self
                            .mappings
                            .get(m)
                            .and_then(|x| x.get(k1))
                            .and_then(|x| x.get(k2))
                            .cloned()
                            .unwrap_or_else(unknown),
                        _ => unknown(),
                    }
                }
                None => unknown(),
            },
            "Fn::Base64" => match res(arg) {
                Value::String(s) => Value::String(base64(s.as_bytes())),
                _ => unknown(),
            },
            "Fn::Length" => match res(arg) {
                Value::Array(a) => json!(a.len()),
                _ => unknown(),
            },
            // GetAtt, ImportValue, GetAZs, Transform, Cidr, ...
            _ => unknown(),
        };
        Some(out)
    }
}

fn contains_unknown(v: &Value) -> bool {
    match v {
        Value::Object(m) => m.contains_key("__unknown__") || m.values().any(contains_unknown),
        Value::Array(a) => a.iter().any(contains_unknown),
        _ => false,
    }
}

/// Resolve a template into the shared resource shape.
#[must_use]
pub fn load_template(t: &Value, doc_spans: &SpanIndex) -> (Value, SpanIndex) {
    let null = Value::Null;
    let empty = Map::new();
    let res_map = t
        .get("Resources")
        .and_then(Value::as_object)
        .unwrap_or(&empty);
    let mut params = HashMap::new();
    if let Some(ps) = t.get("Parameters").and_then(Value::as_object) {
        for (n, p) in ps {
            let list = p
                .get("Type")
                .and_then(Value::as_str)
                .is_some_and(|ty| ty == "CommaDelimitedList" || ty.starts_with("List<"));
            let v = match p.get("Default") {
                Some(Value::String(s)) if list => Value::Array(
                    s.split(',')
                        .map(|x| Value::String(x.trim().to_owned()))
                        .collect(),
                ),
                Some(d) => d.clone(),
                None => unknown(),
            };
            params.insert(n.clone(), v);
        }
    }
    let ctx = Ctx {
        params,
        mappings: t.get("Mappings").unwrap_or(&null),
        conditions: t.get("Conditions").unwrap_or(&null),
    };
    let mut out = Vec::new();
    let mut spans = SpanIndex::new();
    for (id, r) in res_map {
        let Some(ty) = r.get("Type").and_then(Value::as_str) else {
            continue;
        };
        if let Some(c) = r.get("Condition").and_then(Value::as_str)
            && ctx.condition(c, 0) == Value::Bool(false)
        {
            continue;
        }
        let attrs = r
            .get("Properties")
            .and_then(|p| ctx.resolve(p, 0))
            .filter(Value::is_object)
            .unwrap_or_else(|| json!({}));
        let n = out.len();
        out.push(json!({
            "format": "cloudformation",
            "type": ty,
            "name": id,
            "address": id,
            "attributes": attrs,
        }));
        let src = push_token("/Resources", id);
        let dst = format!("/resources/{n}");
        let props = format!("{src}/Properties");
        for (p, s) in doc_spans.iter() {
            if p == &src {
                spans.insert(dst.clone(), s.clone());
            } else if let Some(rest) = p.strip_prefix(&props)
                && (rest.is_empty() || rest.starts_with('/'))
            {
                spans.insert(format!("{dst}/attributes{rest}"), s.clone());
            }
        }
        if spans.get(&dst).is_none() {
            spans.insert(
                dst,
                Span {
                    file: None,
                    start: 1,
                    end: 1,
                },
            );
        }
    }
    (json!({ "resources": out }), spans)
}
