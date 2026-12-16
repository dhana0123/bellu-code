//! Terraform plan JSON (`terraform show -json`, `*.tfplan.json`, Req 23.15).
//!
//! The planned resource values become the same resource shape the HCL loader
//! produces (`format` terraform, `type`, `name`, `address`, `mode`,
//! `attributes`; nested blocks are arrays of objects), so every Terraform rule
//! applies unchanged. Values the plan marks as known only after apply become
//! the unknown sentinel (Req 23.5).
use serde_json::{Map, Value, json};

use crate::span::{Span, SpanIndex, push_token};
use crate::unknown;

const MAX_DEPTH: usize = 32;

/// A plan document has both version keys and a planned state.
#[must_use]
pub fn is_tfplan(v: &Value) -> bool {
    v.get("terraform_version").is_some_and(Value::is_string)
        && v.get("format_version").is_some_and(Value::is_string)
        && (v.get("planned_values").is_some_and(Value::is_object)
            || v.get("resource_changes").is_some_and(Value::is_array))
}

/// True for the file names this loader owns.
#[must_use]
pub fn is_tfplan_name(name: &str) -> bool {
    name.to_ascii_lowercase().ends_with(".tfplan.json")
}

/// Replaces every value the plan flags in `after_unknown` with the sentinel.
fn mark_unknown(after: &Value, unk: &Value, depth: usize) -> Value {
    if depth > MAX_DEPTH {
        return after.clone();
    }
    match (after, unk) {
        (_, Value::Bool(true)) => unknown(),
        (Value::Object(m), Value::Object(u)) => {
            let mut out = m.clone();
            for (k, uv) in u {
                match (m.get(k), uv) {
                    (_, Value::Bool(true)) => {
                        out.insert(k.clone(), unknown());
                    }
                    (Some(av), _) => {
                        out.insert(k.clone(), mark_unknown(av, uv, depth + 1));
                    }
                    (None, Value::Object(_) | Value::Array(_)) => {}
                    _ => {}
                }
            }
            Value::Object(out)
        }
        (Value::Array(a), Value::Array(u)) => Value::Array(
            a.iter()
                .enumerate()
                .map(|(i, av)| {
                    u.get(i)
                        .map_or_else(|| av.clone(), |uv| mark_unknown(av, uv, depth + 1))
                })
                .collect(),
        ),
        _ => after.clone(),
    }
}

fn collect_planned(module: &Value, path: &str, out: &mut Vec<(String, Value)>, depth: usize) {
    if depth > MAX_DEPTH {
        return;
    }
    if let Some(rs) = module.get("resources").and_then(Value::as_array) {
        for (i, r) in rs.iter().enumerate() {
            out.push((
                push_token(&format!("{path}/resources"), &i.to_string()),
                r.clone(),
            ));
        }
    }
    if let Some(cs) = module.get("child_modules").and_then(Value::as_array) {
        for (i, c) in cs.iter().enumerate() {
            let p = push_token(&format!("{path}/child_modules"), &i.to_string());
            collect_planned(c, &p, out, depth + 1);
        }
    }
}

/// Loads a plan. Returns the document value (`{ "resources": [...] }`) and
/// its spans (pointers into the plan file are mapped to `/resources/<n>`).
#[must_use]
pub fn load_plan(plan: &Value, plan_spans: &SpanIndex) -> (Value, SpanIndex) {
    let mut out = Vec::new();
    let mut spans = SpanIndex::new();
    // (pointer in the plan file, attribute pointer, resource)
    let mut found: Vec<(String, String, Value)> = Vec::new();
    if let Some(changes) = plan.get("resource_changes").and_then(Value::as_array) {
        for (i, rc) in changes.iter().enumerate() {
            let src = push_token("/resource_changes", &i.to_string());
            let change = rc.get("change").unwrap_or(&Value::Null);
            // A resource that only goes away has no planned values.
            let Some(after) = change.get("after").filter(|a| a.is_object()) else {
                continue;
            };
            let unk = change.get("after_unknown").unwrap_or(&Value::Null);
            found.push((
                src.clone(),
                format!("{src}/change/after"),
                json!({
                    "type": rc.get("type"),
                    "name": rc.get("name"),
                    "address": rc.get("address"),
                    "mode": rc.get("mode"),
                    "attributes": mark_unknown(after, unk, 0),
                }),
            ));
        }
    } else if let Some(root) = plan.pointer("/planned_values/root_module") {
        let mut list = Vec::new();
        collect_planned(root, "/planned_values/root_module", &mut list, 0);
        for (src, r) in list {
            found.push((
                src.clone(),
                format!("{src}/values"),
                json!({
                    "type": r.get("type"),
                    "name": r.get("name"),
                    "address": r.get("address"),
                    "mode": r.get("mode"),
                    "attributes": r.get("values").cloned().unwrap_or_else(|| json!({})),
                }),
            ));
        }
    }
    for (src, attr_src, r) in found {
        let (Some(ty), Some(name)) = (
            r.get("type").and_then(Value::as_str),
            r.get("name").and_then(Value::as_str),
        ) else {
            continue;
        };
        if r.get("mode").and_then(Value::as_str) == Some("data") {
            continue;
        }
        let address = r
            .get("address")
            .and_then(Value::as_str)
            .map_or_else(|| format!("{ty}.{name}"), str::to_owned);
        let mut attrs = r.get("attributes").cloned().unwrap_or_else(|| json!({}));
        if !attrs.is_object() {
            attrs = Value::Object(Map::new());
        }
        let n = out.len();
        out.push(json!({
            "format": "terraform",
            "type": ty,
            "name": name,
            "address": address,
            "mode": "managed",
            "attributes": attrs,
        }));
        let dst = format!("/resources/{n}");
        for (p, s) in plan_spans.iter() {
            if p == &src {
                spans.insert(dst.clone(), s.clone());
            } else if let Some(rest) = p.strip_prefix(&attr_src)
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
