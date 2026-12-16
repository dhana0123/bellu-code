//! Validated scalar values used by the rule formats. Each type checks its
//! value while it is deserialized, so a bad value is reported with the line
//! and key where it was written.

use std::collections::BTreeSet;
use std::fmt;

use bellu_scan_finding::Severity;
use regex::{Regex, RegexBuilder};
use serde::de::Error as _;
use serde::{Deserialize, Deserializer, Serialize, Serializer};

use crate::error::{RuleErrorKind, tagged};

/// Longest regular expression source accepted, in bytes.
pub const MAX_REGEX_LEN: usize = 4096;

/// Compiled-program size limit for rule regexes, in bytes. The `regex` crate
/// runs in linear time in the input (Requirement 10.9); this bounds the
/// memory a single rule can take.
pub const REGEX_SIZE_LIMIT: usize = 1 << 20;

/// Compiles `src` with the rule regex limits.
pub fn compile_regex(src: &str) -> Result<Regex, String> {
    if src.is_empty() {
        return Err("regex is empty".into());
    }
    if src.len() > MAX_REGEX_LEN {
        return Err(format!(
            "regex is {} bytes long; the limit is {MAX_REGEX_LEN}",
            src.len()
        ));
    }
    RegexBuilder::new(src)
        .size_limit(REGEX_SIZE_LIMIT)
        .dfa_size_limit(REGEX_SIZE_LIMIT)
        .build()
        .map_err(|e| match e {
            regex::Error::CompiledTooBig(limit) => {
                format!("regex compiles to more than {limit} bytes; simplify it or lower repetition counts")
            }
            other => one_line(&other.to_string()),
        })
}

/// The regex crate prints multi-line errors with a caret diagram; keep the
/// last line, which holds the reason, plus the pattern.
fn one_line(msg: &str) -> String {
    let lines: Vec<&str> = msg
        .lines()
        .map(str::trim)
        .filter(|l| !l.is_empty())
        .collect();
    match lines.as_slice() {
        [] => msg.to_owned(),
        [only] => (*only).to_owned(),
        [.., last] => (*last).strip_prefix("error: ").unwrap_or(last).to_owned(),
    }
}

/// A regular expression that compiled under the rule limits. Holds the
/// source text; Engines compile it again with their own options.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct RuleRegex(String);

impl RuleRegex {
    pub fn new(src: &str) -> Result<Self, String> {
        compile_regex(src).map(|_| RuleRegex(src.to_owned()))
    }

    pub fn as_str(&self) -> &str {
        &self.0
    }

    /// Compiles the regex. Never fails for a value built by [`RuleRegex::new`]
    /// or deserialization.
    pub fn compile(&self) -> Regex {
        compile_regex(&self.0).expect("validated at load time")
    }

    /// Number of capture groups, not counting the whole match.
    pub fn groups(&self) -> usize {
        self.compile().captures_len() - 1
    }
}

impl Serialize for RuleRegex {
    fn serialize<S: Serializer>(&self, s: S) -> Result<S::Ok, S::Error> {
        s.serialize_str(&self.0)
    }
}

impl<'de> Deserialize<'de> for RuleRegex {
    fn deserialize<D: Deserializer<'de>>(d: D) -> Result<Self, D::Error> {
        let s = String::deserialize(d)?;
        RuleRegex::new(&s).map_err(|e| D::Error::custom(tagged(RuleErrorKind::InvalidRegex, e)))
    }
}

/// A name matcher used by SAST patterns: either `/regex/`, or a dotted path
/// such as `subprocess.$FN` or `req.(query|body)` whose segments are
/// identifiers, metavariables (`$X`), `*`, or a parenthesised list of
/// identifier alternatives.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct NamePattern(String);

impl NamePattern {
    pub fn new(src: &str) -> Result<Self, String> {
        if let Some(inner) = src.strip_prefix('/').and_then(|r| r.strip_suffix('/'))
            && src.len() >= 2
        {
            compile_regex(inner).map_err(|e| format!("invalid regex in `{src}`: {e}"))?;
            return Ok(NamePattern(src.to_owned()));
        }
        if src.is_empty() {
            return Err("name is empty".into());
        }
        for seg in src.split('.') {
            check_segment(seg).map_err(|e| format!("invalid name `{src}`: {e}"))?;
        }
        Ok(NamePattern(src.to_owned()))
    }

    pub fn as_str(&self) -> &str {
        &self.0
    }

    /// True for the `/regex/` form.
    pub fn is_regex(&self) -> bool {
        self.0.len() >= 2 && self.0.starts_with('/') && self.0.ends_with('/')
    }

    /// Metavariables named in the path form.
    pub fn metavars(&self) -> BTreeSet<String> {
        if self.is_regex() {
            return BTreeSet::new();
        }
        metavars_in(&self.0)
    }
}

