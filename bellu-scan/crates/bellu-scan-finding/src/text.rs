//! Evidence truncation (Requirement 2.6), secret redaction (Requirement 9.1,
//! 9.4) and whitespace normalization for fingerprints (Requirement 2.13).
//!
//! All lengths are counted in Unicode scalar values (`char`), not bytes, so
//! the functions never split a UTF-8 sequence.

use std::borrow::Cow;

/// Maximum number of characters in `evidence`.
pub const MAX_EVIDENCE_CHARS: usize = 1000;

/// Suffix of a truncated evidence value.
pub const TRUNCATION_MARKER: &str = "...";

/// Mask written after the kept prefix of a secret, or alone for short values.
pub const REDACTION_MASK: &str = "****";

/// Number of leading characters of a secret kept by [`redact`].
pub const REDACTION_KEEP: usize = 4;

/// Secrets with at most this many characters are fully masked.
pub const REDACTION_SHORT_MAX: usize = 8;

/// Returns `s` unchanged when it has at most [`MAX_EVIDENCE_CHARS`]
/// characters; otherwise its first 997 characters followed by `...`, for a
/// total of exactly 1000 characters.
pub fn truncate_evidence(s: &str) -> Cow<'_, str> {
    let keep = MAX_EVIDENCE_CHARS - TRUNCATION_MARKER.len();
    // Byte index of the character just past the limit, if there is one.
    match s.char_indices().nth(MAX_EVIDENCE_CHARS) {
        None => Cow::Borrowed(s),
        Some(_) => {
            let cut = s.char_indices().nth(keep).map_or(s.len(), |(i, _)| i);
            let mut out = String::with_capacity(cut + TRUNCATION_MARKER.len());
            out.push_str(&s[..cut]);
            out.push_str(TRUNCATION_MARKER);
            Cow::Owned(out)
        }
    }
}

/// Redacts a secret value: `****` when it has 8 characters or fewer,
/// otherwise its first 4 characters followed by `****`.
pub fn redact(value: &str) -> String {
    if value.chars().count() <= REDACTION_SHORT_MAX {
        return REDACTION_MASK.to_owned();
    }
    let cut = value
        .char_indices()
        .nth(REDACTION_KEEP)
        .map_or(value.len(), |(i, _)| i);
    let mut out = String::with_capacity(cut + REDACTION_MASK.len());
    out.push_str(&value[..cut]);
    out.push_str(REDACTION_MASK);
    out
}

/// Replaces every occurrence of `value` in `text` with [`redact`]`(value)`.
/// An empty `value` leaves `text` unchanged.
///
/// Call this before [`truncate_evidence`]: truncating first could cut a
/// secret in half so that the remaining prefix no longer matches and stays
/// in clear text.
pub fn redact_in(text: &str, value: &str) -> String {
    if value.is_empty() {
        return text.to_owned();
    }
    text.replace(value, &redact(value))
}

/// Collapses every run of Unicode whitespace to one ASCII space and trims
/// both ends. Used so that re-indenting a snippet keeps its Stable_ID.
pub fn normalize_ws(s: &str) -> String {
    let mut out = String::with_capacity(s.len());
    for word in s.split_whitespace() {
        if !out.is_empty() {
            out.push(' ');
        }
        out.push_str(word);
    }
    out
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn truncate_keeps_short_values() {
        assert_eq!(truncate_evidence(""), "");
        let exact = "a".repeat(1000);
        assert!(matches!(truncate_evidence(&exact), Cow::Borrowed(_)));
        assert_eq!(truncate_evidence(&exact), exact);
    }

    #[test]
    fn truncate_cuts_long_values_to_1000_chars() {
        let long = "b".repeat(1001);
        let t = truncate_evidence(&long);
        assert_eq!(t.chars().count(), 1000);
        assert!(t.ends_with("..."));
        assert_eq!(&t[..997], &long[..997]);
    }

    #[test]
    fn truncate_counts_chars_not_bytes() {
        // 1000 four-byte characters: 4000 bytes but within the limit.
        let emoji = "😀".repeat(1000);
        assert_eq!(truncate_evidence(&emoji), emoji);
        // 1001 multi-byte characters: cut on a char boundary.
        let mixed = "é".repeat(1001);
        let t = truncate_evidence(&mixed);
        assert_eq!(t.chars().count(), 1000);
        assert_eq!(t, format!("{}...", "é".repeat(997)));
    }

    #[test]
    fn redact_short_values_fully() {
        assert_eq!(redact(""), "****");
        assert_eq!(redact("a"), "****");
        assert_eq!(redact("12345678"), "****");
        // 8 characters, 16 bytes: still short.
        assert_eq!(redact("ééééééé1"), "****");
    }

    #[test]
    fn redact_long_values_keeps_first_four_chars() {
        assert_eq!(redact("123456789"), "1234****");
        assert_eq!(redact("AKIAIOSFODNN7EXAMPLE"), "AKIA****");
        assert_eq!(redact("日本語のひみつです"), "日本語の****");
    }

    #[test]
    fn redact_in_replaces_every_occurrence() {
        let v = "ghp_abcdefghijklmnop";
        let text = format!("a={v} b={v}");
        let out = redact_in(&text, v);
        assert_eq!(out, "a=ghp_**** b=ghp_****");
        assert!(!out.contains(v));
        assert_eq!(redact_in("x = 1", ""), "x = 1");
        assert_eq!(redact_in("pw=hunter2", "hunter2"), "pw=****");
    }

    #[test]
    fn redact_then_truncate_leaves_no_partial_secret() {
        // The secret straddles the truncation point.
        let v = "SECRETVALUE0123456789";
        let text = format!("{}{v}", "x".repeat(990));
        let out = truncate_evidence(&redact_in(&text, v)).into_owned();
        assert!(!out.contains("VALUE"));
        assert!(out.chars().count() <= MAX_EVIDENCE_CHARS);
    }

    #[test]
    fn normalize_ws_collapses_and_trims() {
        assert_eq!(normalize_ws("  a\t\tb \n c  "), "a b c");
        assert_eq!(normalize_ws("a\u{00a0}b"), "a b");
        assert_eq!(normalize_ws(" \n\t "), "");
    }
}
