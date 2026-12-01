//! SBOM import: `--sbom <file>` reads a CycloneDX (JSON, XML) or SPDX 2.x
//! (JSON, tag-value) document as the package inventory (Req 12.10, 12.11).
//!
//! The readers are hand-written and bounded: a size limit on the file, a
//! depth limit on nested components, a cap on the number of components, and
//! no external entity or reference is ever resolved. Rules, shared by all
//! four formats:
//!
//! * nested components are visited recursively;
//! * a component needs a purl or a CPE, otherwise it is skipped with a
//!   warning;
//! * a purl that does not parse keeps the component by name and version with
//!   a warning;
//! * a missing name or version is filled from the purl (or the CPE).
use std::collections::{HashMap, HashSet, VecDeque};
use std::fmt;
use std::path::Path;

use bellu_scan_finding::{Dependency, Package, RelPath, Relationship};

use crate::purl::Purl;
use crate::{cpe, import_cdx, import_spdx, xml};

/// Largest SBOM file read.
pub const MAX_SBOM_BYTES: u64 = 256 * 1024 * 1024;
/// Deepest nesting of `components` followed.
pub const MAX_DEPTH: usize = 32;
/// Most components read from one document.
pub const MAX_COMPONENTS: usize = 500_000;
/// Warning code of every import warning.
pub const WARN_IMPORT: &str = "sbom_import";
/// Tag of every imported package.
pub const TAG_IMPORTED: &str = "imported";

/// Why a document cannot be imported. The text is meant for standard error
/// and starts with the file path.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ImportError(String);

impl ImportError {
    fn new(msg: impl Into<String>) -> Self {
        ImportError(msg.into())
    }
}

impl fmt::Display for ImportError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(&self.0)
    }
}

impl std::error::Error for ImportError {}

/// The inventory of one imported document.
#[derive(Debug, Clone, Default, PartialEq)]
pub struct Imported {
    pub packages: Vec<Package>,
    pub dependencies: Vec<Dependency>,
    /// Non-fatal problems, each naming the component.
    pub warnings: Vec<String>,
}

/// A component as a reader sees it.
#[derive(Debug, Default, Clone)]
pub(crate) struct RawComp {
    /// `bom-ref` or `SPDXID`; the key edges use.
    pub key: Option<String>,
    pub name: Option<String>,
    pub version: Option<String>,
    pub purl: Option<String>,
    pub cpe: Option<String>,
    pub licenses: Vec<String>,
    /// Relationship written by a bellu-scan SBOM (`bellu-scan:relationship`).
    pub hint: Option<Relationship>,
    /// Describes the document itself (SPDX root package) or is a CycloneDX
    /// `file` entry; skipped silently when it has no purl and no CPE.
    pub is_root: bool,
}

/// What a reader returns before purls are resolved.
#[derive(Debug, Default)]
pub(crate) struct RawDoc {
    pub comps: Vec<RawComp>,
    /// `(from key, to key)`.
    pub edges: Vec<(String, String)>,
    /// Keys the document root depends on; `None` when the document does not
    /// say, which makes every relationship `unknown`.
    pub root_children: Option<Vec<String>>,
    pub warnings: Vec<String>,
}

/// Reads and imports the file at `path`. Every error text starts with the
/// path (Req 12.11, 12.12). `source` is the `source_file` of the packages.
pub fn import_file(path: &Path, source: &RelPath) -> Result<Imported, ImportError> {
    let shown = path.display();
    let meta = std::fs::metadata(path)
        .map_err(|e| ImportError::new(format!("cannot read SBOM file {shown}: {e}")))?;
    if !meta.is_file() {
        return Err(ImportError::new(format!(
            "cannot read SBOM file {shown}: not a regular file"
        )));
    }
    if meta.len() > MAX_SBOM_BYTES {
        return Err(ImportError::new(format!(
            "{shown}: SBOM file is larger than {MAX_SBOM_BYTES} bytes"
        )));
    }
    let bytes = std::fs::read(path)
        .map_err(|e| ImportError::new(format!("cannot read SBOM file {shown}: {e}")))?;
    import_bytes(&bytes, source).map_err(|e| ImportError::new(format!("{shown}: {e}")))
}

