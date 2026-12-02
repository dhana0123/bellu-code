//! `--vex <file>`: OpenVEX and CycloneDX VEX documents (Req 16.2 to 16.4).
//!
//! A document is a list of statements. A statement names a vulnerability
//! (id and aliases), the products it covers (purls) and a status. For one
//! package and Finding the statements that name the product (see
//! [`Product::matches`]) and any id of the Finding decide:
//!
//! - `not_affected` or `fixed` anywhere: the Finding is suppressed, with the
//!   justification of the first such statement in document order as reason;
//! - else `under_investigation`: the Finding is kept and tagged;
//! - `affected` changes nothing.
//!
//! CycloneDX states map as `not_affected` and `false_positive` to
//! not affected, `resolved` and `resolved_with_pedigree` to fixed,
//! `in_triage` to under investigation, `exploitable` to affected.
//! The document is a local file and nothing here touches the network.
use std::collections::BTreeMap;
use std::path::Path;

use bellu_scan_core::{VexSource, VexVerdict};
use serde_json::Value;

/// Largest VEX document read.
pub const MAX_VEX_BYTES: u64 = 32 * 1024 * 1024;
const MAX_REASON: usize = 1024;

/// What a statement says about its product.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Status {
    NotAffected,
    Affected,
    Fixed,
    UnderInvestigation,
}

/// A product named by a statement: a purl with qualifiers and subpath
/// removed. A purl without a version covers every version.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct Product {
    name_path: String,
    version: Option<String>,
}

impl Product {
    /// `None` when `purl` is not a purl.
    pub fn parse(purl: &str) -> Option<Product> {
        let rest = purl.trim().strip_prefix("pkg:")?;
        let rest = rest.split('#').next().unwrap_or(rest);
        let rest = rest.split('?').next().unwrap_or(rest);
        let decoded = percent_decode(rest.trim_start_matches('/'));
        let slash = decoded.rfind('/')?;
        let (name_path, version) = match decoded[slash..].rfind('@') {
            Some(at) => {
                let at = slash + at;
                (&decoded[..at], Some(decoded[at + 1..].to_owned()))
            }
            None => (decoded.as_str(), None),
        };
        let (ty, path) = name_path.split_once('/')?;
        if ty.is_empty() || path.is_empty() {
            return None;
        }
        Some(Product {
            name_path: format!("{}/{path}", ty.to_ascii_lowercase()),
            version: version.filter(|v| !v.is_empty()),
        })
    }

    /// The statement's product `self` covers the package purl `package`.
    pub fn matches(&self, package: &Product) -> bool {
        self.name_path == package.name_path
            && self
                .version
                .as_ref()
                .is_none_or(|v| package.version.as_ref() == Some(v))
    }
}

fn percent_decode(s: &str) -> String {
    let b = s.as_bytes();
    let mut out = Vec::with_capacity(b.len());
    let mut i = 0;
    while i < b.len() {
        if b[i] == b'%'
            && i + 2 < b.len()
            && let Some(v) = std::str::from_utf8(&b[i + 1..i + 3])
                .ok()
                .and_then(|h| u8::from_str_radix(h, 16).ok())
        {
            out.push(v);
            i += 3;
            continue;
        }
        out.push(b[i]);
        i += 1;
    }
    String::from_utf8_lossy(&out).into_owned()
}

/// One statement of a document.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct Statement {
    /// Vulnerability id and aliases, lowercase.
    pub ids: Vec<String>,
    pub products: Vec<Product>,
    pub status: Status,
    /// The justification (and impact or detail text) of the statement.
    pub reason: String,
}

/// A validated VEX document.
#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct VexDocument {
    pub statements: Vec<Statement>,
}

impl VexDocument {
    /// Reads and validates the document at `path`. The error text is the
    /// first problem, without the path.
    pub fn load(path: &Path) -> Result<VexDocument, String> {
        let meta = std::fs::metadata(path).map_err(|e| e.to_string())?;
        if !meta.is_file() {
            return Err("not a file".to_owned());
        }
        if meta.len() > MAX_VEX_BYTES {
            return Err(format!("larger than {MAX_VEX_BYTES} bytes"));
        }
        let text = std::fs::read_to_string(path).map_err(|e| e.to_string())?;
        VexDocument::parse(&text)
    }

