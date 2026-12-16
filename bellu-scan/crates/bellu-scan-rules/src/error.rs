//! Located rule errors (Requirements 10.2, 10.3, 10.8, 17.9, 17.10, 26.5, 37.5).
//!
//! Every error names the rule file, and the line, key and rule ID when they
//! are known. The CLI prints them and exits with code 2 before any Engine
//! runs.

use std::fmt;
use std::path::PathBuf;

/// What went wrong in a rule file.
#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Hash)]
pub enum RuleErrorKind {
    /// The file or the rules directory could not be read.
    Io,
    /// The text is not valid YAML (syntax error, several documents, duplicate key).
    InvalidYaml,
    /// A key that the closed rule schema does not define.
    UnknownKey,
    /// A required key is absent.
    MissingField,
    /// A known key with a value of the wrong type or out of range.
    InvalidValue,
    /// A severity outside critical, high, medium, low, info.
    InvalidSeverity,
    /// A regular expression that does not compile or exceeds the size limit.
    InvalidRegex,
    /// A pattern or taint specification that is not well formed.
    InvalidPattern,
    /// A language the SAST_Engine does not support.
    UnsupportedLanguage,
    /// `author` or `source` is missing or `source` is not `bellu-code-team`.
    MissingProvenance,
    /// No positive or no negative example.
    MissingExample,
    /// Two rule files define the same rule ID.
    DuplicateId,
    /// A Rego file without a `# METADATA` block or without required metadata.
    MissingMetadata,
}

impl RuleErrorKind {
    pub const fn as_str(self) -> &'static str {
        match self {
            RuleErrorKind::Io => "cannot read rules",
            RuleErrorKind::InvalidYaml => "invalid YAML",
            RuleErrorKind::UnknownKey => "unknown key",
            RuleErrorKind::MissingField => "missing field",
            RuleErrorKind::InvalidValue => "invalid value",
            RuleErrorKind::InvalidSeverity => "invalid severity",
            RuleErrorKind::InvalidRegex => "invalid regex",
            RuleErrorKind::InvalidPattern => "invalid pattern",
            RuleErrorKind::UnsupportedLanguage => "unsupported language",
            RuleErrorKind::MissingProvenance => "missing provenance",
            RuleErrorKind::MissingExample => "missing example",
            RuleErrorKind::DuplicateId => "duplicate rule id",
            RuleErrorKind::MissingMetadata => "missing metadata",
        }
    }

    /// Short code used to carry the kind through serde's string errors.
    const fn code(self) -> u8 {
        self as u8
    }

    fn from_code(c: u8) -> Option<Self> {
        use RuleErrorKind::*;
        [
            Io,
            InvalidYaml,
            UnknownKey,
            MissingField,
            InvalidValue,
            InvalidSeverity,
            InvalidRegex,
            InvalidPattern,
            UnsupportedLanguage,
            MissingProvenance,
            MissingExample,
            DuplicateId,
            MissingMetadata,
        ]
        .into_iter()
        .find(|k| k.code() == c)
    }
}

impl fmt::Display for RuleErrorKind {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(self.as_str())
    }
}

/// An error in one rule file.
///
/// `Display` writes `<path>:<line>:<column>: <kind> `<key>` in rule `<id>`: <message>`,
/// leaving out the parts that are not known.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct RuleError {
    pub kind: RuleErrorKind,
    /// The rule file (built-in rules use `rules/<rel path>`), or the rules
    /// directory for directory errors.
    pub path: PathBuf,
    /// 1-based line, when known.
    pub line: Option<usize>,
    /// 1-based column, when known.
    pub column: Option<usize>,
    /// Dotted key path such as `allowlist.regexes[1]`.
    pub key: Option<String>,
    /// The rule ID, when the file got far enough to name one.
    pub rule_id: Option<String>,
    pub message: String,
}

impl RuleError {
    pub(crate) fn new(
        kind: RuleErrorKind,
        path: impl Into<PathBuf>,
        message: impl Into<String>,
    ) -> Self {
        RuleError {
            kind,
            path: path.into(),
            line: None,
            column: None,
            key: None,
            rule_id: None,
            message: message.into(),
        }
    }

    pub(crate) fn at(mut self, line: Option<usize>) -> Self {
        self.line = line;
        self
    }