/// Imports a document held in memory. The error text has no path.
pub fn import_bytes(content: &[u8], source: &RelPath) -> Result<Imported, ImportError> {
    let text = std::str::from_utf8(content)
        .map_err(|_| ImportError::new("SBOM document is not valid UTF-8"))?;
    let text = text.strip_prefix('\u{feff}').unwrap_or(text);
    let trimmed = text.trim_start();
    if trimmed.is_empty() {
        return Err(ImportError::new("SBOM document is empty"));
    }
    let raw = if trimmed.starts_with('{') {
        let v: serde_json::Value = serde_json::from_str(trimmed)
            .map_err(|e| ImportError::new(format!("invalid JSON: {e}")))?;
        if v.get("bomFormat").is_some() {
            import_cdx::from_json(&v)
        } else if v.get("spdxVersion").is_some() {
            import_spdx::from_json(&v)
        } else if v.get("@context").is_some() || v.get("@graph").is_some() {
            Err("unsupported SBOM format: SPDX 3 (JSON-LD); use SPDX 2.2 or 2.3".to_owned())
        } else {
            Err(unrecognized())
        }
    } else if trimmed.starts_with('<') {
        let (root, err) = xml::parse(trimmed);
        if let Some(e) = err {
            return Err(ImportError::new(format!("invalid XML: {e}")));
        }
        match root.child("bom") {
            Some(bom) if bom.closed => import_cdx::from_xml(bom),
            _ => Err(unrecognized()),
        }
    } else if import_spdx::looks_like_tag_value(trimmed) {
        import_spdx::from_tag_value(trimmed)
    } else {
        Err(unrecognized())
    };
    raw.map(|doc| resolve(doc, source))
        .map_err(ImportError::new)
}

fn unrecognized() -> String {
    "format not recognized: expected a CycloneDX (JSON or XML) or SPDX (JSON or tag-value) document"
        .to_owned()
}

/// Unescapes a CPE field: a backslash makes the next character literal.
fn cpe_split(s: &str) -> Vec<String> {
    let mut fields = vec![String::new()];
    let mut esc = false;
    for c in s.chars() {
        if esc {
            if let Some(f) = fields.last_mut() {
                f.push(c);
            }
            esc = false;
        } else if c == '\\' {
            esc = true;
        } else if c == ':' {
            fields.push(String::new());
        } else if let Some(f) = fields.last_mut() {
            f.push(c);
        }
    }
    fields
}

/// `(product, version)` of a CPE 2.3 string or 2.2 URI; `None` when `s` is
/// neither or has no product. `*` and `-` mean "no value".
fn parse_cpe(s: &str) -> Option<(String, String)> {
    let s = s.trim();
    let fields = if let Some(r) = s.strip_prefix("cpe:2.3:") {
        cpe_split(r)
    } else if let Some(r) = s.strip_prefix("cpe:/") {
        r.split(':').map(str::to_owned).collect()
    } else {
        return None;
    };
    let part = fields.first()?;
    if !matches!(part.as_str(), "a" | "o" | "h") {
        return None;
    }
    let value = |i: usize| {
        fields
            .get(i)
            .filter(|v| !v.is_empty() && !matches!(v.as_str(), "*" | "-"))
            .cloned()
    };
    Some((value(2)?, value(3).unwrap_or_default()))
}

fn clean(s: Option<&String>) -> Option<&str> {
    s.map(|s| s.trim()).filter(|s| !s.is_empty())
}

/// What one component becomes.
struct Resolved {
    ecosystem: String,
    name: String,
    version: String,
    purl: String,
    cpe: Option<String>,
}

fn label(c: &RawComp) -> String {
    if let Some(p) = clean(c.purl.as_ref()) {
        return p.to_owned();
    }
    match (clean(c.name.as_ref()), clean(c.version.as_ref())) {
        (Some(n), Some(v)) => format!("{n}@{v}"),
        (Some(n), None) => n.to_owned(),
        _ => clean(c.key.as_ref()).unwrap_or("(unnamed)").to_owned(),
    }
}

