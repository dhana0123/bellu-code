//! CycloneDX 1.x readers (JSON and XML) for SBOM import.
use bellu_scan_finding::Relationship;
use serde_json::Value;

use crate::import::{MAX_COMPONENTS, MAX_DEPTH, RawComp, RawDoc};
use crate::xml::Node;

/// Property bellu-scan's own writer uses for the relationship.
const REL_PROPERTY: &str = "bellu-scan:relationship";

fn relationship(s: &str) -> Option<Relationship> {
    match s {
        "direct" => Some(Relationship::Direct),
        "transitive" => Some(Relationship::Transitive),
        "unknown" => Some(Relationship::Unknown),
        _ => None,
    }
}

fn str_of(v: &Value, key: &str) -> Option<String> {
    v.get(key).and_then(Value::as_str).map(str::to_owned)
}

fn check_version(spec: Option<&str>) -> Result<(), String> {
    match spec {
        None => Err("invalid CycloneDX document: missing specVersion".to_owned()),
        Some(s) if s.starts_with("1.") => Ok(()),
        Some(s) => Err(format!("unsupported CycloneDX specVersion {s:?}")),
    }
}

/// `licenses`: `{license: {id|name}}` and `{expression}` entries.
fn json_licenses(v: &Value) -> Vec<String> {
    let mut out = Vec::new();
    for item in v.as_array().into_iter().flatten() {
        if let Some(e) = item.get("expression").and_then(Value::as_str) {
            out.push(e.to_owned());
        } else if let Some(l) = item.get("license")
            && let Some(s) = l
                .get("id")
                .or_else(|| l.get("name"))
                .and_then(Value::as_str)
        {
            out.push(s.to_owned());
        }
    }
    out
}

fn json_components(
    list: &Value,
    depth: usize,
    doc: &mut RawDoc,
    count: &mut usize,
) -> Result<(), String> {
    let Some(items) = list.as_array() else {
        return Err("invalid CycloneDX document: `components` must be an array".to_owned());
    };
    if depth > MAX_DEPTH {
        return Err(format!(
            "components are nested deeper than {MAX_DEPTH} levels"
        ));
    }
    for item in items {
        if !item.is_object() {
            doc.warnings
                .push("a component entry is not an object; skipped".to_owned());
            continue;
        }
        *count += 1;
        if *count > MAX_COMPONENTS {
            return Err(format!("more than {MAX_COMPONENTS} components"));
        }
        let hint = item
            .get("properties")
            .and_then(Value::as_array)
            .into_iter()
            .flatten()
            .find(|p| p.get("name").and_then(Value::as_str) == Some(REL_PROPERTY))
            .and_then(|p| p.get("value").and_then(Value::as_str))
            .and_then(relationship);
        doc.comps.push(RawComp {
            key: str_of(item, "bom-ref"),
            name: str_of(item, "name"),
            version: str_of(item, "version"),
            purl: str_of(item, "purl"),
            cpe: str_of(item, "cpe"),
            licenses: item.get("licenses").map(json_licenses).unwrap_or_default(),
            hint,
            // A `file` entry is part of a file inventory, not a package.
            is_root: item.get("type").and_then(Value::as_str) == Some("file"),
        });
        if let Some(nested) = item.get("components") {
            json_components(nested, depth + 1, doc, count)?;
        }
    }
    Ok(())
}

