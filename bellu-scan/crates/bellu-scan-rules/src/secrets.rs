//! Secrets rule in the Bellu YAML rule format (design "Secrets rule",
//! Requirements 8.4–8.9, 9.12, 10).

use serde::de::Error as _;
use serde::{Deserialize, Deserializer, Serialize};

use bellu_scan_finding::Severity;

use crate::error::{RuleErrorKind, tagged};
use crate::rule::{Examples, is_default};
use crate::values::{self, PathGlob, RuleRegex};

/// One secrets rule. One rule per file.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct SecretsRule {
    pub id: String,
    #[serde(deserialize_with = "values::non_empty")]
    pub title: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub description: Option<String>,
    #[serde(with = "values::severity")]
    pub severity: Severity,
    /// Empty when absent; the loader reports it as missing provenance with
    /// the rule ID (Requirement 37.5).
    #[serde(default)]
    pub author: String,
    #[serde(default)]
    pub source: String,
    /// Keyword pre-filter (Requirement 8.4). Compared case-insensitively.
    /// Required for a rule with a `regex`; a path-only rule has none.
    #[serde(
        default,
        skip_serializing_if = "Vec::is_empty",
        deserialize_with = "values::string_set"
    )]
    pub keywords: Vec<String>,
    /// Absent only for a path-only rule (`file_paths` set).
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub regex: Option<RuleRegex>,
    /// Path-only rule: a file whose path matches one of these globs is
    /// reported without reading its content (for key files such as
    /// `id_rsa`). Cannot be combined with `regex`.
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub file_paths: Vec<PathGlob>,
    /// Composite rule: this rule's match counts only when every listed rule
    /// also matches in the same file (and within `within_lines` lines when
    /// set).
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub requires: Vec<Requirement>,
    /// Capture group that holds the secret value; absent means the whole match.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub secret_group: Option<u32>,
    /// Minimum Shannon entropy in bits per character (Requirement 8.5).
    #[serde(
        default,
        skip_serializing_if = "Option::is_none",
        deserialize_with = "entropy"
    )]
    pub entropy: Option<f64>,
    #[serde(
        default,
        skip_serializing_if = "Vec::is_empty",
        deserialize_with = "values::string_set"
    )]
    pub tags: Vec<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub resolution: Option<String>,
    #[serde(default, skip_serializing_if = "is_default")]
    pub allowlist: Allowlist,
    /// Live verification target [S]; used with `--verify-secrets`.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub verify: Option<Verify>,
    #[serde(default, skip_serializing_if = "is_default")]
    pub examples: Examples,
}

/// One companion match that a composite rule needs.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct Requirement {
    /// ID of another secrets rule.
    pub rule: String,
    /// Largest line distance between the two matches; absent means anywhere
    /// in the same file.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub within_lines: Option<u32>,
}

/// Matches that the rule discards (Requirement 8.6).
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct Allowlist {
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub paths: Vec<PathGlob>,
    #[serde(
        default,
        skip_serializing_if = "Vec::is_empty",
        deserialize_with = "values::string_set"
    )]
    pub stopwords: Vec<String>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub regexes: Vec<RuleRegex>,
    /// Commit IDs (7 to 64 hex digits, a prefix of the full ID) whose
    /// Findings are discarded; only used with `--git-history` [S].
    #[serde(
        default,
        skip_serializing_if = "Vec::is_empty",
        deserialize_with = "commit_ids"
    )]
    pub commits: Vec<String>,
}

/// Where a live verification call goes (Requirement 9.12) [S].
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct Verify {
    /// Bare host name; the secret is only ever sent to this host over HTTPS.
    #[serde(deserialize_with = "host")]
    pub host: String,
    pub method: VerifyMethod,
    #[serde(deserialize_with = "url_path")]
    pub path: String,
    pub auth: VerifyAuth,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "UPPERCASE")]
pub enum VerifyMethod {
    Get,
    Post,
    Head,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "lowercase")]
pub enum VerifyAuth {
    Bearer,
    Basic,
}