fn resolve_comp(c: &RawComp, warnings: &mut Vec<String>) -> Option<Resolved> {
    let lbl = label(c);
    let cpe_in = clean(c.cpe.as_ref()).and_then(|s| parse_cpe(s).map(|p| (s.to_owned(), p)));
    let comp_name = clean(c.name.as_ref());
    let comp_version = clean(c.version.as_ref());
    let mut purl_ok: Option<Purl> = None;
    if let Some(p) = clean(c.purl.as_ref()) {
        match Purl::parse(p) {
            Ok(pp) => purl_ok = Some(pp),
            Err(e) => warnings.push(format!(
                "component {lbl}: unparsable purl ({e}); kept by name and version"
            )),
        }
    } else if cpe_in.is_none() {
        warnings.push(format!(
            "component {lbl}: has neither a purl nor a CPE; skipped"
        ));
        return None;
    }
    if let Some(mut pp) = purl_ok {
        if pp.version().is_none()
            && let Some(v) = comp_version
        {
            pp = pp.with_version(v);
        }
        let version = pp.version().unwrap_or_default().to_owned();
        if version.is_empty() {
            warnings.push(format!("component {lbl}: no version"));
        }
        let name = pp.full_name();
        let cpe = cpe_in
            .map(|(raw, _)| raw)
            .or_else(|| cpe::cpe_for(pp.ty(), &name, &version));
        return Some(Resolved {
            ecosystem: pp.ty().to_owned(),
            name,
            version,
            purl: pp.to_string(),
            cpe,
        });
    }
    // No usable purl: name and version from the component, else the CPE.
    let (cpe_raw, cpe_name, cpe_version) = match &cpe_in {
        Some((raw, (n, v))) => (Some(raw.clone()), Some(n.as_str()), Some(v.as_str())),
        None => (None, None, None),
    };
    let name = comp_name.or(cpe_name);
    let Some(name) = name else {
        warnings.push(format!("component {lbl}: has no name; skipped"));
        return None;
    };
    let version = comp_version
        .or(cpe_version.filter(|v| !v.is_empty()))
        .unwrap_or_default();
    if version.is_empty() {
        warnings.push(format!("component {lbl}: no version"));
    }
    let pp = Purl::new("generic", name, Some(version))?;
    Some(Resolved {
        ecosystem: "generic".to_owned(),
        name: pp.full_name(),
        version: version.to_owned(),
        purl: pp.to_string(),
        cpe: cpe_raw,
    })
}

struct Entry {
    pkg: Package,
    hint: Option<Relationship>,
}

const NO_LICENSE: [&str; 2] = ["NOASSERTION", "NONE"];

fn resolve(doc: RawDoc, source: &RelPath) -> Imported {
    let RawDoc {
        comps,
        edges,
        root_children,
        mut warnings,
    } = doc;
    let mut entries: Vec<Entry> = Vec::new();
    let mut by_purl: HashMap<String, usize> = HashMap::new();
    let mut key_purl: HashMap<String, String> = HashMap::new();
    for c in &comps {
        let has_id = clean(c.purl.as_ref()).is_some() || clean(c.cpe.as_ref()).is_some();
        if c.is_root && !has_id {
            continue;
        }
        let Some(r) = resolve_comp(c, &mut warnings) else {
            continue;
        };
        if let Some(k) = clean(c.key.as_ref()) {
            key_purl.insert(k.to_owned(), r.purl.clone());
        }
        let licenses: Vec<String> = c
            .licenses
            .iter()
            .map(|l| l.trim())
            .filter(|l| !l.is_empty() && !NO_LICENSE.contains(l))
            .map(str::to_owned)
            .collect();
        match by_purl.get(&r.purl) {
            Some(&i) => {
                for l in licenses {
                    if !entries[i].pkg.licenses.contains(&l) {
                        entries[i].pkg.licenses.push(l);
                    }
                }
                entries[i].hint = entries[i].hint.or(c.hint);
            }
            None => {
                by_purl.insert(r.purl.clone(), entries.len());
                entries.push(Entry {
                    pkg: Package {
                        name: r.name,
                        version: r.version,
                        ecosystem: r.ecosystem,
                        purl: r.purl,
                        cpe: r.cpe,
                        relationship: Relationship::Unknown,
                        source_file: source.clone(),
                        licenses,
                        tags: vec![TAG_IMPORTED.to_owned()],
                    },
                    hint: c.hint,
                });
            }
        }
    }
    // Edges between kept components.
    let mut deps: Vec<Dependency> = Vec::new();
    let mut seen: HashSet<(String, String)> = HashSet::new();
    let mut adj: HashMap<&str, Vec<&str>> = HashMap::new();
    for (a, b) in &edges {
        if let (Some(pa), Some(pb)) = (key_purl.get(a), key_purl.get(b))
            && pa != pb
            && seen.insert((pa.clone(), pb.clone()))
        {
            deps.push(Dependency {
                from: pa.clone(),
                to: pb.clone(),
            });
        }
    }
    for d in &deps {
        adj.entry(d.from.as_str()).or_default().push(d.to.as_str());
    }
    if let Some(children) = &root_children {
        let direct: HashSet<&str> = children
            .iter()
            .filter_map(|k| key_purl.get(k).map(String::as_str))
            .collect();
        let mut reached: HashSet<&str> = HashSet::new();
        let mut queue: VecDeque<&str> = direct.iter().copied().collect();
        while let Some(n) = queue.pop_front() {
            for &next in adj.get(n).into_iter().flatten() {
                if !direct.contains(next) && reached.insert(next) {
                    queue.push_back(next);
                }
            }
        }
        for e in &mut entries {
            e.pkg.relationship = if direct.contains(e.pkg.purl.as_str()) {
                Relationship::Direct
            } else if reached.contains(e.pkg.purl.as_str()) {
                Relationship::Transitive
            } else {
                Relationship::Unknown
            };
        }
    }
    for e in &mut entries {
        if let Some(h) = e.hint {
            e.pkg.relationship = h;
        }
    }
    Imported {
        packages: entries.into_iter().map(|e| e.pkg).collect(),
        dependencies: deps,
        warnings,
    }
}

