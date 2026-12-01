//! CycloneDX 1.6 JSON writer (Requirement 4.6, 4.7).
//!
//! Components are unique by purl and sorted by it; the purl is the
//! `bom-ref`. A Report with no packages yields a valid document whose
//! `components` list is empty. The output is a pure function of the Report:
//! there is no timestamp, and `serialNumber` is derived from the content.
use std::collections::{BTreeMap, BTreeSet};

use bellu_scan_finding::{Package, Relationship, Report, sha256_hex};
use serde_json::{Map, Value, json};

use crate::OutputError;

pub const SPEC_VERSION: &str = "1.6";
pub const SCHEMA_URI: &str = "http://cyclonedx.org/schema/bom-1.6.schema.json";
/// `bom-ref` of the scanned Target (`metadata.component`).
pub const ROOT_REF: &str = "bellu-scan:target";

/// SPDX license ids common enough to write as `license.id`. The CycloneDX
/// schema restricts `id` to the SPDX list, and bellu-scan carries no full
/// list, so any other value is written as `license.name`.
pub(crate) const COMMON_SPDX_IDS: &[&str] = &[
    "0BSD",
    "AGPL-3.0-only",
    "AGPL-3.0-or-later",
    "Apache-2.0",
    "BSD-2-Clause",
    "BSD-3-Clause",
    "BSL-1.0",
    "CC0-1.0",
    "CC-BY-4.0",
    "EPL-1.0",
    "EPL-2.0",
    "GPL-2.0-only",
    "GPL-2.0-or-later",
    "GPL-3.0-only",
    "GPL-3.0-or-later",
    "ISC",
    "LGPL-2.1-only",
    "LGPL-2.1-or-later",
    "LGPL-3.0-only",
    "LGPL-3.0-or-later",
    "MIT",
    "MPL-2.0",
    "Unlicense",
    "Zlib",
];

pub(crate) fn is_id_token(t: &str) -> bool {
    !t.is_empty()
        && t.chars()
            .all(|c| c.is_ascii_alphanumeric() || matches!(c, '.' | '-' | '+' | ':'))
}

/// A compound SPDX expression: at least one `AND`/`OR`/`WITH` operator and
/// only license-id-shaped operands.
pub(crate) fn is_compound_expression(s: &str) -> bool {
    let spaced = s.replace(['(', ')'], " ");
    let mut operator = false;
    for t in spaced.split_whitespace() {
        match t {
            "AND" | "OR" | "WITH" => operator = true,
            _ if is_id_token(t) => {}
            _ => return false,
        }
    }
    operator
}

/// License choice: a compound expression is written as one `expression`
/// (several licenses are joined with `AND`); otherwise each value becomes a
/// `license` with `id` when it is a known SPDX id and `name` when not.
pub(crate) fn licenses(values: &BTreeSet<String>) -> Vec<Value> {
    if values.iter().any(|v| is_compound_expression(v))
        && values
            .iter()
            .all(|v| is_compound_expression(v) || is_id_token(v))
    {
        let expr = if values.len() == 1 {
            values.iter().next().cloned().unwrap_or_default()
        } else {
            values
                .iter()
                .map(|v| {
                    if is_compound_expression(v) {
                        format!("({v})")
                    } else {
                        v.clone()
                    }
                })
                .collect::<Vec<_>>()
                .join(" AND ")
        };
        return vec![json!({ "expression": expr })];
    }
    values
        .iter()
        .map(|v| {
            if COMMON_SPDX_IDS.contains(&v.as_str()) {
                json!({ "license": { "id": v } })
            } else {
                json!({ "license": { "name": v } })
            }
        })
        .collect()
}

/// One merged component: packages that share a purl (the same dependency
/// found in several lockfiles) become one.
pub(crate) struct Merged<'a> {
    pub(crate) first: &'a Package,
    pub(crate) licenses: BTreeSet<String>,
    pub(crate) sources: BTreeSet<&'a str>,
}

