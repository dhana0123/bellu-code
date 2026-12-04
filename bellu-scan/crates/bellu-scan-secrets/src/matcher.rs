//! The shared matcher: one code path for the Secrets_Engine and for the
//! example harness behind `bellu-scan rules test` (Requirements 8.4 to 8.7).
//!
//! Per match the order is: select the `secret_group` capture, drop
//! placeholders and repeated characters, apply the stopword and regex
//! allowlists, then apply the entropy threshold. Path allowlists need a file
//! path and are applied by the caller through [`CompiledRule::path_allowed`].
use std::collections::HashMap;

use aho_corasick::{AhoCorasick, AhoCorasickBuilder, MatchKind};
use globset::{Glob, GlobSet, GlobSetBuilder};
use regex::Regex;

use bellu_scan_finding::Severity;
use bellu_scan_rules::{Requirement, SecretsRule, Verify};

/// Values that are never reported (Requirement 8.7), compared in lower case.
const PLACEHOLDERS: [&str; 4] = ["example", "changeme", "xxxx", "your_api_key_here"];

/// A match that passed every filter. Offsets are byte offsets in the text.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct Candidate {
    pub match_start: usize,
    pub match_end: usize,
    pub value_start: usize,
    pub value_end: usize,
}

impl Candidate {
    /// Length in bytes of the whole matched text (the overlap tie-breaker).
    pub fn match_len(&self) -> usize {
        self.match_end - self.match_start
    }
}

/// A secrets rule with its regexes and allowlists compiled.
#[derive(Debug)]
pub struct CompiledRule {
    pub id: String,
    pub title: String,
    pub description: String,
    pub severity: Severity,
    pub tags: Vec<String>,
    pub resolution: Option<String>,
    pub keywords: Vec<String>,
    /// Companion matches this rule needs (composite rule).
    pub requires: Vec<Requirement>,
    /// Live_Verification target [S]; `None` when the rule cannot be verified.
    pub verify: Option<Verify>,
    regex: Regex,
    group: usize,
    entropy: Option<f64>,
    stopwords: Vec<String>,
    allow_regexes: Vec<Regex>,
    allow_paths: GlobSet,
    allow_commits: Vec<String>,
}

impl CompiledRule {
    pub fn new(rule: &SecretsRule) -> Result<Self, String> {
        let regex = rule
            .regex
            .as_ref()
            .ok_or_else(|| "a path-only rule has no regex".to_owned())?;
        let mut paths = GlobSetBuilder::new();
        for p in &rule.allowlist.paths {
            let glob = Glob::new(p.as_str()).map_err(|e| format!("{}: {e}", p.as_str()))?;
            paths.add(glob);
        }
        let allow_paths = paths.build().map_err(|e| e.to_string())?;
        Ok(CompiledRule {
            id: rule.id.clone(),
            title: rule.title.clone(),
            description: rule
                .description
                .clone()
                .unwrap_or_else(|| rule.title.clone()),
            severity: rule.severity,
            tags: rule.tags.clone(),
            resolution: rule.resolution.clone(),
            keywords: rule.keywords.clone(),
            requires: rule.requires.clone(),
            verify: rule.verify.clone(),
            regex: regex.compile(),
            group: rule.secret_group.unwrap_or(0) as usize,
            entropy: rule.entropy,
            stopwords: rule
                .allowlist
                .stopwords
                .iter()
                .map(|s| s.to_lowercase())
                .collect(),
            allow_regexes: rule.allowlist.regexes.iter().map(|r| r.compile()).collect(),
            allow_paths,
            allow_commits: rule.allowlist.commits.clone(),
        })
    }

    /// True when the commit allowlist lists `commit` (Requirement 8.11). An
    /// entry may be an abbreviated ID, so it matches as a prefix.
    pub fn commit_allowed(&self, commit: &str) -> bool {
        let commit = commit.to_ascii_lowercase();
        self.allow_commits.iter().any(|c| commit.starts_with(c))
    }

    /// True when the path allowlist excludes `path` (`/` separators; a
    /// backslash is treated as a separator too, Requirement 8.6).
    pub fn path_allowed(&self, path: &str) -> bool {
        if self.allow_paths.is_empty() {
            return false;
        }
        if path.contains('\\') {
            self.allow_paths.is_match(path.replace('\\', "/"))
        } else {
            self.allow_paths.is_match(path)
        }
    }

    /// Every match in `text` that survives the filters. `stop` is polled
    /// between matches; when it returns true the scan of this rule ends and
    /// the second tuple member is `true` (the per-rule clock, Req 10.10).
    pub fn candidates(&self, text: &str, mut stop: impl FnMut() -> bool) -> (Vec<Candidate>, bool) {
        let mut out = Vec::new();
        for caps in self.regex.captures_iter(text) {
            if stop() {
                return (out, true);
            }
            let (Some(whole), Some(value)) = (caps.get(0), caps.get(self.group)) else {
                // The group did not take part in this match.
                continue;
            };
            if value.as_str().is_empty() || !self.accepts(value.as_str()) {
                continue;
            }
            out.push(Candidate {
                match_start: whole.start(),
                match_end: whole.end(),
                value_start: value.start(),
                value_end: value.end(),
            });
        }
        (out, false)
    }

    fn accepts(&self, value: &str) -> bool {
        if is_placeholder(value) {
            return false;
        }
        let low = value.to_lowercase();
        if self.stopwords.iter().any(|w| low.contains(w.as_str())) {
            return false;
        }
        if self.allow_regexes.iter().any(|r| r.is_match(value)) {
            return false;
        }
        // A value equal to the threshold is kept: drop only below it.
        !self.entropy.is_some_and(|min| entropy(value) < min)
    }
}