pub(crate) fn from_json(v: &Value) -> Result<RawDoc, String> {
    if v.get("bomFormat").and_then(Value::as_str) != Some("CycloneDX") {
        return Err("format not recognized: `bomFormat` is not \"CycloneDX\"".to_owned());
    }
    check_version(v.get("specVersion").and_then(Value::as_str))?;
    let mut doc = RawDoc::default();
    if let Some(c) = v.get("components") {
        let mut count = 0;
        json_components(c, 0, &mut doc, &mut count)?;
    }
    let root = v
        .get("metadata")
        .and_then(|m| m.get("component"))
        .and_then(|c| c.get("bom-ref"))
        .and_then(Value::as_str);
    match v.get("dependencies") {
        None => {}
        Some(Value::Array(deps)) => {
            for d in deps {
                let Some(r) = d.get("ref").and_then(Value::as_str) else {
                    continue;
                };
                let to: Vec<String> = d
                    .get("dependsOn")
                    .and_then(Value::as_array)
                    .into_iter()
                    .flatten()
                    .filter_map(|t| t.as_str().map(str::to_owned))
                    .collect();
                if Some(r) == root {
                    doc.root_children = Some(to);
                } else {
                    doc.edges.extend(to.into_iter().map(|t| (r.to_owned(), t)));
                }
            }
        }
        Some(_) => {
            return Err("invalid CycloneDX document: `dependencies` must be an array".to_owned());
        }
    }
    Ok(doc)
}

fn xml_licenses(n: &Node) -> Vec<String> {
    let mut out = Vec::new();
    for item in &n.children {
        match item.name.as_str() {
            "expression" => out.push(item.text.trim().to_owned()),
            "license" => {
                if let Some(s) = item.child_text("id").or_else(|| item.child_text("name")) {
                    out.push(s);
                }
            }
            _ => {}
        }
    }
    out
}

fn xml_components(
    list: &Node,
    depth: usize,
    doc: &mut RawDoc,
    count: &mut usize,
) -> Result<(), String> {
    if depth > MAX_DEPTH {
        return Err(format!(
            "components are nested deeper than {MAX_DEPTH} levels"
        ));
    }
    for item in list.children_named("component") {
        *count += 1;
        if *count > MAX_COMPONENTS {
            return Err(format!("more than {MAX_COMPONENTS} components"));
        }
        let hint = item
            .child("properties")
            .into_iter()
            .flat_map(|p| p.children_named("property"))
            .find(|p| p.attr("name") == Some(REL_PROPERTY))
            .and_then(|p| relationship(p.text.trim()));
        doc.comps.push(RawComp {
            key: item.attr("bom-ref").map(str::to_owned),
            name: item.child_text("name"),
            version: item.child_text("version"),
            purl: item.child_text("purl"),
            cpe: item.child_text("cpe"),
            licenses: item.child("licenses").map(xml_licenses).unwrap_or_default(),
            hint,
            is_root: item.attr("type") == Some("file"),
        });
        if let Some(nested) = item.child("components") {
            xml_components(nested, depth + 1, doc, count)?;
        }
    }
    Ok(())
}

pub(crate) fn from_xml(bom: &Node) -> Result<RawDoc, String> {
    let ns = bom.attr("xmlns").unwrap_or_default();
    let spec = ns
        .rsplit('/')
        .next()
        .filter(|_| ns.contains("cyclonedx.org"));
    check_version(spec).map_err(|e| {
        if spec.is_none() {
            "format not recognized: the <bom> element has no CycloneDX namespace".to_owned()
        } else {
            e
        }
    })?;
    let mut doc = RawDoc::default();
    if let Some(c) = bom.child("components") {
        let mut count = 0;
        xml_components(c, 0, &mut doc, &mut count)?;
    }
    let root = bom
        .child("metadata")
        .and_then(|m| m.child("component"))
        .and_then(|c| c.attr("bom-ref"));
    if let Some(deps) = bom.child("dependencies") {
        for d in deps.children_named("dependency") {
            let Some(r) = d.attr("ref") else { continue };
            let to: Vec<String> = d
                .children_named("dependency")
                .filter_map(|t| t.attr("ref").map(str::to_owned))
                .collect();
            if Some(r) == root {
                doc.root_children = Some(to);
            } else {
                doc.edges.extend(to.into_iter().map(|t| (r.to_owned(), t)));
            }
        }
    }
    Ok(doc)
}
