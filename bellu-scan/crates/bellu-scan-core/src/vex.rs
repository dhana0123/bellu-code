//! Applying a VEX document to vulnerability Findings (Req 16.2, 16.3).
//!
//! The document parser lives in `bellu-scan-vuln`; the Orchestrator only
//! sees the [`VexSource`] trait, so the core crate depends on no Engine crate.

use bellu_scan_finding::{Details, Finding, SuppressedFinding, Suppression, SuppressionSource};

/// Tag on a Finding a VEX document lists as `under_investigation`.
pub const TAG_VEX_UNDER_INVESTIGATION: &str = "vex-under-investigation";

/// What a VEX document says about one package and vulnerability.
#[derive(Clone, Debug, PartialEq, Eq)]
pub enum VexVerdict {
    /// `not_affected` or `fixed`: the Finding is suppressed with `reason`.
    Suppress { reason: String },
    /// `under_investigation`: the Finding stays and gets a tag.
    Investigating,
}

/// A parsed VEX document.
pub trait VexSource: Send + Sync {
    /// The verdict for `purl` and the vulnerability ids (advisory id and
    /// aliases) of one Finding, `None` when no statement matches.
    fn verdict(&self, purl: &str, ids: &[&str]) -> Option<VexVerdict>;
}

/// Splits `findings` by `source`. Findings that are not vulnerabilities and
/// vulnerabilities without a matching statement pass through unchanged.
pub fn apply_vex(
    source: &dyn VexSource,
    findings: Vec<Finding>,
) -> (Vec<Finding>, Vec<SuppressedFinding>) {
    let mut kept = Vec::with_capacity(findings.len());
    let mut suppressed = Vec::new();
    for f in findings {
        let verdict = match f.details() {
            Details::Vulnerability(v) => {
                let mut ids: Vec<&str> = vec![v.advisory_id.as_str()];
                ids.extend(v.aliases.iter().map(String::as_str));
                source.verdict(&v.purl, &ids)
            }
            _ => None,
        };
        match verdict {
            None => kept.push(f),
            Some(VexVerdict::Suppress { reason }) => suppressed.push(SuppressedFinding {
                finding: f,
                suppression: Suppression {
                    source: SuppressionSource::Vex,
                    reason,
                },
            }),
            Some(VexVerdict::Investigating) => kept.push(add_tag(f, TAG_VEX_UNDER_INVESTIGATION)),
        }
    }
    (kept, suppressed)
}

/// `Finding` has no tag mutator, so this goes through its validated JSON
/// form; the Stable_ID and every other field are unchanged.
fn add_tag(f: Finding, tag: &str) -> Finding {
    let Ok(mut v) = serde_json::to_value(&f) else {
        return f;
    };
    if let Some(tags) = v.get_mut("tags").and_then(serde_json::Value::as_array_mut) {
        if tags.iter().any(|t| t.as_str() == Some(tag)) {
            return f;
        }
        tags.push(tag.into());
    }
    serde_json::from_value(v).unwrap_or(f)
}