/// A path-only rule: reports a file by its path, without reading content.
#[derive(Debug)]
pub struct PathRule {
    pub id: String,
    pub title: String,
    pub description: String,
    pub severity: Severity,
    pub tags: Vec<String>,
    pub resolution: Option<String>,
    paths: GlobSet,
    allow_paths: GlobSet,
    allow_commits: Vec<String>,
}

fn glob_set<'a>(globs: impl Iterator<Item = &'a str>) -> Result<GlobSet, String> {
    let mut b = GlobSetBuilder::new();
    for g in globs {
        b.add(Glob::new(g).map_err(|e| format!("{g}: {e}"))?);
    }
    b.build().map_err(|e| e.to_string())
}

fn slash_path(path: &str) -> std::borrow::Cow<'_, str> {
    if path.contains('\\') {
        path.replace('\\', "/").into()
    } else {
        path.into()
    }
}

impl PathRule {
    pub fn new(rule: &SecretsRule) -> Result<Self, String> {
        Ok(PathRule {
            id: rule.id.clone(),
            title: rule.title.clone(),
            description: rule
                .description
                .clone()
                .unwrap_or_else(|| rule.title.clone()),
            severity: rule.severity,
            tags: rule.tags.clone(),
            resolution: rule.resolution.clone(),
            paths: glob_set(rule.file_paths.iter().map(|g| g.as_str()))?,
            allow_paths: glob_set(rule.allowlist.paths.iter().map(|g| g.as_str()))?,
            allow_commits: rule.allowlist.commits.clone(),
        })
    }

    /// True when the commit allowlist lists `commit` (prefix match).
    pub fn commit_allowed(&self, commit: &str) -> bool {
        let commit = commit.to_ascii_lowercase();
        self.allow_commits.iter().any(|c| commit.starts_with(c))
    }

    /// True when `path` matches a pattern and no allowlist path.
    pub fn matches(&self, path: &str) -> bool {
        let p = slash_path(path);
        self.paths.is_match(p.as_ref()) && !self.allow_paths.is_match(p.as_ref())
    }
}

/// Builds the keyword pre-filter automaton: ASCII case-insensitive,
/// standard match kind so overlapping keywords all report.
pub fn keyword_automaton<I, P>(patterns: I) -> Result<AhoCorasick, String>
where
    I: IntoIterator<Item = P>,
    P: AsRef<[u8]>,
{
    AhoCorasickBuilder::new()
        .ascii_case_insensitive(true)
        .match_kind(MatchKind::Standard)
        .build(patterns)
        .map_err(|e| e.to_string())
}

/// True when the rule reports at least one secret in `text`. Used by the
/// example harness: the same keyword pre-filter and filters as the Engine,
/// without a file path.
///
/// A path-only rule is tested on file paths: every line of `text` is a
/// path. A composite rule is tested on its own regex only, because an
/// example holds no other rule's match.
pub fn rule_matches(rule: &SecretsRule, text: &str) -> bool {
    if rule.regex.is_none() {
        let Ok(r) = PathRule::new(rule) else {
            return false;
        };
        return text.lines().any(|l| r.matches(l.trim()));
    }
    let Ok(ac) = keyword_automaton(&rule.keywords) else {
        return false;
    };
    if !ac.is_match(text) {
        return false;
    }
    let Ok(compiled) = CompiledRule::new(rule) else {
        return false;
    };
    !compiled.candidates(text, || false).0.is_empty()
}

/// Shannon entropy in bits per byte of the UTF-8 encoding.
pub fn entropy(s: &str) -> f64 {
    if s.is_empty() {
        return 0.0;
    }
    let mut counts: HashMap<u8, usize> = HashMap::new();
    for b in s.bytes() {
        *counts.entry(b).or_default() += 1;
    }
    let n = s.len() as f64;
    counts
        .values()
        .map(|&c| {
            let p = c as f64 / n;
            -p * p.log2()
        })
        .sum()
}

/// A listed placeholder, or two or more copies of one character.
pub fn is_placeholder(s: &str) -> bool {
    let low = s.to_lowercase();
    if PLACEHOLDERS.contains(&low.as_str()) {
        return true;
    }
    let mut chars = s.chars();
    chars
        .next()
        .is_some_and(|first| s.chars().count() > 1 && chars.all(|c| c == first))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn entropy_of_known_strings() {
        assert_eq!(entropy(""), 0.0);
        assert_eq!(entropy("aaaa"), 0.0);
        assert!((entropy("abcd") - 2.0).abs() < 1e-12);
    }

    #[test]
    fn entropy_counts_bytes_of_non_ascii_values() {
        // "é" is two bytes (0xC3 0xA9): 2 distinct bytes, 1 bit each.
        assert!((entropy("é") - 1.0).abs() < 1e-12);
    }

    #[test]
    fn placeholders_and_repeats() {
        assert!(is_placeholder("CHANGEME"));
        assert!(is_placeholder("Your_API_Key_Here"));
        assert!(is_placeholder("zzzzzzzz"));
        assert!(!is_placeholder("a"));
        assert!(!is_placeholder("abab"));
    }

    use proptest::prelude::*;

    proptest! {
        /// Entropy per byte is never negative and never above log2 of the
        /// number of bytes (all bytes distinct).
        #[test]
        fn entropy_is_bounded(s in "\\PC{0,64}") {
            let h = entropy(&s);
            prop_assert!(h >= 0.0);
            let n = s.len().max(1) as f64;
            prop_assert!(h <= n.log2() + 1e-9);
        }

        /// A value made of one repeated character is always a placeholder.
        #[test]
        fn repeated_character_is_a_placeholder(c in proptest::char::range('a', 'z'), n in 2usize..40) {
            prop_assert!(is_placeholder(&c.to_string().repeat(n)));
        }
    }
}