    /// Validates `text` as OpenVEX or CycloneDX VEX JSON.
    pub fn parse(text: &str) -> Result<VexDocument, String> {
        let v: Value = serde_json::from_str(text).map_err(|e| format!("invalid JSON: {e}"))?;
        let obj = v.as_object().ok_or("top level is not a JSON object")?;
        if obj.get("bomFormat").and_then(Value::as_str) == Some("CycloneDX") {
            parse_cyclonedx(&v)
        } else if obj.contains_key("@context") {
            parse_openvex(&v)
        } else {
            Err("not an OpenVEX or CycloneDX VEX document".to_owned())
        }
    }
}

impl VexSource for VexDocument {
    fn verdict(&self, purl: &str, ids: &[&str]) -> Option<VexVerdict> {
        let package = Product::parse(purl)?;
        let ids: Vec<String> = ids.iter().map(|i| i.to_ascii_lowercase()).collect();
        let mut investigating = false;
        for s in &self.statements {
            if !s.ids.iter().any(|i| ids.contains(i))
                || !s.products.iter().any(|p| p.matches(&package))
            {
                continue;
            }
            match s.status {
                Status::NotAffected | Status::Fixed => {
                    return Some(VexVerdict::Suppress {
                        reason: s.reason.clone(),
                    });
                }
                Status::UnderInvestigation => investigating = true,
                Status::Affected => {}
            }
        }
        investigating.then_some(VexVerdict::Investigating)
    }
}

fn text(v: &Value, key: &str) -> Option<String> {
    v.get(key)
        .and_then(Value::as_str)
        .map(clean)
        .filter(|s| !s.is_empty())
}

fn clean(s: &str) -> String {
    let mut out: String = s
        .chars()
        .filter(|c| !c.is_control())
        .collect::<String>()
        .trim()
        .to_owned();
    cap(&mut out);
    out
}

/// Cuts `s` to at most [`MAX_REASON`] bytes on a character boundary.
fn cap(s: &mut String) {
    if s.len() > MAX_REASON {
        let mut end = MAX_REASON;
        while !s.is_char_boundary(end) {
            end -= 1;
        }
        s.truncate(end);
    }
}

fn reason(status: &str, justification: Option<String>, detail: Option<String>) -> String {
    let parts: Vec<String> = justification.into_iter().chain(detail).collect();
    let mut out = if parts.is_empty() {
        status.to_owned()
    } else {
        parts.join(": ")
    };
    cap(&mut out);
    out
}

fn parse_openvex(v: &Value) -> Result<VexDocument, String> {
    let ctx = v.get("@context").and_then(Value::as_str).unwrap_or("");
    if !ctx.starts_with("https://openvex.dev/ns") {
        return Err(format!("`@context` `{ctx}` is not an OpenVEX context"));
    }
    let list = v
        .get("statements")
        .and_then(Value::as_array)
        .ok_or("missing `statements` array")?;
    let mut statements = Vec::with_capacity(list.len());
    for (i, s) in list.iter().enumerate() {
        let at = |m: &str| format!("statements[{i}]: {m}");
        let status_text = s
            .get("status")
            .and_then(Value::as_str)
            .ok_or_else(|| at("missing `status`"))?;
        let status = match status_text {
            "not_affected" => Status::NotAffected,
            "affected" => Status::Affected,
            "fixed" => Status::Fixed,
            "under_investigation" => Status::UnderInvestigation,
            other => return Err(at(&format!("unknown status `{}`", clean(other)))),
        };
        let mut ids = Vec::new();
        match s.get("vulnerability") {
            Some(Value::String(n)) => ids.push(n.to_ascii_lowercase()),
            Some(o @ Value::Object(_)) => {
                let name = o.get("name").and_then(Value::as_str);
                let id = o.get("@id").and_then(Value::as_str);
                if name.is_none() && id.is_none() {
                    return Err(at("`vulnerability` has no `name`"));
                }
                ids.extend(name.into_iter().chain(id).map(str::to_ascii_lowercase));
                if let Some(a) = o.get("aliases").and_then(Value::as_array) {
                    ids.extend(
                        a.iter()
                            .filter_map(Value::as_str)
                            .map(str::to_ascii_lowercase),
                    );
                }
            }
            _ => return Err(at("missing `vulnerability`")),
        }
        let products = s
            .get("products")
            .and_then(Value::as_array)
            .ok_or_else(|| at("missing `products` array"))?;
        let mut parsed = Vec::new();
        for p in products {
            collect_openvex_products(p, &mut parsed);
        }
        statements.push(Statement {
            ids,
            products: parsed,
            status,
            reason: reason(
                status_text,
                text(s, "justification"),
                text(s, "impact_statement").or_else(|| text(s, "action_statement")),
            ),
        });
    }
    Ok(VexDocument { statements })
}

