//! Target-relative paths (Requirement 2.2) and line ranges (Requirement 2.3,
//! 2.4).

use std::fmt;
use std::path::{Component, Path};

use serde::{Deserialize, Serialize};

/// A path relative to the Target, written with `/` separators.
///
/// Invariants: not empty, does not start with `/`, and has no empty, `.`,
/// or `..` segment. A backslash is kept as an ordinary character because it
/// is a legal file-name character on Unix; [`RelPath::from_path`] turns
/// Windows separators into `/` because it splits on OS path components.
#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Hash, Serialize, Deserialize)]
#[serde(try_from = "String", into = "String")]
pub struct RelPath(String);

/// Error for an invalid [`RelPath`] or [`LineRange`].
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum LocationError {
    EmptyPath,
    AbsolutePath(String),
    BadSegment(String),
    NonUtf8Path,
    StartLineZero,
    EndBeforeStart { start: u32, end: u32 },
}

impl fmt::Display for LocationError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            LocationError::EmptyPath => f.write_str("path is empty"),
            LocationError::AbsolutePath(p) => write!(f, "path {p:?} is not relative to the target"),
            LocationError::BadSegment(p) => {
                write!(f, "path {p:?} has an empty, '.' or '..' segment")
            }
            LocationError::NonUtf8Path => f.write_str("path is not valid UTF-8"),
            LocationError::StartLineZero => f.write_str("start_line must be at least 1"),
            LocationError::EndBeforeStart { start, end } => {
                write!(f, "end_line {end} is before start_line {start}")
            }
        }
    }
}

impl std::error::Error for LocationError {}

impl RelPath {
    /// Validates a path already written with `/` separators.
    pub fn parse(s: &str) -> Result<Self, LocationError> {
        if s.is_empty() {
            return Err(LocationError::EmptyPath);
        }
        if s.starts_with('/') {
            return Err(LocationError::AbsolutePath(s.to_owned()));
        }
        if s.split('/')
            .any(|seg| seg.is_empty() || seg == "." || seg == "..")
        {
            return Err(LocationError::BadSegment(s.to_owned()));
        }
        Ok(RelPath(s.to_owned()))
    }

    /// Builds a RelPath from an OS path relative to the Target, joining its
    /// components with `/`. `.` components are dropped; `..`, a root, or a
    /// drive prefix is rejected.
    pub fn from_path(path: &Path) -> Result<Self, LocationError> {
        let mut out = String::new();
        for c in path.components() {
            match c {
                Component::Normal(seg) => {
                    let seg = seg.to_str().ok_or(LocationError::NonUtf8Path)?;
                    if !out.is_empty() {
                        out.push('/');
                    }
                    out.push_str(seg);
                }
                Component::CurDir => {}
                Component::ParentDir => {
                    return Err(LocationError::BadSegment(path.display().to_string()));
                }
                Component::RootDir | Component::Prefix(_) => {
                    return Err(LocationError::AbsolutePath(path.display().to_string()));
                }
            }
        }
        RelPath::parse(&out)
    }

    pub fn as_str(&self) -> &str {
        &self.0
    }
}

impl fmt::Display for RelPath {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(&self.0)
    }
}

impl TryFrom<String> for RelPath {
    type Error = LocationError;
    fn try_from(s: String) -> Result<Self, Self::Error> {
        RelPath::parse(&s)
    }
}

impl From<RelPath> for String {
    fn from(p: RelPath) -> String {
        p.0
    }
}

/// JSON Schema form of a segment: any non-empty run without `/` except `.`
/// and `..` (no look-ahead, so every JSON Schema regex dialect accepts it).
const SEGMENT_PATTERN: &str = r"(?:[^/.][^/]*|\.[^/.][^/]*|\.\.[^/]+)";

impl schemars::JsonSchema for RelPath {
    fn schema_name() -> std::borrow::Cow<'static, str> {
        "RelPath".into()
    }

    fn json_schema(_: &mut schemars::SchemaGenerator) -> schemars::Schema {
        schemars::json_schema!({
            "description": "Path relative to the Target with `/` separators; no leading `/`, no empty, `.` or `..` segment.",
            "type": "string",
            "pattern": format!("^{SEGMENT_PATTERN}(?:/{SEGMENT_PATTERN})*$"),
        })
    }
}

/// An inclusive 1-based line range with `1 ≤ start ≤ end`.
#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Hash)]
pub struct LineRange {
    start: u32,
    end: u32,
}

impl LineRange {
    pub fn new(start: u32, end: u32) -> Result<Self, LocationError> {
        if start == 0 {
            return Err(LocationError::StartLineZero);
        }
        if end < start {
            return Err(LocationError::EndBeforeStart { start, end });
        }
        Ok(LineRange { start, end })
    }

    /// The range for a Finding that applies to a whole file or has no line.
    pub const fn whole_file() -> Self {
        LineRange { start: 1, end: 1 }
    }

    /// A single line.
    pub fn line(n: u32) -> Result<Self, LocationError> {
        LineRange::new(n, n)
    }

    pub const fn start(self) -> u32 {
        self.start
    }

    pub const fn end(self) -> u32 {
        self.end
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::path::PathBuf;

    #[test]
    fn parse_accepts_relative_slash_paths() {
        assert_eq!(RelPath::parse("src/a.rs").unwrap().as_str(), "src/a.rs");
        assert_eq!(RelPath::parse("a").unwrap().as_str(), "a");
        assert_eq!(RelPath::parse(".env").unwrap().as_str(), ".env");
    }

    #[test]
    fn parse_rejects_bad_paths() {
        assert_eq!(RelPath::parse(""), Err(LocationError::EmptyPath));
        assert!(matches!(
            RelPath::parse("/etc/passwd"),
            Err(LocationError::AbsolutePath(_))
        ));
        for bad in ["a//b", "a/", "./a", "a/./b", "../a", "a/../b", "a/.."] {
            assert!(
                matches!(RelPath::parse(bad), Err(LocationError::BadSegment(_))),
                "{bad}"
            );
        }
    }

    #[test]
    fn from_path_joins_with_slash() {
        let p: PathBuf = ["src", "config", "aws.ts"].iter().collect();
        assert_eq!(
            RelPath::from_path(&p).unwrap().as_str(),
            "src/config/aws.ts"
        );
        assert_eq!(
            RelPath::from_path(Path::new("./a/./b")).unwrap().as_str(),
            "a/b"
        );
        assert!(RelPath::from_path(Path::new("a/../b")).is_err());
        assert!(RelPath::from_path(Path::new("/abs")).is_err());
        assert_eq!(
            RelPath::from_path(Path::new(".")),
            Err(LocationError::EmptyPath)
        );
    }

    #[test]
    fn serde_validates() {
        let p = RelPath::parse("a/b").unwrap();
        assert_eq!(serde_json::to_string(&p).unwrap(), "\"a/b\"");
        assert_eq!(serde_json::from_str::<RelPath>("\"a/b\"").unwrap(), p);
        assert!(serde_json::from_str::<RelPath>("\"../x\"").is_err());
    }

    #[test]
    fn line_range_bounds() {
        assert_eq!(LineRange::whole_file(), LineRange::new(1, 1).unwrap());
        assert_eq!(LineRange::new(0, 3), Err(LocationError::StartLineZero));
        assert_eq!(
            LineRange::new(5, 4),
            Err(LocationError::EndBeforeStart { start: 5, end: 4 })
        );
        let r = LineRange::new(3, 7).unwrap();
        assert_eq!((r.start(), r.end()), (3, 7));
        assert_eq!(LineRange::line(9).unwrap().end(), 9);
    }
}
