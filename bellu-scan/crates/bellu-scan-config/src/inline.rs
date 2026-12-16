//! Inline_Suppression comments (Requirement 5.7, 22.3, 22.4).
//!
//! A comment `bellu-scan:ignore <rule-id> [reason]` suppresses a Finding of
//! that exact rule id that starts on the comment's line or the next line.
//! The marker must directly follow a comment opener (whitespace allowed in
//! between): `//`, `#`, `--`, `/*`, `<!--` or `;`. Longer runs such as
//! `///`, `##`, `/**` and `;;` work too. The reason ends at the line end, at
//! a `*/` or `-->` closer, or where the next marker's comment starts.

use std::collections::BTreeMap;

/// The marker text.
pub const INLINE_MARKER: &str = "bellu-scan:ignore";

/// Comment openers, longest first within each family.
const OPENERS: &[&str] = &["<!--", "/**", "/*", "//", "--", "#", ";"];

/// One `bellu-scan:ignore` comment.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct InlineSuppression {
    pub rule_id: String,
    /// Trimmed; empty when none is given.
    pub reason: String,
}

/// Inline suppressions of one file: 1-based comment line → suppressions on it.
pub type InlineSuppressions = BTreeMap<u32, Vec<InlineSuppression>>;

/// Finds every Inline_Suppression in a file's text. Accepts LF and CRLF.
/// Lines past `u32::MAX` are ignored.
pub fn scan_inline_suppressions(text: &str) -> InlineSuppressions {
    let mut out = InlineSuppressions::new();
    for (idx, raw) in text.split('\n').enumerate() {
        // Cheap prefilter: most lines have no marker.
        if !raw.contains(INLINE_MARKER) {
            continue;
        }
        let Ok(line_no) = u32::try_from(idx + 1) else {
            break;
        };
        let line = raw.strip_suffix('\r').unwrap_or(raw);
        let found = scan_line(line);
        if !found.is_empty() {
            out.entry(line_no).or_default().extend(found);
        }
    }
    out
}

/// Returns (marker start, comment-opener start) for each marker that sits
/// right after a comment opener.
fn markers(line: &str) -> Vec<(usize, usize)> {
    let mut found = Vec::new();
    let mut from = 0;
    while let Some(off) = line[from..].find(INLINE_MARKER) {
        let start = from + off;
        from = start + INLINE_MARKER.len();
        let after_ok = line[from..].chars().next().is_none_or(char::is_whitespace);
        if !after_ok {
            continue;
        }
        let before = line[..start].trim_end_matches([' ', '\t']);
        if let Some(op) = OPENERS.iter().find(|op| before.ends_with(**op)) {
            found.push((start, before.len() - op.len()));
        }
    }
    found
}

fn scan_line(line: &str) -> Vec<InlineSuppression> {
    let marks = markers(line);
    let mut out = Vec::new();
    for (i, &(start, _)) in marks.iter().enumerate() {
        let end = marks.get(i + 1).map_or(line.len(), |&(_, opener)| opener);
        let mut body = &line[start + INLINE_MARKER.len()..end.max(start + INLINE_MARKER.len())];
        for closer in ["*/", "-->"] {
            if let Some(p) = body.find(closer) {
                body = &body[..p];
            }
        }
        let body = body.trim();
        let (rule_id, reason) = body.split_once(char::is_whitespace).unwrap_or((body, ""));
        if rule_id.is_empty() {
            continue;
        }
        out.push(InlineSuppression {
            rule_id: rule_id.to_owned(),
            reason: reason.trim().to_owned(),
        });
    }
    out
}

/// The suppression on line `start_line` or `start_line - 1` naming
/// `rule_id` exactly, preferring the same line.
pub fn find_inline<'a>(
    map: &'a InlineSuppressions,
    rule_id: &str,
    start_line: u32,
) -> Option<&'a InlineSuppression> {
    let lookup = |line: u32| {
        map.get(&line)
            .and_then(|v| v.iter().find(|s| s.rule_id == rule_id))
    };
    lookup(start_line).or_else(|| {
        start_line
            .checked_sub(1)
            .filter(|l| *l > 0)
            .and_then(lookup)
    })
}