/// A product and its subcomponents; each can be named by `@id` or
/// `identifiers.purl`.
fn collect_openvex_products(p: &Value, out: &mut Vec<Product>) {
    let purls = [
        p.get("@id").and_then(Value::as_str),
        p.get("identifiers")
            .and_then(|i| i.get("purl"))
            .and_then(Value::as_str),
    ];
    out.extend(purls.into_iter().flatten().filter_map(Product::parse));
    if let Some(subs) = p.get("subcomponents").and_then(Value::as_array) {
        for s in subs {
            collect_openvex_products(s, out);
        }
    }
}

fn collect_components(v: &Value, refs: &mut BTreeMap<String, String>) {
    if let (Some(r), Some(p)) = (
        v.get("bom-ref").and_then(Value::as_str),
        v.get("purl").and_then(Value::as_str),
    ) {
        refs.insert(r.to_owned(), p.to_owned());
    }
    if let Some(list) = v.get("components").and_then(Value::as_array) {
        for c in list {
            collect_components(c, refs);
        }
    }
}

fn parse_cyclonedx(v: &Value) -> Result<VexDocument, String> {
    let list = v
        .get("vulnerabilities")
        .and_then(Value::as_array)
        .ok_or("CycloneDX document has no `vulnerabilities` array")?;
    let mut refs = BTreeMap::new();
    collect_components(v, &mut refs);
    if let Some(c) = v.get("metadata").and_then(|m| m.get("component")) {
        collect_components(c, &mut refs);
    }
    let mut statements = Vec::new();
    for (i, vuln) in list.iter().enumerate() {
        let at = |m: &str| format!("vulnerabilities[{i}]: {m}");
        let id = vuln
            .get("id")
            .and_then(Value::as_str)
            .ok_or_else(|| at("missing `id`"))?;
        let Some(analysis) = vuln.get("analysis") else {
            continue;
        };
        let state = analysis
            .get("state")
            .and_then(Value::as_str)
            .ok_or_else(|| at("`analysis` has no `state`"))?;
        let status = match state {
            "not_affected" | "false_positive" => Status::NotAffected,
            "resolved" | "resolved_with_pedigree" => Status::Fixed,
            "in_triage" => Status::UnderInvestigation,
            "exploitable" => Status::Affected,
            other => return Err(at(&format!("unknown analysis state `{}`", clean(other)))),
        };
        let mut ids = vec![id.to_ascii_lowercase()];
        if let Some(r) = vuln.get("references").and_then(Value::as_array) {
            ids.extend(
                r.iter()
                    .filter_map(|x| x.get("id").and_then(Value::as_str))
                    .map(str::to_ascii_lowercase),
            );
        }
        let affects = vuln
            .get("affects")
            .and_then(Value::as_array)
            .ok_or_else(|| at("missing `affects` array"))?;
        let products = affects
            .iter()
            .filter_map(|a| a.get("ref").and_then(Value::as_str))
            .filter_map(|r| Product::parse(refs.get(r).map_or(r, String::as_str)))
            .collect();
        statements.push(Statement {
            ids,
            products,
            status,
            reason: reason(
                state,
                text(analysis, "justification"),
                text(analysis, "detail"),
            ),
        });
    }
    Ok(VexDocument { statements })
}

#[cfg(test)]
mod tests {
    use super::*;

