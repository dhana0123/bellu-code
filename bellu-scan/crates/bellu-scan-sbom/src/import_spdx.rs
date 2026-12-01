//! SPDX 2.x readers (JSON and tag-value) for SBOM import.
use std::collections::{HashMap, HashSet};

use serde_json::Value;

use crate::import::{MAX_COMPONENTS, RawComp, RawDoc};

const DOC_ID: &str = "SPDXRef-DOCUMENT";

/// What both SPDX syntaxes are read into.
#[derive(Default)]
struct Model {
    doc_id: String,
    comps: Vec<RawComp>,
    /// `(from, type, to)`.
    rels: Vec<(String, String, String)>,
    described: Vec<String>,
    /// `LicenseRef-` id to the license name.
    extracted: HashMap<String, String>,
    warnings: Vec<String>,
}

fn check_version(v: &str) -> Result<(), String> {
    if v.starts_with("SPDX-2.") {
        Ok(())
    } else {
        Err(format!("unsupported SPDX version {v:?}; use SPDX 2.x"))
    }
}

fn usable(s: &str) -> Option<&str> {
    let s = s.trim();
    (!s.is_empty() && !matches!(s, "NOASSERTION" | "NONE")).then_some(s)
}

/// Declared license, else concluded license, with `LicenseRef-` resolved.
fn pick_license(
    declared: &str,
    concluded: &str,
    extracted: &HashMap<String, String>,
) -> Vec<String> {
    let Some(l) = usable(declared).or_else(|| usable(concluded)) else {
        return Vec::new();
    };
    vec![extracted.get(l).cloned().unwrap_or_else(|| l.to_owned())]
}

fn finish(m: Model) -> RawDoc {
    let Model {
        doc_id,
        mut comps,
        rels,
        mut described,
        extracted,
        warnings,
    } = m;
    for (a, t, b) in &rels {
        if a == &doc_id && t == "DESCRIBES" {
            described.push(b.clone());
        } else if b == &doc_id && t == "DESCRIBED_BY" {
            described.push(a.clone());
        }
    }
    let roots: HashSet<&str> = described.iter().map(String::as_str).collect();
    for c in &mut comps {
        for l in &mut c.licenses {
            if let Some(name) = extracted.get(l.as_str()) {
                *l = name.clone();
            }
        }
        c.is_root = c.key.as_deref().is_some_and(|k| roots.contains(k));
    }
    let mut doc = RawDoc {
        warnings,
        ..RawDoc::default()
    };
    let mut root_children: Vec<String> = Vec::new();
    for (a, t, b) in rels {
        let (from, to) = match t.as_str() {
            "DEPENDS_ON" => (a, b),
            "DEPENDENCY_OF" => (b, a),
            _ => continue,
        };
        if roots.contains(from.as_str()) {
            root_children.push(to);
        } else {
            doc.edges.push((from, to));
        }
    }
    if !roots.is_empty() {
        doc.root_children = Some(root_children);
    }
    doc.comps = comps;
    doc
}

fn external_ref(c: &mut RawComp, kind: &str, locator: &str) {
    match kind {
        "purl" if c.purl.is_none() => c.purl = Some(locator.to_owned()),
        "cpe23Type" => c.cpe = Some(locator.to_owned()),
        "cpe22Type" if c.cpe.is_none() => c.cpe = Some(locator.to_owned()),
        _ => {}
    }
}

fn s(v: &Value, key: &str) -> Option<String> {
    v.get(key).and_then(Value::as_str).map(str::to_owned)
}

pub(crate) fn from_json(v: &Value) -> Result<RawDoc, String> {
    check_version(
        v.get("spdxVersion")
            .and_then(Value::as_str)
            .unwrap_or_default(),
    )?;
    let mut m = Model {
        doc_id: s(v, "SPDXID").unwrap_or_else(|| DOC_ID.to_owned()),
        ..Model::default()
    };
    m.described = v
        .get("documentDescribes")
        .and_then(Value::as_array)
        .into_iter()
        .flatten()
        .filter_map(|d| d.as_str().map(str::to_owned))
        .collect();
    for e in v
        .get("hasExtractedLicensingInfos")
        .and_then(Value::as_array)
        .into_iter()
        .flatten()
    {
        if let (Some(id), Some(name)) = (
            s(e, "licenseId"),
            s(e, "name").or_else(|| s(e, "extractedText")),
        ) {
            m.extracted.insert(id, name);
        }
    }
    match v.get("packages") {
        None => {}
        Some(Value::Array(list)) => {
            if list.len() > MAX_COMPONENTS {
                return Err(format!("more than {MAX_COMPONENTS} packages"));
            }
            for p in list {
                if !p.is_object() {
                    m.warnings
                        .push("a package entry is not an object; skipped".to_owned());
                    continue;
                }
                let mut c = RawComp {
                    key: s(p, "SPDXID"),
                    name: s(p, "name"),
                    version: s(p, "versionInfo"),
                    licenses: pick_license(
                        p.get("licenseDeclared")
                            .and_then(Value::as_str)
                            .unwrap_or_default(),
                        p.get("licenseConcluded")
                            .and_then(Value::as_str)
                            .unwrap_or_default(),
                        &m.extracted,
                    ),
                    ..RawComp::default()
                };
                for r in p
                    .get("externalRefs")
                    .and_then(Value::as_array)
                    .into_iter()
                    .flatten()
                {
                    if let (Some(t), Some(l)) = (s(r, "referenceType"), s(r, "referenceLocator")) {
                        external_ref(&mut c, &t, &l);
                    }
                }
                m.comps.push(c);
            }
        }
        Some(_) => return Err("invalid SPDX document: `packages` must be an array".to_owned()),
    }
    match v.get("relationships") {
        None => {}
        Some(Value::Array(list)) => {
            for r in list {
                if let (Some(a), Some(t), Some(b)) = (
                    s(r, "spdxElementId"),
                    s(r, "relationshipType"),
                    s(r, "relatedSpdxElement"),
                ) {
                    m.rels.push((a, t, b));
                }
            }
        }
        Some(_) => {
            return Err("invalid SPDX document: `relationships` must be an array".to_owned());
        }
    }
    Ok(finish(m))
}