    pub(crate) fn key(mut self, key: impl Into<String>) -> Self {
        self.key = Some(key.into());
        self
    }

    pub(crate) fn rule(mut self, id: Option<&str>) -> Self {
        if self.rule_id.is_none() {
            self.rule_id = id.map(str::to_owned);
        }
        self
    }
}

impl fmt::Display for RuleError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(f, "{}", self.path.display())?;
        if let Some(line) = self.line {
            write!(f, ":{line}")?;
            if let Some(col) = self.column {
                write!(f, ":{col}")?;
            }
        }
        write!(f, ": {}", self.kind)?;
        if let Some(key) = &self.key {
            write!(f, " `{key}`")?;
        }
        if let Some(id) = &self.rule_id {
            write!(f, " in rule `{id}`")?;
        }
        write!(f, ": {}", self.message)
    }
}

impl std::error::Error for RuleError {}

/// All errors found while loading rules, sorted by path, line and kind.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct RuleErrors(pub Vec<RuleError>);

impl RuleErrors {
    pub fn iter(&self) -> std::slice::Iter<'_, RuleError> {
        self.0.iter()
    }

    pub fn len(&self) -> usize {
        self.0.len()
    }

    pub fn is_empty(&self) -> bool {
        self.0.is_empty()
    }

    pub(crate) fn sorted(mut v: Vec<RuleError>) -> Self {
        v.sort_by(|a, b| {
            (&a.path, a.line, a.kind, &a.key, &a.message)
                .cmp(&(&b.path, b.line, b.kind, &b.key, &b.message))
        });
        v.dedup();
        RuleErrors(v)
    }
}

impl fmt::Display for RuleErrors {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        for (i, e) in self.0.iter().enumerate() {
            if i > 0 {
                writeln!(f)?;
            }
            write!(f, "{e}")?;
        }
        Ok(())
    }
}

impl std::error::Error for RuleErrors {}

impl<'a> IntoIterator for &'a RuleErrors {
    type Item = &'a RuleError;
    type IntoIter = std::slice::Iter<'a, RuleError>;
    fn into_iter(self) -> Self::IntoIter {
        self.0.iter()
    }
}

/// Marker that brackets a kind code inside a serde custom error message, so
/// that validation done during deserialization keeps its error kind.
const TAG: char = '\u{1}';

/// A serde custom error message that carries `kind`.
pub(crate) fn tagged(kind: RuleErrorKind, msg: impl fmt::Display) -> String {
    format!("{TAG}{}{TAG}{msg}", kind.code() as char)
}

/// Splits a message produced by [`tagged`] (possibly with a prefix added by
/// the YAML library) into its kind and the plain message.
pub(crate) fn untag(msg: &str) -> (Option<RuleErrorKind>, String) {
    let Some(start) = msg.find(TAG) else {
        return (None, msg.to_owned());
    };
    let rest = &msg[start + TAG.len_utf8()..];
    let mut chars = rest.chars();
    let (Some(code), Some(TAG)) = (chars.next(), chars.next()) else {
        return (None, msg.to_owned());
    };
    let kind = u8::try_from(u32::from(code))
        .ok()
        .and_then(RuleErrorKind::from_code);
    (kind, chars.as_str().to_owned())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn display_includes_known_parts_only() {
        let e = RuleError::new(
            RuleErrorKind::InvalidRegex,
            "rules/secrets/a.yml",
            "unclosed group",
        )
        .at(Some(4))
        .key("regex")
        .rule(Some("secrets.a"));
        assert_eq!(
            e.to_string(),
            "rules/secrets/a.yml:4: invalid regex `regex` in rule `secrets.a`: unclosed group"
        );
        let e = RuleError::new(RuleErrorKind::Io, "/no/dir", "not found");
        assert_eq!(e.to_string(), "/no/dir: cannot read rules: not found");
    }

    #[test]
    fn tags_round_trip_through_prefixes() {
        let m = format!(
            "allowlist.regexes[0]: {}",
            tagged(RuleErrorKind::InvalidRegex, "bad")
        );
        assert_eq!(
            untag(&m),
            (Some(RuleErrorKind::InvalidRegex), "bad".to_owned())
        );
        assert_eq!(untag("plain"), (None, "plain".to_owned()));
    }
}
