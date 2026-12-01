//! Applying Inline_Suppressions and the Ignore_File to Findings
//! (Requirement 5.5, 5.7–5.11, 16.1).

use std::collections::BTreeMap;

use bellu_scan_finding::{Details, Finding, SuppressedFinding, Suppression, SuppressionSource};

use crate::date::IgnoreDate;
use crate::ignore_file::IgnoreFile;
use crate::inline::{InlineSuppressions, find_inline};

/// Tag added to a vulnerability Finding whose only matching ignore entries
/// have expired (Requirement 5.10).
pub const TAG_IGNORE_EXPIRED: &str = "ignore-expired";

/// Inline suppressions per file, keyed by the Target-relative `/` path
/// (the same string as `Finding::file().as_str()`).
pub type InlineIndex = BTreeMap<String, InlineSuppressions>;

/// Result of [`apply_suppressions`].
#[derive(Debug, Clone, PartialEq, Default)]
pub struct SuppressionOutcome {
    /// Findings still reported (including vulnerabilities tagged
    /// `ignore-expired`), in input order.
    pub kept: Vec<Finding>,
    /// Suppressed Findings with source and reason, in input order.
    pub suppressed: Vec<SuppressedFinding>,
}

/// Splits Findings into kept and suppressed. Pure: `today` is the current
/// UTC date supplied by the caller ([`IgnoreDate::today_utc`] in the CLI).
///
/// Checked in this order, first match wins:
/// 1. Inline_Suppression naming the exact rule id on the Finding's start
///    line or the line before → source `inline`, the comment's reason.
/// 2. Ignore_File path glob matching the file → `ignore_file`, empty reason.
/// 3. Ignore_File `id:` equal to the Stable_ID → `ignore_file`, empty reason.
/// 4. Ignore_File `vuln:` naming the advisory id or an alias (or the rule
///    id) of a `vulnerability` Finding: the first active entry suppresses
///    with its reason; when every matching entry has expired the Finding is
///    kept with tag `ignore-expired` and `details.ignore_expired = true`.
///
/// VEX statements [S] would be step 5 with source `vex`.
///
/// Suppressions that match no Finding produce nothing.
pub fn apply_suppressions(
    findings: Vec<Finding>,
    ignore_file: Option<&IgnoreFile>,
    inline: &InlineIndex,
    today: IgnoreDate,
) -> SuppressionOutcome {
    let mut out = SuppressionOutcome::default();
    for f in findings {
        match decide(&f, ignore_file, inline, today) {
            Decision::Keep => out.kept.push(f),
            Decision::Expired => out.kept.push(mark_ignore_expired(f)),
            Decision::Suppress(source, reason) => out.suppressed.push(SuppressedFinding {
                finding: f,
                suppression: Suppression { source, reason },
            }),
        }
    }
    out
}

enum Decision {
    Keep,
    Expired,
    Suppress(SuppressionSource, String),
}

fn decide(
    f: &Finding,
    ignore_file: Option<&IgnoreFile>,
    inline: &InlineIndex,
    today: IgnoreDate,
) -> Decision {
    if let Some(s) = inline
        .get(f.file().as_str())
        .and_then(|m| find_inline(m, f.rule_id(), f.start_line()))
    {
        return Decision::Suppress(SuppressionSource::Inline, s.reason.clone());
    }
    let Some(ig) = ignore_file else {
        return Decision::Keep;
    };
    if ig.matches_path(f.file().as_str()) || ig.has_stable_id(f.stable_id()) {
        return Decision::Suppress(SuppressionSource::IgnoreFile, String::new());
    }
    if let Details::Vulnerability(v) = f.details() {
        let mut ids: Vec<&str> = vec![v.advisory_id.as_str(), f.rule_id()];
        ids.extend(v.aliases.iter().map(String::as_str));
        let mut any = false;
        for entry in ig.vuln_entries_for(&ids) {
            if entry.is_active(today) {
                return Decision::Suppress(
                    SuppressionSource::IgnoreFile,
                    entry.reason().to_owned(),
                );
            }
            any = true;
        }
        if any {
            return Decision::Expired;
        }
    }
    Decision::Keep
}

/// Adds the `ignore-expired` tag and sets `details.ignore_expired`.
///
/// `Finding` has no mutators for tags or details, so this goes through its
/// validated JSON form; Stable_ID and every other field are unchanged.
fn mark_ignore_expired(f: Finding) -> Finding {
    let Ok(mut v) = serde_json::to_value(&f) else {
        return f;
    };
    if let Some(tags) = v.get_mut("tags").and_then(serde_json::Value::as_array_mut) {
        tags.push(TAG_IGNORE_EXPIRED.into());
    }
    if let Some(d) = v
        .get_mut("details")
        .and_then(serde_json::Value::as_object_mut)
    {
        d.insert("ignore_expired".into(), true.into());
    }
    serde_json::from_value(v).unwrap_or(f)
}
