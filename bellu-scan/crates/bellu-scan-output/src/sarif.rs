//! SARIF 2.1.0 writer (Requirement 4.2, 4.3).
//!
//! One `run`. `tool.driver.rules` holds one entry per distinct rule id in
//! order of first appearance; each result points at its rule by `ruleIndex`.
//! `partialFingerprints["belluScan/v1"]` carries the Stable_ID so code hosts
//! track a result across line moves. Suppressed Findings are not results.
use std::collections::HashMap;

use bellu_scan_finding::{Finding, Report, Severity};
use serde_json::{Map, Value, json};

use crate::OutputError;

pub const SARIF_VERSION: &str = "2.1.0";
pub const SARIF_SCHEMA_URI: &str = "https://json.schemastore.org/sarif-2.1.0.json";
/// Key of the Stable_ID in `partialFingerprints`.
pub const FINGERPRINT_KEY: &str = "belluScan/v1";

/// SARIF `level` for a severity: critical and high are `error`, medium is
/// `warning`, low and info are `note`.
pub const fn level(severity: Severity) -> &'static str {
    match severity {
        Severity::Critical | Severity::High => "error",
        Severity::Medium => "warning",
        Severity::Low | Severity::Info => "note",
    }
}

/// Percent-encodes a Target-relative path as a URI reference. `/` and the RFC
/// 3986 unreserved characters stay as they are.
fn uri(path: &str) -> String {
    let mut out = String::with_capacity(path.len());
    for b in path.bytes() {
        if b.is_ascii_alphanumeric() || matches!(b, b'/' | b'-' | b'.' | b'_' | b'~') {
            out.push(b as char);
        } else {
            out.push_str(&format!("%{b:02X}"));
        }
    }
    out
}

fn text_or<'a>(s: &'a str, fallback: &'a str) -> &'a str {
    if s.trim().is_empty() { fallback } else { s }
}

fn rule(f: &Finding) -> Value {
    let mut r = Map::new();
    r.insert("id".into(), json!(f.rule_id()));
    r.insert(
        "shortDescription".into(),
        json!({ "text": text_or(f.title(), f.rule_id()) }),
    );
    if !f.description().trim().is_empty() {
        r.insert("fullDescription".into(), json!({ "text": f.description() }));
    }
    if let Some(res) = f.resolution().filter(|s| !s.trim().is_empty()) {
        r.insert("help".into(), json!({ "text": res }));
    }
    r.insert(
        "defaultConfiguration".into(),
        json!({ "level": level(f.severity()) }),
    );
    r.insert(
        "properties".into(),
        json!({ "tags": f.tags().iter().collect::<Vec<_>>() }),
    );
    Value::Object(r)
}

fn result(f: &Finding, rule_index: usize) -> Value {
    let mut region = json!({ "startLine": f.start_line(), "endLine": f.end_line() });
    if !f.evidence().is_empty() {
        region["snippet"] = json!({ "text": f.evidence() });
    }
    json!({
        "ruleId": f.rule_id(),
        "ruleIndex": rule_index,
        "level": level(f.severity()),
        "message": { "text": text_or(f.title(), f.rule_id()) },
        "locations": [{
            "physicalLocation": {
                "artifactLocation": { "uri": uri(f.file().as_str()), "uriBaseId": "%SRCROOT%" },
                "region": region,
            }
        }],
        "partialFingerprints": { FINGERPRINT_KEY: f.stable_id() },
        "properties": {
            "severity": f.severity().as_str(),
            "kind": f.kind(),
            "engines": f.engines().iter().collect::<Vec<_>>(),
            "tags": f.tags().iter().collect::<Vec<_>>(),
        },
    })
}

/// Builds the SARIF document.
pub fn document(report: &Report) -> Value {
    let mut rules = Vec::new();
    let mut index: HashMap<&str, usize> = HashMap::new();
    let mut results = Vec::with_capacity(report.findings.len());
    for f in &report.findings {
        let i = *index.entry(f.rule_id()).or_insert_with(|| {
            rules.push(rule(f));
            rules.len() - 1
        });
        results.push(result(f, i));
    }
    let notifications: Vec<Value> = report
        .warnings
        .iter()
        .map(|w| {
            json!({
                "level": "warning",
                "message": { "text": w.message },
                "descriptor": { "id": w.code },
            })
        })
        .collect();
    json!({
        "$schema": SARIF_SCHEMA_URI,
        "version": SARIF_VERSION,
        "runs": [{
            "tool": { "driver": {
                "name": report.tool.name,
                "version": report.tool.version,
                "semanticVersion": report.tool.version,
                "rules": rules,
                "properties": { "rulePackVersion": report.tool.rule_pack_version },
            } },
            "results": results,
            "invocations": [{
                "executionSuccessful": true,
                "toolExecutionNotifications": notifications,
            }],
        }],
    })
}

pub fn render(report: &Report) -> Result<String, OutputError> {
    let mut s = serde_json::to_string_pretty(&document(report))?;
    s.push('\n');
    Ok(s)
}