impl SecretsRule {
    /// Cross-field checks run after the schema checks. Returns
    /// `(key, kind, message)` for each problem.
    pub(crate) fn check(&self) -> Vec<(&'static str, RuleErrorKind, String)> {
        let mut out = Vec::new();
        match &self.regex {
            Some(regex) => {
                if !self.file_paths.is_empty() {
                    out.push((
                        "file_paths",
                        RuleErrorKind::InvalidValue,
                        "file_paths and regex cannot be combined; use file_paths alone for a path-only rule"
                            .to_owned(),
                    ));
                }
                if self.keywords.is_empty() {
                    out.push((
                        "keywords",
                        RuleErrorKind::InvalidValue,
                        "keywords must list at least one keyword for the pre-filter".to_owned(),
                    ));
                }
                if let Some(g) = self.secret_group {
                    let groups = regex.groups();
                    if g as usize > groups {
                        out.push((
                            "secret_group",
                            RuleErrorKind::InvalidValue,
                            format!(
                                "secret_group is {g} but the regex has {groups} capture group(s)"
                            ),
                        ));
                    }
                }
            }
            None => {
                if self.file_paths.is_empty() {
                    out.push((
                        "regex",
                        RuleErrorKind::MissingField,
                        "a secrets rule needs a regex, or file_paths for a path-only rule"
                            .to_owned(),
                    ));
                }
                for (key, used) in [
                    ("secret_group", self.secret_group.is_some()),
                    ("entropy", self.entropy.is_some()),
                    ("requires", !self.requires.is_empty()),
                    ("verify", self.verify.is_some()),
                ] {
                    if used && !self.file_paths.is_empty() {
                        out.push((
                            key,
                            RuleErrorKind::InvalidValue,
                            format!("{key} needs a regex and cannot be set on a path-only rule"),
                        ));
                    }
                }
            }
        }
        for r in &self.requires {
            if r.rule == self.id {
                out.push((
                    "requires",
                    RuleErrorKind::InvalidValue,
                    "a rule cannot require itself".to_owned(),
                ));
            }
        }
        out
    }
}

fn entropy<'de, D: Deserializer<'de>>(d: D) -> Result<Option<f64>, D::Error> {
    let v = f64::deserialize(d)?;
    if v.is_finite() && (0.0..=8.0).contains(&v) {
        Ok(Some(v))
    } else {
        Err(D::Error::custom(tagged(
            RuleErrorKind::InvalidValue,
            format!("entropy {v} is outside 0.0..=8.0 bits per character"),
        )))
    }
}

fn commit_ids<'de, D: Deserializer<'de>>(d: D) -> Result<Vec<String>, D::Error> {
    let v = values::string_set(d)?;
    let mut out = Vec::with_capacity(v.len());
    for s in v {
        let ok = (7..=64).contains(&s.len()) && s.bytes().all(|b| b.is_ascii_hexdigit());
        if !ok {
            return Err(D::Error::custom(tagged(
                RuleErrorKind::InvalidValue,
                format!("`{s}` is not a commit ID (7 to 64 hexadecimal digits)"),
            )));
        }
        out.push(s.to_ascii_lowercase());
    }
    Ok(out)
}

fn host<'de, D: Deserializer<'de>>(d: D) -> Result<String, D::Error> {
    let s = String::deserialize(d)?;
    let ok = !s.is_empty()
        && s.split('.').all(|l| {
            !l.is_empty()
                && !l.starts_with('-')
                && !l.ends_with('-')
                && l.bytes().all(|b| b.is_ascii_alphanumeric() || b == b'-')
        });
    if ok {
        Ok(s)
    } else {
        Err(D::Error::custom(tagged(
            RuleErrorKind::InvalidValue,
            format!("`{s}` is not a bare host name (no scheme, port or path)"),
        )))
    }
}

fn url_path<'de, D: Deserializer<'de>>(d: D) -> Result<String, D::Error> {
    let s = String::deserialize(d)?;
    if s.starts_with('/') && !s.chars().any(char::is_whitespace) {
        Ok(s)
    } else {
        Err(D::Error::custom(tagged(
            RuleErrorKind::InvalidValue,
            format!("`{s}` must start with `/` and contain no spaces"),
        )))
    }
}
