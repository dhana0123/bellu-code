//! SPDX 2.3 writers: JSON and tag-value (Requirement 4.6, 4.7).
//!
//! Both writers render one [`Doc`] built from the same package graph as the
//! CycloneDX writers. Rules:
//!
//! * The scanned Target is a root package that the document `DESCRIBES`; it
//!   `DEPENDS_ON` the direct packages, and every edge is a `DEPENDS_ON`.
//! * A missing value is `NOASSERTION`: download location, concluded license,
//!   copyright, and the declared license of a package with none.
//! * `created` is fixed at the Unix epoch and the namespace is derived from
//!   the content, so the output is byte-stable.
//! * A license value that is not an SPDX id or expression becomes a
//!   `LicenseRef-` entry in `hasExtractedLicensingInfos`.
use std::collections::BTreeMap;

use bellu_scan_finding::Report;
use serde_json::{Map, Value, json};

use crate::OutputError;
use crate::cyclonedx::{
    COMMON_SPDX_IDS, Graph, graph, is_compound_expression, is_id_token, serial_number,
};

pub const VERSION: &str = "SPDX-2.3";
pub const NOASSERTION: &str = "NOASSERTION";
const CREATED: &str = "1970-01-01T00:00:00Z";
const ROOT_ID: &str = "SPDXRef-Package-root";

struct Pkg {
    id: String,
    name: String,
    version: String,
    purl: Option<String>,
    cpe: Option<String>,
    declared: String,
}

struct Extracted {
    id: String,
    name: String,
}

struct Doc {
    name: String,
    namespace: String,
    creator: String,
    packages: Vec<Pkg>,
    extracted: Vec<Extracted>,
    /// `(from, to)` pairs, written as `from DEPENDS_ON to`.
    depends: Vec<(String, String)>,
}

/// `LicenseRef-` id for a value: letters, digits, `.` and `-` kept, the rest
/// replaced, plus a short content hash so two values never share an id.
fn license_ref(value: &str) -> String {
    let clean: String = value
        .chars()
        .map(|c| {
            if c.is_ascii_alphanumeric() || c == '.' || c == '-' {
                c
            } else {
                '-'
            }
        })
        .take(40)
        .collect();
    let h = bellu_scan_finding::sha256_hex(value.as_bytes());
    format!("LicenseRef-{clean}-{}", &h[..8])
}

/// The declared-license expression for a package and the extracted entries
/// it needs.
fn declared(
    values: &std::collections::BTreeSet<String>,
    extracted: &mut BTreeMap<String, String>,
) -> String {
    if values.is_empty() {
        return NOASSERTION.into();
    }
    let parts: Vec<String> = values
        .iter()
        .map(|v| {
            if is_compound_expression(v) {
                if values.len() == 1 {
                    v.clone()
                } else {
                    format!("({v})")
                }
            } else if COMMON_SPDX_IDS.contains(&v.as_str()) && is_id_token(v) {
                v.clone()
            } else {
                let id = license_ref(v);
                extracted.insert(id.clone(), v.clone());
                id
            }
        })
        .collect();
    parts.join(" AND ")
}

fn doc(report: &Report) -> Doc {
    let Graph {
        merged,
        edges,
        roots,
    } = graph(report);
    let mut extracted_map = BTreeMap::new();
    let mut ids: BTreeMap<&str, String> = BTreeMap::new();
    let mut packages = vec![Pkg {
        id: ROOT_ID.into(),
        name: report.target.clone(),
        version: String::new(),
        purl: None,
        cpe: None,
        declared: NOASSERTION.into(),
    }];
    for (i, (purl, m)) in merged.iter().enumerate() {
        let id = format!("SPDXRef-Package-{}", i + 1);
        ids.insert(purl, id.clone());
        packages.push(Pkg {
            id,
            name: m.first.name.clone(),
            version: m.first.version.clone(),
            purl: Some((*purl).to_owned()),
            cpe: m.first.cpe.clone().filter(|c| !c.is_empty()),
            declared: declared(&m.licenses, &mut extracted_map),
        });
    }
    let mut depends: Vec<(String, String)> = roots
        .iter()
        .map(|r| (ROOT_ID.to_owned(), ids[r].clone()))
        .collect();
    for (from, to) in &edges {
        depends.extend(to.iter().map(|t| (ids[from].clone(), ids[t].clone())));
    }
    let seed = format!(
        "{}\0{}",
        report.target,
        packages
            .iter()
            .map(|p| format!("{}\0{}\0{}\0{}", p.name, p.version, p.declared, p.id))
            .collect::<Vec<_>>()
            .join("\0")
            + &depends
                .iter()
                .map(|(a, b)| format!("{a}>{b}"))
                .collect::<Vec<_>>()
                .join("\0")
    );
    // Reuse the UUID layout of the CycloneDX serial; only the hex part is used.
    let uuid = serial_number(&seed)
        .trim_start_matches("urn:uuid:")
        .to_owned();
    Doc {
        name: report.target.clone(),
        namespace: format!("https://spdx.org/spdxdocs/bellu-scan-{uuid}"),
        creator: format!("Tool: {}-{}", report.tool.name, report.tool.version),
        packages,
        extracted: extracted_map
            .into_iter()
            .map(|(id, name)| Extracted { id, name })
            .collect(),
        depends,
    }
}