/// `source_file` for packages imported from `path`: the path itself when it
/// is relative and stays below the current directory, else the file name.
pub fn source_label(path: &Path) -> Result<RelPath, ImportError> {
    RelPath::from_path(path)
        .ok()
        .or_else(|| {
            path.file_name()
                .and_then(|n| n.to_str())
                .and_then(|n| RelPath::parse(n).ok())
        })
        .ok_or_else(|| {
            ImportError::new(format!(
                "cannot derive a source name from {}",
                path.display()
            ))
        })
}

#[cfg(test)]
mod tests {
    use super::*;

    fn src() -> RelPath {
        RelPath::parse("bom.json").unwrap()
    }

    #[test]
    fn cpe_forms_are_read() {
        assert_eq!(
            parse_cpe("cpe:2.3:a:apache:log4j:2.14.1:*:*:*:*:*:*:*"),
            Some(("log4j".into(), "2.14.1".into()))
        );
        assert_eq!(
            parse_cpe("cpe:/a:vendor:prod:1.0"),
            Some(("prod".into(), "1.0".into()))
        );
        assert_eq!(
            parse_cpe(r"cpe:2.3:a:v:a\:b:*:*:*:*:*:*:*:*"),
            Some(("a:b".into(), String::new()))
        );
        assert_eq!(parse_cpe("not-a-cpe"), None);
        assert_eq!(parse_cpe("cpe:2.3:x:v:p:1"), None);
    }

    #[test]
    fn unreadable_and_unrecognized_documents_are_errors() {
        for (doc, want) in [
            ("", "empty"),
            ("hello", "not recognized"),
            ("{}", "not recognized"),
            ("{not json", "invalid JSON"),
            ("<html></html>", "not recognized"),
            ("<bom>", "invalid XML"),
            (r#"{"@context": "x", "@graph": []}"#, "SPDX 3"),
        ] {
            let e = import_bytes(doc.as_bytes(), &src())
                .unwrap_err()
                .to_string();
            assert!(e.contains(want), "{doc:?}: {e}");
        }
        assert!(import_bytes(&[0xff, 0xfe], &src()).is_err());
    }

    #[test]
    fn missing_file_error_names_the_path() {
        let p = Path::new("/nonexistent/dir/bom.json");
        let e = import_file(p, &src()).unwrap_err().to_string();
        assert!(e.contains("/nonexistent/dir/bom.json"), "{e}");
    }

    #[test]
    fn source_label_keeps_relative_paths_and_falls_back_to_file_name() {
        assert_eq!(
            source_label(Path::new("out/bom.json")).unwrap().as_str(),
            "out/bom.json"
        );
        assert_eq!(
            source_label(Path::new("/tmp/x/bom.json")).unwrap().as_str(),
            "bom.json"
        );
        assert_eq!(
            source_label(Path::new("../bom.json")).unwrap().as_str(),
            "bom.json"
        );
    }
}
