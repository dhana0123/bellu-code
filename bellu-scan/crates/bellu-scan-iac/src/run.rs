//! Applies compiled rules to loaded documents and maps results to lines.
use std::path::PathBuf;
use std::sync::atomic::{AtomicU64, Ordering};

use serde_json::Value;

use crate::eval::{CompiledRule, EvalError, Hit};
use crate::span::{Span, push_token};
use crate::{IacDoc, IacFormat, contains_unknown, load_file, load_terraform};

/// A rule result with its location.
#[derive(Debug, Clone, PartialEq)]
pub struct Match {
    /// Index into the rule slice.
    pub rule: usize,
    pub msg: String,
    /// 1-based inclusive lines. `file` is `None` for the document's file.
    pub span: Span,
    /// `Kind/name`, Terraform address, or `None`.
    pub resource: Option<String>,
}

/// A problem met while evaluating.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Problem {
    /// A rule ran over its time limit on this file (Req 23.10).
    Timeout {
        rule: usize,
    },
    Failed {
        rule: usize,
        error: String,
    },
}

/// Evaluates every applicable rule (`enabled(rule)` true) on `doc`.
/// `stop` is polled between rules and ends the work early.
pub fn evaluate_doc(
    rules: &[CompiledRule],
    enabled: &dyn Fn(&CompiledRule) -> bool,
    stop: &dyn Fn() -> bool,
    doc: &IacDoc,
    matches: &mut Vec<Match>,
    problems: &mut Vec<Problem>,
) {
    for (idx, rule) in rules.iter().enumerate() {
        if !rule.applies(doc.format) || !enabled(rule) {
            continue;
        }
        if stop() {
            return;
        }
        if matches!(doc.format, IacFormat::Terraform | IacFormat::CloudFormation) {
            let Some(resources) = doc.value.get("resources").and_then(Value::as_array) else {
                continue;
            };
            for (n, res) in resources.iter().enumerate() {
                let base = format!("/resources/{n}");
                match rule.eval(&with_unknown_keys(res)) {
                    Ok(hits) => {
                        let address = res.get("address").and_then(Value::as_str);
                        for h in hits {
                            if points_at_unknown(res, &h.path) {
                                continue;
                            }
                            matches.push(Match {
                                rule: idx,
                                msg: h.msg,
                                span: doc.spans.resolve(&base),
                                resource: address.map(str::to_owned),
                            });
                        }
                    }
                    Err(e) => problems.push(problem(idx, e)),
                }
            }
            continue;
        }
        match rule.eval(&doc.value) {
            Ok(hits) => {
                for h in hits {
                    if points_at_unknown(&doc.value, &h.path) {
                        continue;
                    }
                    let pointer = pointer_for(doc, &h);
                    matches.push(Match {
                        rule: idx,
                        msg: h.msg,
                        span: doc.spans.resolve(&pointer),
                        resource: resource_name(doc),
                    });
                }
            }
            Err(e) => problems.push(problem(idx, e)),
        }
    }
}

/// Adds `unknown_keys` (`{attribute: true}` for every top-level attribute
/// that holds the unknown sentinel) so a rule can stay silent about values it
/// cannot see (`not input.unknown_keys["encrypted"]`, Req 23.5).
fn with_unknown_keys(res: &Value) -> Value {
    let mut out = res.clone();
    let mut keys = serde_json::Map::new();
    if let Some(attrs) = res.get("attributes").and_then(Value::as_object) {
        for (k, v) in attrs {
            if contains_unknown(v) {
                keys.insert(k.clone(), Value::Bool(true));
            }
        }
    }
    if let Value::Object(m) = &mut out {
        m.insert("unknown_keys".into(), Value::Object(keys));
    }
    out
}

fn problem(rule: usize, e: EvalError) -> Problem {
    match e {
        EvalError::Timeout => Problem::Timeout { rule },
        EvalError::Failed(error) => Problem::Failed { rule, error },
    }
}

fn token_text(t: &Value) -> String {
    match t {
        Value::String(s) => s.clone(),
        other => other.to_string(),
    }
}