fn component(purl: &str, m: &Merged<'_>) -> Value {
    let p = m.first;
    let mut c = Map::new();
    c.insert("type".into(), json!("library"));
    c.insert("bom-ref".into(), json!(purl));
    c.insert("name".into(), json!(p.name));
    if !p.version.is_empty() {
        c.insert("version".into(), json!(p.version));
    }
    c.insert("purl".into(), json!(purl));
    if let Some(cpe) = p.cpe.as_deref().filter(|s| !s.is_empty()) {
        c.insert("cpe".into(), json!(cpe));
    }
    if !m.licenses.is_empty() {
        c.insert("licenses".into(), Value::Array(licenses(&m.licenses)));
    }
    let mut props = vec![
        json!({ "name": "bellu-scan:ecosystem", "value": p.ecosystem }),
        json!({ "name": "bellu-scan:relationship", "value": relationship(p.relationship) }),
    ];
    props.extend(
        m.sources
            .iter()
            .map(|s| json!({ "name": "bellu-scan:source_file", "value": s })),
    );
    c.insert("properties".into(), Value::Array(props));
    Value::Object(c)
}

fn relationship(r: Relationship) -> &'static str {
    match r {
        Relationship::Direct => "direct",
        Relationship::Transitive => "transitive",
        Relationship::Unknown => "unknown",
    }
}

/// `urn:uuid:` derived from the document content (RFC 4122 layout, version
/// nibble 5, variant `8`).
pub(crate) fn serial_number(seed: &str) -> String {
    let h = sha256_hex(seed.as_bytes());
    format!(
        "urn:uuid:{}-{}-5{}-8{}-{}",
        &h[0..8],
        &h[8..12],
        &h[13..16],
        &h[17..20],
        &h[20..32]
    )
}

/// The package graph both SBOM formats share: components unique by purl,
/// edges only between known components, and the direct packages.
pub(crate) struct Graph<'a> {
    pub(crate) merged: BTreeMap<&'a str, Merged<'a>>,
    pub(crate) edges: BTreeMap<&'a str, BTreeSet<&'a str>>,
    pub(crate) roots: Vec<&'a str>,
}

pub(crate) fn graph(report: &Report) -> Graph<'_> {
    let mut merged: BTreeMap<&str, Merged<'_>> = BTreeMap::new();
    for p in &report.packages {
        let m = merged.entry(p.purl.as_str()).or_insert_with(|| Merged {
            first: p,
            licenses: BTreeSet::new(),
            sources: BTreeSet::new(),
        });
        m.licenses
            .extend(p.licenses.iter().filter(|l| !l.is_empty()).cloned());
        m.sources.insert(p.source_file.as_str());
        if p.relationship == Relationship::Direct {
            m.first = p;
        }
    }
    // Edges only between known components; every component is listed, with an
    // empty set when it is a leaf.
    let mut edges: BTreeMap<&str, BTreeSet<&str>> =
        merged.keys().map(|k| (*k, BTreeSet::new())).collect();
    for d in &report.dependencies {
        if merged.contains_key(d.to.as_str())
            && let Some(set) = edges.get_mut(d.from.as_str())
        {
            set.insert(d.to.as_str());
        }
    }
    let roots: Vec<&str> = merged
        .iter()
        .filter(|(_, m)| m.first.relationship == Relationship::Direct)
        .map(|(k, _)| *k)
        .collect();
    Graph {
        merged,
        edges,
        roots,
    }
}

/// Builds the CycloneDX document.
pub fn document(report: &Report) -> Value {
    let Graph {
        merged,
        edges,
        roots,
    } = graph(report);
    let components: Vec<Value> = merged.iter().map(|(purl, m)| component(purl, m)).collect();
    let mut dependencies = vec![json!({ "ref": ROOT_REF, "dependsOn": roots })];
    dependencies.extend(
        edges
            .iter()
            .map(|(r, to)| json!({ "ref": r, "dependsOn": to.iter().collect::<Vec<_>>() })),
    );

    let seed = format!(
        "{}\0{}\0{}",
        report.target,
        Value::Array(components.clone()),
        Value::Array(dependencies.clone())
    );
    json!({
        "$schema": SCHEMA_URI,
        "bomFormat": "CycloneDX",
        "specVersion": SPEC_VERSION,
        "serialNumber": serial_number(&seed),
        "version": 1,
        "metadata": {
            "tools": { "components": [{
                "type": "application",
                "name": report.tool.name,
                "version": report.tool.version,
            }] },
            "component": {
                "type": "application",
                "bom-ref": ROOT_REF,
                "name": report.target,
            },
        },
        "components": components,
        "dependencies": dependencies,
    })
}

pub fn render(report: &Report) -> Result<String, OutputError> {
    let mut s = serde_json::to_string_pretty(&document(report))?;
    s.push('\n');
    Ok(s)
}
