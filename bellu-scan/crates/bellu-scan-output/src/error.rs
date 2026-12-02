use std::fmt;
use std::path::PathBuf;

/// Failure while rendering or writing a report.
#[derive(Debug)]
pub enum OutputError {
    /// The document could not be serialized.
    Serialize(serde_json::Error),
    /// Writing to a stream (stdout) failed.
    Stream(std::io::Error),
    /// The `--template` file is missing or fails to render; names the path
    /// (Requirement 4.16).
    Template { path: PathBuf, message: String },
    /// Writing the `--output` file failed; names the path (Requirement 1.8).
    File {
        path: PathBuf,
        source: std::io::Error,
    },
}

impl fmt::Display for OutputError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            OutputError::Serialize(e) => write!(f, "cannot serialize output: {e}"),
            OutputError::Stream(e) => write!(f, "cannot write output: {e}"),
            OutputError::Template { path, message } => {
                write!(f, "template {}: {message}", path.display())
            }
            OutputError::File { path, source } => {
                write!(f, "cannot write {}: {source}", path.display())
            }
        }
    }
}

impl std::error::Error for OutputError {
    fn source(&self) -> Option<&(dyn std::error::Error + 'static)> {
        match self {
            OutputError::Serialize(e) => Some(e),
            OutputError::Stream(e) => Some(e),
            OutputError::File { source, .. } => Some(source),
            OutputError::Template { .. } => None,
        }
    }
}

impl From<serde_json::Error> for OutputError {
    fn from(e: serde_json::Error) -> Self {
        OutputError::Serialize(e)
    }
}