fn check_segment(seg: &str) -> Result<(), String> {
    if seg.is_empty() {
        return Err("empty segment".into());
    }
    if seg == "*" || is_ident(seg) || Metavar::is_valid(seg) {
        return Ok(());
    }
    if let Some(inner) = seg.strip_prefix('(').and_then(|r| r.strip_suffix(')')) {
        let alts: Vec<&str> = inner.split('|').collect();
        if alts.len() >= 2 && alts.iter().all(|a| is_ident(a)) {
            return Ok(());
        }
        return Err(format!(
            "`{seg}` must list two or more identifiers separated by `|`"
        ));
    }
    Err(format!(
        "segment `{seg}` is not an identifier, `$METAVAR`, `*` or `(a|b)` list"
    ))
}

fn is_ident(s: &str) -> bool {
    let mut c = s.chars();
    matches!(c.next(), Some(f) if f.is_ascii_alphabetic() || f == '_')
        && c.all(|ch| ch.is_ascii_alphanumeric() || ch == '_')
}

impl Serialize for NamePattern {
    fn serialize<S: Serializer>(&self, s: S) -> Result<S::Ok, S::Error> {
        s.serialize_str(&self.0)
    }
}

impl<'de> Deserialize<'de> for NamePattern {
    fn deserialize<D: Deserializer<'de>>(d: D) -> Result<Self, D::Error> {
        let s = String::deserialize(d)?;
        NamePattern::new(&s).map_err(|e| D::Error::custom(tagged(RuleErrorKind::InvalidPattern, e)))
    }
}

/// A metavariable name: `$` followed by an upper-case letter or `_`, then
/// upper-case letters, digits or `_` (for example `$CMD`, `$X1`).
#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord)]
pub struct Metavar(String);

impl Metavar {
    pub fn is_valid(s: &str) -> bool {
        let Some(rest) = s.strip_prefix('$') else {
            return false;
        };
        let mut c = rest.chars();
        matches!(c.next(), Some(f) if f.is_ascii_uppercase() || f == '_')
            && c.all(|ch| ch.is_ascii_uppercase() || ch.is_ascii_digit() || ch == '_')
    }

    pub fn as_str(&self) -> &str {
        &self.0
    }
}

impl Serialize for Metavar {
    fn serialize<S: Serializer>(&self, s: S) -> Result<S::Ok, S::Error> {
        s.serialize_str(&self.0)
    }
}

impl<'de> Deserialize<'de> for Metavar {
    fn deserialize<D: Deserializer<'de>>(d: D) -> Result<Self, D::Error> {
        let s = String::deserialize(d)?;
        if Metavar::is_valid(&s) {
            Ok(Metavar(s))
        } else {
            Err(D::Error::custom(tagged(
                RuleErrorKind::InvalidPattern,
                format!(
                    "`{s}` is not a metavariable (expected `$` and upper-case letters, digits or `_`)"
                ),
            )))
        }
    }
}

/// Every `$NAME` metavariable written in `text`.
pub fn metavars_in(text: &str) -> BTreeSet<String> {
    let mut out = BTreeSet::new();
    let b = text.as_bytes();
    let mut i = 0;
    while i < b.len() {
        if b[i] == b'$' {
            let mut j = i + 1;
            while j < b.len()
                && (b[j].is_ascii_uppercase() || b[j].is_ascii_digit() || b[j] == b'_')
            {
                j += 1;
            }
            let name = &text[i..j];
            if Metavar::is_valid(name) {
                out.insert(name.to_owned());
            }
            i = j.max(i + 1);
        } else {
            i += 1;
        }
    }
    out
}

/// A CWE tag such as `CWE-78`.
#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord)]
pub struct Cwe(String);

impl Cwe {
    pub fn as_str(&self) -> &str {
        &self.0
    }
}

impl Serialize for Cwe {
    fn serialize<S: Serializer>(&self, s: S) -> Result<S::Ok, S::Error> {
        s.serialize_str(&self.0)
    }
}

impl<'de> Deserialize<'de> for Cwe {
    fn deserialize<D: Deserializer<'de>>(d: D) -> Result<Self, D::Error> {
        let s = String::deserialize(d)?;
        let ok = s
            .strip_prefix("CWE-")
            .is_some_and(|n| !n.is_empty() && n.bytes().all(|b| b.is_ascii_digit()));
        if ok {
            Ok(Cwe(s))
        } else {
            Err(D::Error::custom(tagged(
                RuleErrorKind::InvalidValue,
                format!("`{s}` is not a CWE tag (expected `CWE-<number>`)"),
            )))
        }
    }
}

/// An OWASP Top 10 tag such as `A03:2021`.
#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord)]
pub struct Owasp(String);

impl Owasp {
    pub fn as_str(&self) -> &str {
        &self.0
    }
}

impl Serialize for Owasp {
    fn serialize<S: Serializer>(&self, s: S) -> Result<S::Ok, S::Error> {
        s.serialize_str(&self.0)
    }
}

