//! CycloneDX 1.6 XML writer (Requirement 4.6, 4.7).
//!
//! The XML is built from the same [`cyclonedx::document`] value as the JSON
//! writer, so both carry the same components, licenses and dependencies and
//! the same content-derived `serialNumber`. Child elements follow the
//! sequence order the 1.6 XSD requires. The output is byte-stable.
use bellu_scan_finding::Report;
use serde_json::Value;

use crate::cyclonedx;

pub const NAMESPACE: &str = "http://cyclonedx.org/schema/bom/1.6";

/// Escapes text for element content or a double-quoted attribute. Characters
/// XML 1.0 cannot carry become a space; tabs and line breaks too, because the
/// schema types are `normalizedString`.
fn esc(s: &str) -> String {
    let mut out = String::with_capacity(s.len());
    for c in s.chars() {
        match c {
            '&' => out.push_str("&amp;"),
            '<' => out.push_str("&lt;"),
            '>' => out.push_str("&gt;"),
            '"' => out.push_str("&quot;"),
            '\'' => out.push_str("&apos;"),
            c if c.is_control() || matches!(c, '\u{FFFE}' | '\u{FFFF}') => out.push(' '),
            c => out.push(c),
        }
    }
    out
}

fn text(v: &Value, key: &str) -> Option<String> {
    v.get(key).and_then(Value::as_str).map(esc)
}

fn leaf(out: &mut String, indent: usize, name: &str, value: &str) {
    out.push_str(&format!("{:indent$}<{name}>{value}</{name}>\n", ""));
}

fn licenses(out: &mut String, indent: usize, list: &[Value]) {
    let pad = indent + 2;
    out.push_str(&format!("{:indent$}<licenses>\n", ""));
    for item in list {
        if let Some(e) = text(item, "expression") {
            leaf(out, pad, "expression", &e);
        } else if let Some(l) = item.get("license") {
            out.push_str(&format!("{:pad$}<license>\n", ""));
            if let Some(id) = text(l, "id") {
                leaf(out, pad + 2, "id", &id);
            } else if let Some(n) = text(l, "name") {
                leaf(out, pad + 2, "name", &n);
            }
            out.push_str(&format!("{:pad$}</license>\n", ""));
        }
    }
    out.push_str(&format!("{:indent$}</licenses>\n", ""));
}

fn properties(out: &mut String, indent: usize, list: &[Value]) {
    out.push_str(&format!("{:indent$}<properties>\n", ""));
    for p in list {
        let name = text(p, "name").unwrap_or_default();
        let value = text(p, "value").unwrap_or_default();
        out.push_str(&format!(
            "{:pad$}<property name=\"{name}\">{value}</property>\n",
            "",
            pad = indent + 2
        ));
    }
    out.push_str(&format!("{:indent$}</properties>\n", ""));
}

/// One `component`. `with_properties` is false for the metadata component.
fn component(out: &mut String, indent: usize, c: &Value) {
    let ty = text(c, "type").unwrap_or_default();
    let bom_ref = text(c, "bom-ref").unwrap_or_default();
    out.push_str(&format!(
        "{:indent$}<component type=\"{ty}\" bom-ref=\"{bom_ref}\">\n",
        ""
    ));
    let pad = indent + 2;
    leaf(out, pad, "name", &text(c, "name").unwrap_or_default());
    if let Some(v) = text(c, "version") {
        leaf(out, pad, "version", &v);
    }
    if let Some(l) = c.get("licenses").and_then(Value::as_array) {
        licenses(out, pad, l);
    }
    if let Some(v) = text(c, "cpe") {
        leaf(out, pad, "cpe", &v);
    }
    if let Some(v) = text(c, "purl") {
        leaf(out, pad, "purl", &v);
    }
    if let Some(p) = c.get("properties").and_then(Value::as_array) {
        properties(out, pad, p);
    }
    out.push_str(&format!("{:indent$}</component>\n", ""));
}

/// Renders the CycloneDX 1.6 XML document.
pub fn render(report: &Report) -> String {
    let doc = cyclonedx::document(report);
    let serial = text(&doc, "serialNumber").unwrap_or_default();
    let mut out = String::from("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n");
    out.push_str(&format!(
        "<bom xmlns=\"{NAMESPACE}\" serialNumber=\"{serial}\" version=\"1\">\n"
    ));
    out.push_str("  <metadata>\n    <tools>\n      <components>\n");
    if let Some(tools) = doc["metadata"]["tools"]["components"].as_array() {
        for t in tools {
            out.push_str("        <component type=\"application\">\n");
            leaf(&mut out, 10, "name", &text(t, "name").unwrap_or_default());
            leaf(
                &mut out,
                10,
                "version",
                &text(t, "version").unwrap_or_default(),
            );
            out.push_str("        </component>\n");
        }
    }
    out.push_str("      </components>\n    </tools>\n");
    component(&mut out, 4, &doc["metadata"]["component"]);
    out.push_str("  </metadata>\n");
    match doc["components"].as_array().filter(|a| !a.is_empty()) {
        Some(list) => {
            out.push_str("  <components>\n");
            for c in list {
                component(&mut out, 4, c);
            }
            out.push_str("  </components>\n");
        }
        None => out.push_str("  <components/>\n"),
    }
    out.push_str("  <dependencies>\n");
    for d in doc["dependencies"].as_array().into_iter().flatten() {
        let r = text(d, "ref").unwrap_or_default();
        let to: Vec<&Value> = d["dependsOn"].as_array().into_iter().flatten().collect();
        if to.is_empty() {
            out.push_str(&format!("    <dependency ref=\"{r}\"/>\n"));
            continue;
        }
        out.push_str(&format!("    <dependency ref=\"{r}\">\n"));
        for t in to {
            let t = esc(t.as_str().unwrap_or_default());
            out.push_str(&format!("      <dependency ref=\"{t}\"/>\n"));
        }
        out.push_str("    </dependency>\n");
    }
    out.push_str("  </dependencies>\n</bom>\n");
    out
}
