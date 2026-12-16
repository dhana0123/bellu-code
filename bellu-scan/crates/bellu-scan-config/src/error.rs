//! Located config errors (Requirement 5.4, 5.14).

use std::fmt;
use std::path::{Path, PathBuf};

/// What went wrong in a config file.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum ConfigErrorKind {
    /// The file exists but could not be read.
    Io,
    /// The text is not valid YAML (syntax error, several documents, duplicate key).
    InvalidYaml,
    /// A key that the closed schema does not define.
    UnknownKey,
    /// A known key with a value of the wrong type or out of range.
    InvalidValue,
}

impl ConfigErrorKind {
    pub const fn as_str(self) -> &'static str {
        match self {
            ConfigErrorKind::Io => "cannot read config file",
            ConfigErrorKind::InvalidYaml => "invalid YAML",
            ConfigErrorKind::UnknownKey => "unknown key",
            ConfigErrorKind::InvalidValue => "invalid value",
        }
    }
}

/// An error in a config file. The CLI prints it and exits with code 2
/// before any Engine runs.
///
/// `Display` writes `<path>:<line>:<column>: <kind> `<key>`: <message>`,
/// leaving out the parts that are not known.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ConfigError {
    pub kind: ConfigErrorKind,
    /// The config file.
    pub path: PathBuf,
    /// 1-based line, when the error has a position.
    pub line: Option<usize>,
    /// 1-based column, when the error has a position.
    pub column: Option<usize>,
    /// Dotted key path such as `limits.file_size` or `engines[1]`.
    pub key: Option<String>,
    pub message: String,
}

impl ConfigError {
    pub(crate) fn io(path: &Path, err: &std::io::Error) -> Self {
        ConfigError {
            kind: ConfigErrorKind::Io,
            path: path.to_path_buf(),
            line: None,
            column: None,
            key: None,
            message: err.to_string(),
        }
    }
}

impl fmt::Display for ConfigError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(f, "{}", self.path.display())?;
        if let Some(line) = self.line {
            write!(f, ":{line}")?;
            if let Some(col) = self.column {
                write!(f, ":{col}")?;
            }
        }
        write!(f, ": {}", self.kind.as_str())?;
        if let Some(key) = &self.key {
            write!(f, " `{key}`")?;
        }
        write!(f, ": {}", self.message)
    }
}

impl std::error::Error for ConfigError {}

/// An invalid value in one of the `BELLU_SCAN_*` environment variables.
/// The CLI prints it and exits with code 2.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct EnvError {
    pub var: &'static str,
    pub message: String,
}

impl fmt::Display for EnvError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(f, "environment variable {}: {}", self.var, self.message)
    }
}

impl std::error::Error for EnvError {}