fn package_json(p: &Pkg) -> Value {
    let mut o = Map::new();
    o.insert("SPDXID".into(), json!(p.id));
    o.insert("name".into(), json!(p.name));
    if !p.version.is_empty() {
        o.insert("versionInfo".into(), json!(p.version));
    }
    o.insert("downloadLocation".into(), json!(NOASSERTION));
    o.insert("filesAnalyzed".into(), json!(false));
    o.insert("licenseConcluded".into(), json!(NOASSERTION));
    o.insert("licenseDeclared".into(), json!(p.declared));
    o.insert("copyrightText".into(), json!(NOASSERTION));
    let mut refs = Vec::new();
    if let Some(purl) = &p.purl {
        refs.push(json!({
            "referenceCategory": "PACKAGE-MANAGER",
            "referenceType": "purl",
            "referenceLocator": purl,
        }));
    }
    if let Some(cpe) = &p.cpe {
        refs.push(json!({
            "referenceCategory": "SECURITY",
            "referenceType": "cpe23Type",
            "referenceLocator": cpe,
        }));
    }
    if !refs.is_empty() {
        o.insert("externalRefs".into(), Value::Array(refs));
    }
    Value::Object(o)
}

/// Builds the SPDX 2.3 JSON document.
pub fn document(report: &Report) -> Value {
    let d = doc(report);
    let mut relationships = vec![json!({
        "spdxElementId": "SPDXRef-DOCUMENT",
        "relationshipType": "DESCRIBES",
        "relatedSpdxElement": ROOT_ID,
    })];
    relationships.extend(d.depends.iter().map(|(a, b)| {
        json!({
            "spdxElementId": a,
            "relationshipType": "DEPENDS_ON",
            "relatedSpdxElement": b,
        })
    }));
    let mut o = Map::new();
    o.insert("spdxVersion".into(), json!(VERSION));
    o.insert("dataLicense".into(), json!("CC0-1.0"));
    o.insert("SPDXID".into(), json!("SPDXRef-DOCUMENT"));
    o.insert("name".into(), json!(d.name));
    o.insert("documentNamespace".into(), json!(d.namespace));
    o.insert(
        "creationInfo".into(),
        json!({ "created": CREATED, "creators": [d.creator] }),
    );
    o.insert(
        "packages".into(),
        Value::Array(d.packages.iter().map(package_json).collect()),
    );
    if !d.extracted.is_empty() {
        o.insert(
            "hasExtractedLicensingInfos".into(),
            Value::Array(
                d.extracted
                    .iter()
                    .map(|e| {
                        json!({
                            "licenseId": e.id,
                            "extractedText": e.name,
                            "name": e.name,
                        })
                    })
                    .collect(),
            ),
        );
    }
    o.insert("relationships".into(), Value::Array(relationships));
    Value::Object(o)
}

pub fn render_json(report: &Report) -> Result<String, OutputError> {
    let mut s = serde_json::to_string_pretty(&document(report))?;
    s.push('\n');
    Ok(s)
}

/// One line of a tag-value file: control characters (line breaks included)
/// become spaces so a value cannot start a new tag.
fn line(s: &str) -> String {
    s.chars()
        .map(|c| if c.is_control() { ' ' } else { c })
        .collect()
}

/// Renders the SPDX 2.3 tag-value document.
pub fn render_tag_value(report: &Report) -> String {
    let d = doc(report);
    let mut out = String::new();
    let mut tag = |k: &str, v: &str| {
        out.push_str(k);
        out.push_str(": ");
        out.push_str(&line(v));
        out.push('\n');
    };
    tag("SPDXVersion", VERSION);
    tag("DataLicense", "CC0-1.0");
    tag("SPDXID", "SPDXRef-DOCUMENT");
    tag("DocumentName", &d.name);
    tag("DocumentNamespace", &d.namespace);
    tag("Creator", &d.creator);
    tag("Created", CREATED);
    for p in &d.packages {
        out.push('\n');
        out.push_str(&format!("##### Package: {}\n\n", line(&p.name)));
        let mut tag = |k: &str, v: &str| {
            out.push_str(k);
            out.push_str(": ");
            out.push_str(&line(v));
            out.push('\n');
        };
        tag("PackageName", &p.name);
        tag("SPDXID", &p.id);
        if !p.version.is_empty() {
            tag("PackageVersion", &p.version);
        }
        tag("PackageDownloadLocation", NOASSERTION);
        tag("FilesAnalyzed", "false");
        tag("PackageLicenseConcluded", NOASSERTION);
        tag("PackageLicenseDeclared", &p.declared);
        tag("PackageCopyrightText", NOASSERTION);
        if let Some(purl) = &p.purl {
            tag("ExternalRef", &format!("PACKAGE-MANAGER purl {purl}"));
        }
        if let Some(cpe) = &p.cpe {
            tag("ExternalRef", &format!("SECURITY cpe23Type {cpe}"));
        }
    }
    for e in &d.extracted {
        out.push('\n');
        out.push_str(&format!(
            "LicenseID: {}\nExtractedText: <text>{}</text>\nLicenseName: {}\n",
            e.id,
            line(&e.name).replace("</text>", "< /text>"),
            line(&e.name)
        ));
    }
    out.push('\n');
    out.push_str(&format!(
        "Relationship: SPDXRef-DOCUMENT DESCRIBES {ROOT_ID}\n"
    ));
    for (a, b) in &d.depends {
        out.push_str(&format!("Relationship: {a} DEPENDS_ON {b}\n"));
    }
    out
}