    const OPENVEX: &str = r#"{
      "@context": "https://openvex.dev/ns/v0.2.0",
      "@id": "https://example.com/vex/1", "author": "a", "timestamp": "2024-01-01T00:00:00Z",
      "version": 1,
      "statements": [
        {"vulnerability": {"name": "CVE-2024-0001", "aliases": ["GHSA-aaaa-bbbb-cccc"]},
         "products": [{"@id": "pkg:npm/lodash@4.17.20"}],
         "status": "not_affected", "justification": "vulnerable_code_not_in_execute_path",
         "impact_statement": "never called"},
        {"vulnerability": {"name": "CVE-2024-0002"},
         "products": [{"@id": "pkg:generic/app@1", "subcomponents": [{"@id": "pkg:npm/%40s/n@2.0.0?arch=x"}]}],
         "status": "fixed"},
        {"vulnerability": {"name": "CVE-2024-0003"},
         "products": [{"identifiers": {"purl": "pkg:pypi/django"}}],
         "status": "under_investigation"}
      ]}"#;

    #[test]
    fn openvex_suppresses_by_alias_and_product() {
        let d = VexDocument::parse(OPENVEX).unwrap();
        let v = d.verdict(
            "pkg:npm/lodash@4.17.20",
            &["GHSA-AAAA-BBBB-CCCC", "CVE-2024-0001"],
        );
        assert_eq!(
            v,
            Some(VexVerdict::Suppress {
                reason: "vulnerable_code_not_in_execute_path: never called".to_owned()
            })
        );
        // Another version of the package is not covered.
        assert_eq!(
            d.verdict("pkg:npm/lodash@4.17.21", &["CVE-2024-0001"]),
            None
        );
    }

    #[test]
    fn subcomponents_scoped_names_and_status_text() {
        let d = VexDocument::parse(OPENVEX).unwrap();
        assert_eq!(
            d.verdict("pkg:npm/@s/n@2.0.0", &["CVE-2024-0002"]),
            Some(VexVerdict::Suppress {
                reason: "fixed".to_owned()
            })
        );
    }

    #[test]
    fn under_investigation_annotates_and_versionless_purl_covers_all() {
        let d = VexDocument::parse(OPENVEX).unwrap();
        assert_eq!(
            d.verdict("pkg:pypi/django@5.0", &["CVE-2024-0003"]),
            Some(VexVerdict::Investigating)
        );
    }

    #[test]
    fn cyclonedx_states_and_bom_refs() {
        let doc = r#"{"bomFormat":"CycloneDX","specVersion":"1.5",
          "components":[{"bom-ref":"c1","type":"library","name":"x","purl":"pkg:cargo/serde@1.0.0"}],
          "vulnerabilities":[
            {"id":"CVE-1","analysis":{"state":"not_affected","justification":"code_not_reachable","detail":"d"},
             "affects":[{"ref":"c1"}]},
            {"id":"CVE-2","analysis":{"state":"exploitable"},"affects":[{"ref":"pkg:cargo/serde@1.0.0"}]},
            {"id":"CVE-3","analysis":{"state":"in_triage"},"affects":[{"ref":"pkg:cargo/serde@1.0.0"}]},
            {"id":"CVE-4","affects":[{"ref":"c1"}]}]}"#;
        let d = VexDocument::parse(doc).unwrap();
        let p = "pkg:cargo/serde@1.0.0";
        assert_eq!(
            d.verdict(p, &["CVE-1"]),
            Some(VexVerdict::Suppress {
                reason: "code_not_reachable: d".to_owned()
            })
        );
        assert_eq!(d.verdict(p, &["CVE-2"]), None);
        assert_eq!(d.verdict(p, &["CVE-3"]), Some(VexVerdict::Investigating));
        assert_eq!(d.verdict(p, &["CVE-4"]), None);
    }

    #[test]
    fn invalid_documents_name_the_first_error() {
        for (doc, want) in [
            ("{", "invalid JSON"),
            ("[]", "not a JSON object"),
            (r#"{"a":1}"#, "not an OpenVEX or CycloneDX"),
            (
                r#"{"@context":"https://x.example/","statements":[]}"#,
                "not an OpenVEX context",
            ),
            (
                r#"{"@context":"https://openvex.dev/ns/v0.2.0"}"#,
                "missing `statements`",
            ),
            (
                r#"{"@context":"https://openvex.dev/ns","statements":[{"vulnerability":"X","products":[],"status":"nope"}]}"#,
                "unknown status `nope`",
            ),
            (r#"{"bomFormat":"CycloneDX"}"#, "no `vulnerabilities`"),
        ] {
            let e = VexDocument::parse(doc).unwrap_err();
            assert!(e.contains(want), "{doc}: {e}");
        }
    }

    #[test]
    fn suppress_wins_over_investigating_in_any_order() {
        let doc = r#"{"@context":"https://openvex.dev/ns","statements":[
          {"vulnerability":"CVE-9","products":[{"@id":"pkg:npm/a@1"}],"status":"under_investigation"},
          {"vulnerability":"CVE-9","products":[{"@id":"pkg:npm/a@1"}],"status":"not_affected","justification":"j"}]}"#;
        let d = VexDocument::parse(doc).unwrap();
        assert!(matches!(
            d.verdict("pkg:npm/a@1", &["cve-9"]),
            Some(VexVerdict::Suppress { .. })
        ));
    }
}