/// RFC 6901 pointer for a result path. A path through `pod_specs/<i>` is
/// rewritten to the real location of that pod spec in the manifest.
fn pointer_for(doc: &IacDoc, hit: &Hit) -> String {
    let mut p = String::new();
    let mut toks = hit.path.iter();
    if doc.format == IacFormat::Kubernetes
        && matches!(hit.path.first(), Some(Value::String(s)) if s == "pod_specs")
        && let Some(i) = hit.path.get(1).and_then(Value::as_u64)
        && let Some(real) = doc
            .value
            .get("pod_specs")
            .and_then(|a| a.get(usize::try_from(i).unwrap_or(usize::MAX)))
            .and_then(|s| s.get("path"))
            .and_then(Value::as_str)
    {
        p.push_str(real);
        // Skip `pod_specs`, the index and the `spec` key.
        toks.next();
        toks.next();
        if matches!(hit.path.get(2), Some(Value::String(s)) if s == "spec") {
            toks.next();
        }
    }
    for t in toks {
        p = push_token(&p, &token_text(t));
    }
    p
}

/// True when the value a result points at holds the unknown sentinel, so no
/// finding depends on an unknown value (Req 23.5).
fn points_at_unknown(root: &Value, path: &[Value]) -> bool {
    if path.is_empty() {
        return false;
    }
    let mut cur = root;
    for t in path {
        let next = match (cur, t) {
            (Value::Object(m), Value::String(k)) => m.get(k),
            (Value::Array(a), Value::Number(n)) => n
                .as_u64()
                .and_then(|i| a.get(usize::try_from(i).unwrap_or(usize::MAX))),
            // A string that is not a key (for example a container name) ends
            // the walk without a verdict.
            _ => return false,
        };
        match next {
            Some(v) => cur = v,
            // A key missing below an unknown value is unknown too.
            None => return crate::is_unknown(cur),
        }
    }
    contains_unknown(cur)
}

fn resource_name(doc: &IacDoc) -> Option<String> {
    if !matches!(
        doc.format,
        IacFormat::Kubernetes | IacFormat::Crossplane | IacFormat::Knative
    ) {
        return None;
    }
    let kind = doc.value.get("kind")?.as_str()?;
    let name = doc.value.pointer("/metadata/name").and_then(Value::as_str);
    Some(match name {
        Some(n) => format!("{kind}/{n}"),
        None => kind.to_owned(),
    })
}

static FIXTURE_DIRS: AtomicU64 = AtomicU64::new(0);

/// Result count of `rule` on one fixture file. The file kind comes from
/// `name` (`x.fail.yaml`, `x.pass.tf`, `x.fail.dockerfile`). Used by
/// `bellu-scan rules test` and the corpus tests (Req 26.2 to 26.4).
pub fn run_fixture(rule: &CompiledRule, name: &str, text: &str) -> Result<usize, String> {
    let stem = name.rsplit(['/', '\\']).next().unwrap_or(name);
    let docs = if stem.ends_with(".tf") {
        let dir = fixture_dir()?;
        let written = std::fs::write(dir.join("main.tf"), text);
        let out = written
            .map_err(|e| format!("cannot write fixture {name}: {e}"))
            .map(|()| load_terraform(&dir, std::slice::from_ref(&dir)));
        let _ = std::fs::remove_dir_all(&dir);
        let out = out?;
        if let Some(w) = out.warnings.first() {
            return Err(format!("{name}: {}", w.message));
        }
        out.docs
    } else {
        let out = load_file(stem, text);
        if let Some(w) = out.warnings.first() {
            return Err(format!("{name}: {}", w.message));
        }
        out.docs
    };
    let mut matches = Vec::new();
    let mut problems = Vec::new();
    let rules = std::slice::from_ref(rule);
    for d in &docs {
        evaluate_doc(rules, &|_| true, &|| false, d, &mut matches, &mut problems);
    }
    match problems.first() {
        Some(Problem::Timeout { .. }) => Err(format!("{name}: evaluation timed out")),
        Some(Problem::Failed { error, .. }) => Err(format!("{name}: {error}")),
        None => Ok(matches.len()),
    }
}

fn fixture_dir() -> Result<PathBuf, String> {
    let n = FIXTURE_DIRS.fetch_add(1, Ordering::Relaxed);
    let d = std::env::temp_dir().join(format!("bellu-iac-fixture-{}-{n}", std::process::id()));
    std::fs::create_dir_all(&d).map_err(|e| format!("cannot create {}: {e}", d.display()))?;
    Ok(d)
}