/// Ends a package: its declared (else concluded) license becomes the
/// license of the last component. `LicenseRef-` ids resolve in `finish`.
fn flush(m: &mut Model, declared: &mut String, concluded: &mut String) {
    if let Some(c) = m.comps.last_mut()
        && c.licenses.is_empty()
    {
        c.licenses = pick_license(declared, concluded, &HashMap::new());
    }
    declared.clear();
    concluded.clear();
}

/// First meaningful line is `SPDXVersion:`.
pub(crate) fn looks_like_tag_value(text: &str) -> bool {
    text.lines()
        .map(str::trim)
        .find(|l| !l.is_empty() && !l.starts_with('#'))
        .is_some_and(|l| l.starts_with("SPDXVersion:"))
}

#[derive(Clone, Copy, PartialEq, Eq)]
enum Section {
    Document,
    Package,
    Extracted,
    Other,
}

pub(crate) fn from_tag_value(text: &str) -> Result<RawDoc, String> {
    let mut m = Model {
        doc_id: DOC_ID.to_owned(),
        ..Model::default()
    };
    let mut section = Section::Document;
    let mut version_seen = false;
    let mut license_id: Option<String> = None;
    let mut texts: HashMap<String, String> = HashMap::new();
    let mut declared = String::new();
    let mut concluded = String::new();
    let mut lines = text.lines().enumerate();
    while let Some((n, raw)) = lines.next() {
        let line = raw.trim();
        if line.is_empty() || line.starts_with('#') {
            continue;
        }
        let Some((tag, rest)) = line.split_once(':') else {
            return Err(format!("line {}: expected `Tag: value`", n + 1));
        };
        let tag = tag.trim();
        let mut value = rest.trim().to_owned();
        if value.starts_with("<text>") && !value.contains("</text>") {
            for (_, more) in lines.by_ref() {
                value.push('\n');
                value.push_str(more);
                if more.contains("</text>") {
                    break;
                }
            }
        }
        let value = value
            .strip_prefix("<text>")
            .and_then(|v| v.strip_suffix("</text>"))
            .map_or(value.as_str(), str::trim)
            .to_owned();
        match tag {
            "SPDXVersion" => {
                check_version(&value)?;
                version_seen = true;
            }
            _ if !version_seen => {
                return Err("invalid SPDX document: SPDXVersion must come first".to_owned());
            }
            "PackageName" => {
                if section == Section::Package {
                    flush(&mut m, &mut declared, &mut concluded);
                }
                if m.comps.len() >= MAX_COMPONENTS {
                    return Err(format!("more than {MAX_COMPONENTS} packages"));
                }
                m.comps.push(RawComp {
                    name: Some(value),
                    ..RawComp::default()
                });
                section = Section::Package;
            }
            "FileName" | "SnippetSPDXID" => {
                if section == Section::Package {
                    flush(&mut m, &mut declared, &mut concluded);
                }
                section = Section::Other;
            }
            "LicenseID" => {
                if section == Section::Package {
                    flush(&mut m, &mut declared, &mut concluded);
                }
                section = Section::Extracted;
                license_id = Some(value);
            }
            "LicenseName" if section == Section::Extracted => {
                if let Some(id) = &license_id {
                    m.extracted.insert(id.clone(), value);
                }
            }
            "ExtractedText" if section == Section::Extracted => {
                if let Some(id) = &license_id {
                    texts.insert(id.clone(), value);
                }
            }
            "DocumentName" | "DocumentNamespace" => {}
            "SPDXID" => match (section, m.comps.last_mut()) {
                (Section::Package, Some(c)) => c.key = Some(value),
                (Section::Document, _) => m.doc_id = value,
                _ => {}
            },
            "PackageVersion" if section == Section::Package => {
                if let Some(c) = m.comps.last_mut() {
                    c.version = Some(value);
                }
            }
            "ExternalRef" if section == Section::Package => {
                let mut parts = value.split_whitespace();
                if let (Some(_cat), Some(kind), Some(loc)) =
                    (parts.next(), parts.next(), parts.next())
                    && let Some(c) = m.comps.last_mut()
                {
                    external_ref(c, kind, loc);
                }
            }
            "PackageLicenseDeclared" if section == Section::Package => declared = value,
            "PackageLicenseConcluded" if section == Section::Package => concluded = value,
            "Relationship" => {
                let parts: Vec<&str> = value.split_whitespace().collect();
                match parts.as_slice() {
                    [a, t, b] => m
                        .rels
                        .push(((*a).to_owned(), (*t).to_owned(), (*b).to_owned())),
                    _ => m
                        .warnings
                        .push(format!("line {}: malformed Relationship; skipped", n + 1)),
                }
            }
            _ => {}
        }
    }
    if section == Section::Package {
        flush(&mut m, &mut declared, &mut concluded);
    }
    if !version_seen {
        return Err("invalid SPDX document: missing SPDXVersion".to_owned());
    }
    for (id, t) in texts {
        m.extracted.entry(id).or_insert(t);
    }
    Ok(finish(m))
}