impl<'de> Deserialize<'de> for Owasp {
    fn deserialize<D: Deserializer<'de>>(d: D) -> Result<Self, D::Error> {
        let s = String::deserialize(d)?;
        let b = s.as_bytes();
        let ok = b.len() == 8
            && b[0] == b'A'
            && b[1].is_ascii_digit()
            && b[2].is_ascii_digit()
            && b[3] == b':'
            && b[4..].iter().all(u8::is_ascii_digit);
        if ok {
            Ok(Owasp(s))
        } else {
            Err(D::Error::custom(tagged(
                RuleErrorKind::InvalidValue,
                format!("`{s}` is not an OWASP Top 10 tag (expected for example `A03:2021`)"),
            )))
        }
    }
}

/// A path glob for allowlists, checked with `globset`.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct PathGlob(String);

impl PathGlob {
    pub fn as_str(&self) -> &str {
        &self.0
    }
}

impl Serialize for PathGlob {
    fn serialize<S: Serializer>(&self, s: S) -> Result<S::Ok, S::Error> {
        s.serialize_str(&self.0)
    }
}

impl<'de> Deserialize<'de> for PathGlob {
    fn deserialize<D: Deserializer<'de>>(d: D) -> Result<Self, D::Error> {
        let s = String::deserialize(d)?;
        globset::Glob::new(&s)
            .map(|_| PathGlob(s.clone()))
            .map_err(|e| {
                D::Error::custom(tagged(
                    RuleErrorKind::InvalidValue,
                    format!("invalid glob `{s}`: {e}"),
                ))
            })
    }
}

/// Lower-case severity names only; anything else is an `InvalidSeverity`
/// error that lists the valid names.
pub(crate) mod severity {
    use super::*;

    pub fn serialize<S: Serializer>(v: &Severity, s: S) -> Result<S::Ok, S::Error> {
        s.serialize_str(v.as_str())
    }

    pub fn deserialize<'de, D: Deserializer<'de>>(d: D) -> Result<Severity, D::Error> {
        let s = String::deserialize(d)?;
        s.parse::<Severity>().map_err(|_| {
            let valid: Vec<&str> = Severity::ALL.iter().rev().map(|v| v.as_str()).collect();
            D::Error::custom(tagged(
                RuleErrorKind::InvalidSeverity,
                format!("`{s}` is not a severity; valid: {}", valid.join(", ")),
            ))
        })
    }
}

/// A non-empty string after trimming.
pub(crate) fn non_empty<'de, D: Deserializer<'de>>(d: D) -> Result<String, D::Error> {
    let s = String::deserialize(d)?;
    if s.trim().is_empty() {
        Err(D::Error::custom(tagged(
            RuleErrorKind::InvalidValue,
            "must not be empty",
        )))
    } else {
        Ok(s)
    }
}

/// A list of distinct, non-empty strings.
pub(crate) fn string_set<'de, D: Deserializer<'de>>(d: D) -> Result<Vec<String>, D::Error> {
    let v: Vec<String> = Vec::deserialize(d)?;
    let mut seen = BTreeSet::new();
    for s in &v {
        if s.trim().is_empty() {
            return Err(D::Error::custom(tagged(
                RuleErrorKind::InvalidValue,
                "list holds an empty string",
            )));
        }
        if !seen.insert(s) {
            return Err(D::Error::custom(tagged(
                RuleErrorKind::InvalidValue,
                format!("`{s}` is listed twice"),
            )));
        }
    }
    Ok(v)
}

impl fmt::Display for NamePattern {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(&self.0)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn regex_limits() {
        assert!(RuleRegex::new(r"\b(ab_[A-Z0-9]{8})\b").is_ok());
        let e = RuleRegex::new("(unclosed").unwrap_err();
        assert!(e.contains("unclosed"), "{e}");
        assert!(RuleRegex::new("").is_err());
        let long = "a".repeat(MAX_REGEX_LEN + 1);
        assert!(RuleRegex::new(&long).unwrap_err().contains("limit"));
        // Short source, huge compiled program.
        let e = RuleRegex::new(r"(\w{100}){100}").unwrap_err();
        assert!(e.contains("compiles to more than"), "{e}");
        // Look-around is not supported by the linear-time engine.
        assert!(RuleRegex::new(r"a(?=b)").is_err());
    }

    #[test]
    fn name_patterns() {
        for ok in [
            "subprocess.$FN",
            "req.(query|body|params)",
            "os.system",
            "*.exec",
            "/^test_/",
            "$X",
        ] {
            assert!(NamePattern::new(ok).is_ok(), "{ok}");
        }
        for bad in ["", "a..b", "a.(b)", "a.b-c", "/(/", "$lower"] {
            assert!(NamePattern::new(bad).is_err(), "{bad}");
        }
        assert_eq!(
            NamePattern::new("$OBJ.$FN").unwrap().metavars(),
            ["$FN".to_owned(), "$OBJ".to_owned()].into()
        );
    }

    #[test]
    fn metavars_in_text() {
        assert_eq!(
            metavars_in("call $CMD with $X1 and $lower and $"),
            ["$CMD".to_owned(), "$X1".to_owned()].into()
        );
    }
}
