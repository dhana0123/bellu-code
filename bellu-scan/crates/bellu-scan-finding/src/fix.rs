//! Suggested text replacements of code Findings (task 21.51, Requirements
//! 21.5 to 21.8) and the pure part of `--apply-fixes`: choosing the
//! replacements that can be applied together and rewriting the text.
//!
//! A [`FixSuggestion`] replaces the bytes `start..end` of the file named by
//! the Finding. It carries the SHA-256 of the file content the range refers
//! to, so a writer can refuse a file that changed after the scan.
use schemars::JsonSchema;
use serde::{Deserialize, Serialize};
use sha2::{Digest, Sha256};
/// One suggested replacement of a byte range of the Finding's file.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize, JsonSchema)]
pub struct FixSuggestion {
    /// Byte offset of the first replaced byte.
    pub start: u64,
    /// Byte offset after the last replaced byte (`start..end`).
    pub end: u64,
    /// The new text.
    pub replacement: String,
    /// Lower-case hex SHA-256 of the file content that `start` and `end`
    /// refer to.
    pub source_sha256: String,
}
/// Lower-case hex SHA-256 of `bytes` (the value of
/// [`FixSuggestion::source_sha256`]).
pub fn content_digest(bytes: &[u8]) -> String {
    let d = Sha256::digest(bytes);
    let mut s = String::with_capacity(64);
    for b in d {
        s.push(char::from(b"0123456789abcdef"[usize::from(b >> 4)]));
        s.push(char::from(b"0123456789abcdef"[usize::from(b & 15)]));
    }
    s
}
/// A replacement with the rule that suggested it.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct FixEdit<'a> {
    pub rule_id: &'a str,
    pub start: usize,
    pub end: usize,
    pub replacement: &'a str,
}
impl FixEdit<'_> {
    /// Two edits overlap when their byte ranges share a byte, or when both
    /// insert at the same offset. Edits that only touch (`a.end == b.start`)
    /// do not overlap.
    fn overlaps(&self, other: &FixEdit<'_>) -> bool {
        if self.start == self.end && other.start == other.end {
            return self.start == other.start;
        }
        self.start < other.end && other.start < self.end
    }
}
/// Two edits of one file that overlap; neither is applied.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct FixOverlap {
    pub first_rule: String,
    pub second_rule: String,
}
/// The outcome of [`apply_edits`].
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Applied {
    /// The new text.
    pub text: String,
    /// How many edits were applied.
    pub applied: usize,
    /// Every overlapping pair, in file order. Edits in a pair are dropped,
    /// also when they overlap only one other edit of a chain.
    pub overlaps: Vec<FixOverlap>,
    /// Edits dropped because the range is outside the text or not on
    /// character boundaries.
    pub invalid: usize,
}
/// Applies the edits that overlap no other edit to `text`.
///
/// Edits are sorted by position (then by rule ID, so the order of the input
/// does not matter). Every edit that overlaps another one is dropped together
/// with it, and each overlapping pair is reported.
pub fn apply_edits(text: &str, edits: &[FixEdit<'_>]) -> Applied {
    let mut valid: Vec<&FixEdit<'_>> = Vec::new();
    let mut invalid = 0;
    for e in edits {
        if e.start <= e.end
            && e.end <= text.len()
            && text.is_char_boundary(e.start)
            && text.is_char_boundary(e.end)
        {
            valid.push(e);
        } else {
            invalid += 1;
        }
    }
    valid.sort_by(|a, b| {
        (a.start, a.end, a.rule_id, a.replacement).cmp(&(b.start, b.end, b.rule_id, b.replacement))
    });
    valid.dedup();
    let mut conflicted = vec![false; valid.len()];
    let mut overlaps = Vec::new();
    for i in 0..valid.len() {
        for j in i + 1..valid.len() {
            // Sorted by start: once `j` starts after `i` ends, so do the rest.
            if valid[j].start > valid[i].end {
                break;
            }
            if valid[i].overlaps(valid[j]) {
                conflicted[i] = true;
                conflicted[j] = true;
                overlaps.push(FixOverlap {
                    first_rule: valid[i].rule_id.to_owned(),
                    second_rule: valid[j].rule_id.to_owned(),
                });
            }
        }
    }
    let mut out = String::with_capacity(text.len());
    let mut at = 0;
    let mut applied = 0;
    for (e, bad) in valid.iter().zip(&conflicted) {
        if *bad {
            continue;
        }
        out.push_str(&text[at..e.start]);
        out.push_str(e.replacement);
        at = e.end;
        applied += 1;
    }
    out.push_str(&text[at..]);
    Applied {
        text: out,
        applied,
        overlaps,
        invalid,
    }
}
#[cfg(test)]
mod tests {
    use super::*;
    fn e<'a>(rule: &'a str, start: usize, end: usize, r: &'a str) -> FixEdit<'a> {
        FixEdit {
            rule_id: rule,
            start,
            end,
            replacement: r,
        }
    }
    #[test]
    fn applies_disjoint_edits_in_any_order() {
        let t = "aaa bbb ccc";
        let a = apply_edits(t, &[e("r2", 8, 11, "C"), e("r1", 0, 3, "A")]);
        assert_eq!(a.text, "A bbb C");
        assert_eq!(a.applied, 2);
        assert!(a.overlaps.is_empty());
    }
    #[test]
    fn touching_edits_do_not_overlap() {
        let a = apply_edits("abcd", &[e("r1", 0, 2, "X"), e("r2", 2, 4, "Y")]);
        assert_eq!(a.text, "XY");
    }
    #[test]
    fn overlapping_edits_apply_neither_and_are_reported() {
        let a = apply_edits(
            "abcdef",
            &[e("r1", 0, 3, "X"), e("r2", 2, 5, "Y"), e("r3", 5, 6, "Z")],
        );
        assert_eq!(a.text, "abcdeZ");
        assert_eq!(a.applied, 1);
        assert_eq!(
            a.overlaps,
            vec![FixOverlap {
                first_rule: "r1".into(),
                second_rule: "r2".into()
            }]
        );
    }
    #[test]
    fn chain_of_overlaps_drops_all_three() {
        let a = apply_edits(
            "abcdefgh",
            &[e("a", 0, 3, "1"), e("b", 2, 5, "2"), e("c", 4, 8, "3")],
        );
        assert_eq!(a.text, "abcdefgh");
        assert_eq!(a.overlaps.len(), 2);
    }
    #[test]
    fn same_offset_insertions_overlap_and_contained_edit_overlaps() {
        let a = apply_edits("abc", &[e("a", 1, 1, "x"), e("b", 1, 1, "y")]);
        assert_eq!(a.text, "abc");
        let a = apply_edits("abcdef", &[e("a", 0, 6, "x"), e("b", 2, 3, "y")]);
        assert_eq!(a.text, "abcdef");
    }
    #[test]
    fn out_of_range_and_split_character_edits_are_dropped() {
        let a = apply_edits("é", &[e("a", 1, 2, "x"), e("b", 0, 9, "y")]);
        assert_eq!(a.text, "é");
        assert_eq!(a.invalid, 2);
    }
    #[test]
    fn digest_is_sha256_hex() {
        assert_eq!(
            content_digest(b"abc"),
            "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
        );
    }
}
