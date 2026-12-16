//! The `.bellu-scan-ignore` Ignore_File (Requirement 5.5, 5.6, 5.10–5.12).
//!
//! Grammar, one entry per line:
//!
//! ```text
//! # comment                                   (also: empty lines)
//! path:<glob>        or a bare <glob>         -> path suppression
//! id:<64-hex stable_id>                       -> Stable_ID suppression
//! vuln:<ID> [expires=YYYY-MM-DD] reason=<text>
//! ```
//!
//! Lines may end in CRLF; whitespace around a line is ignored. `reason=`
//! takes the rest of the line, so a reason may contain spaces, `=` and `#`.
//! Globs use the Walker's dialect ([`bellu_scan_walker::IgnoreGlobs`]); `!`
//! negation is not supported and is rejected.

use std::fmt;
use std::path::{Path, PathBuf};

use bellu_scan_finding::is_stable_id;
use bellu_scan_walker::IgnoreGlobs;

use crate::date::IgnoreDate;

/// File name of the Ignore_File in the Target root.
pub const IGNORE_FILE_NAME: &str = ".bellu-scan-ignore";

/// What went wrong in an Ignore_File line.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum IgnoreErrorKind {
    /// The file exists but could not be read (or is not UTF-8).
    Io,
    /// `vuln:` entry without `reason=` or with an empty reason.
    MissingReason,
    /// `expires=` value that is not a valid `YYYY-MM-DD` date.
    InvalidDate,
    /// A path glob that does not compile or uses unsupported syntax.
    InvalidGlob,
    /// `id:` value that is not 64 lowercase hex characters.
    InvalidStableId,
    /// Unknown `<word>:` prefix, unknown `key=` field, or an empty value.
    InvalidEntry,
}

impl IgnoreErrorKind {
    pub const fn as_str(self) -> &'static str {
        match self {
            IgnoreErrorKind::Io => "cannot read ignore file",
            IgnoreErrorKind::MissingReason => "missing reason",
            IgnoreErrorKind::InvalidDate => "invalid expires date",
            IgnoreErrorKind::InvalidGlob => "invalid path glob",
            IgnoreErrorKind::InvalidStableId => "invalid stable id",
            IgnoreErrorKind::InvalidEntry => "invalid entry",
        }
    }
}

/// An error in the Ignore_File. The CLI prints it and exits with code 2
/// before any Engine runs (Requirement 5.12).
///
/// `Display` writes `<path>:<line>: <kind>: <message>`.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct IgnoreFileError {
    pub kind: IgnoreErrorKind,
    pub path: PathBuf,
    /// 1-based line; `None` only for [`IgnoreErrorKind::Io`].
    pub line: Option<usize>,
    pub message: String,
}

impl fmt::Display for IgnoreFileError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(f, "{}", self.path.display())?;
        if let Some(line) = self.line {
            write!(f, ":{line}")?;
        }
        write!(f, ": {}: {}", self.kind.as_str(), self.message)
    }
}

impl std::error::Error for IgnoreFileError {}

/// An entry value that cannot be written as one Ignore_File line.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct EntryError {
    pub kind: IgnoreErrorKind,
    pub message: String,
}

impl fmt::Display for EntryError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(f, "{}: {}", self.kind.as_str(), self.message)
    }
}

impl std::error::Error for EntryError {}

fn entry_err(kind: IgnoreErrorKind, message: impl Into<String>) -> EntryError {
    EntryError {
        kind,
        message: message.into(),
    }
}

/// A `vuln:` entry. Fields are private so every value prints as one line
/// that parses back to the same value.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct VulnIgnore {
    id: String,
    expires: Option<IgnoreDate>,
    reason: String,
}

impl VulnIgnore {
    /// `id` must be non-empty without whitespace or `=`; `reason` must be
    /// non-empty after trimming and contain no line break. The reason is
    /// stored trimmed.
    pub fn new(
        id: impl Into<String>,
        expires: Option<IgnoreDate>,
        reason: impl Into<String>,
    ) -> Result<Self, EntryError> {
        let id = id.into();
        if id.is_empty() || id.chars().any(|c| c.is_whitespace() || c == '=') {
            return Err(entry_err(
                IgnoreErrorKind::InvalidEntry,
                format!("vulnerability id {id:?} is empty or contains whitespace or `=`"),
            ));
        }
        let reason = reason.into();
        if reason.contains(['\n', '\r']) {
            return Err(entry_err(
                IgnoreErrorKind::InvalidEntry,
                "reason contains a line break",
            ));
        }
        let reason = reason.trim();
        if reason.is_empty() {
            return Err(entry_err(
                IgnoreErrorKind::MissingReason,
                format!("vuln:{id} needs `reason=<text>`"),
            ));
        }
        Ok(VulnIgnore {
            id,
            expires,
            reason: reason.to_owned(),
        })
    }

    /// Advisory ID or alias as written (e.g. `CVE-2024-1234`, `GHSA-...`).
    pub fn id(&self) -> &str {
        &self.id
    }

    pub fn expires(&self) -> Option<IgnoreDate> {
        self.expires
    }

    pub fn reason(&self) -> &str {
        &self.reason
    }

    /// True when the entry applies on `today` (UTC): no `expires`, or
    /// `expires >= today`. An entry that expires today still applies today
    /// (Requirement 5.10, 5.11).
    pub fn is_active(&self, today: IgnoreDate) -> bool {
        self.expires.is_none_or(|exp| exp >= today)
    }

    /// True when this entry names `id`. Advisory IDs compare ASCII
    /// case-insensitively (`ghsa-…` and `GHSA-…` are the same advisory).
    pub fn matches_id(&self, id: &str) -> bool {
        self.id.eq_ignore_ascii_case(id)
    }
}

/// One parsed Ignore_File line.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum IgnoreEntry {
    /// `path:<glob>` or a bare glob.
    Path(PathGlob),
    /// `id:<stable_id>`.
    StableId(StableIdEntry),
    /// `vuln:<ID> [expires=…] reason=…`.
    Vuln(VulnIgnore),
}

/// A validated path glob in the Walker's dialect.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct PathGlob(String);

impl PathGlob {
    /// Validates and stores the glob trimmed.
    pub fn new(glob: impl Into<String>) -> Result<Self, EntryError> {
        let glob = glob.into();
        let g = glob.trim();
        if g.contains(['\n', '\r']) {
            return Err(entry_err(
                IgnoreErrorKind::InvalidGlob,
                "glob contains a line break",
            ));
        }
        if g.is_empty() {
            return Err(entry_err(IgnoreErrorKind::InvalidGlob, "empty glob"));
        }
        if g.starts_with('!') {
            return Err(entry_err(
                IgnoreErrorKind::InvalidGlob,
                format!("{g:?}: `!` negation is not supported"),
            ));
        }
        check_backslashes(g)?;
        let compiled = IgnoreGlobs::new(&[g])
            .map_err(|e| entry_err(IgnoreErrorKind::InvalidGlob, e.to_string()))?;
        if compiled.is_empty() {
            return Err(entry_err(
                IgnoreErrorKind::InvalidGlob,
                format!("{g:?} matches nothing"),
            ));
        }
        Ok(PathGlob(g.to_owned()))
    }

    pub fn as_str(&self) -> &str {
        &self.0
    }
}

/// `\` escapes a glob metacharacter. Any other use is almost always a
/// Windows path separator, which would silently never match the `/` paths
/// findings carry, so it is rejected with a hint.
fn check_backslashes(g: &str) -> Result<(), EntryError> {
    let mut chars = g.chars();
    while let Some(c) = chars.next() {
        if c == '\\' {
            match chars.next() {
                Some('*' | '?' | '[' | ']' | '{' | '}' | ',' | '\\' | '!' | '#' | ' ') => {}
                _ => {
                    return Err(entry_err(
                        IgnoreErrorKind::InvalidGlob,
                        format!(
                            "{g:?}: `\\` only escapes glob characters; use `/` as the path separator"
                        ),
                    ));
                }
            }
        }
    }
    Ok(())
}

/// A validated Stable_ID (64 lowercase hex characters).
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct StableIdEntry(String);

impl StableIdEntry {
    pub fn new(id: impl Into<String>) -> Result<Self, EntryError> {
        let id = id.into();
        if !is_stable_id(&id) {
            return Err(entry_err(
                IgnoreErrorKind::InvalidStableId,
                format!("{id:?} is not 64 lowercase hex characters"),
            ));
        }
        Ok(StableIdEntry(id))
    }

    pub fn as_str(&self) -> &str {
        &self.0
    }
}

impl fmt::Display for IgnoreEntry {
    /// The canonical line. Bare globs print in `path:` form.
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            IgnoreEntry::Path(g) => write!(f, "path:{}", g.0),
            IgnoreEntry::StableId(id) => write!(f, "id:{}", id.0),
            IgnoreEntry::Vuln(v) => {
                write!(f, "vuln:{}", v.id)?;
                if let Some(exp) = v.expires {
                    write!(f, " expires={exp}")?;
                }
                write!(f, " reason={}", v.reason)
            }
        }
    }
}

/// Parses one non-comment line (already trimmed).
fn parse_line(line: &str) -> Result<IgnoreEntry, EntryError> {
    if let Some(rest) = line.strip_prefix("path:") {
        return PathGlob::new(rest).map(IgnoreEntry::Path);
    }
    if let Some(rest) = line.strip_prefix("id:") {
        return StableIdEntry::new(rest.trim()).map(IgnoreEntry::StableId);
    }
    if let Some(rest) = line.strip_prefix("vuln:") {
        return parse_vuln(rest).map(IgnoreEntry::Vuln);
    }
    // A `word:` prefix that is not one of ours is most likely a typo such as
    // `vulns:`; a glob never needs that shape.
    if let Some((head, _)) = line.split_once(':')
        && !head.is_empty()
        && head
            .chars()
            .all(|c| c.is_ascii_alphabetic() || c == '_' || c == '-')
    {
        return Err(entry_err(
            IgnoreErrorKind::InvalidEntry,
            format!("unknown entry type `{head}:`; expected `path:`, `id:` or `vuln:`"),
        ));
    }
    PathGlob::new(line).map(IgnoreEntry::Path)
}

fn parse_vuln(rest: &str) -> Result<VulnIgnore, EntryError> {
    let rest = rest.trim_start();
    let (id, mut rest) = rest.split_once(char::is_whitespace).unwrap_or((rest, ""));
    if id.is_empty() {
        return Err(entry_err(
            IgnoreErrorKind::InvalidEntry,
            "`vuln:` needs an advisory id",
        ));
    }
    if id.contains('=') {
        return Err(entry_err(
            IgnoreErrorKind::InvalidEntry,
            format!("vulnerability id {id:?} contains `=`"),
        ));
    }
    let mut expires = None;
    let mut reason = None;
    loop {
        rest = rest.trim_start();
        if rest.is_empty() {
            break;
        }
        if let Some(r) = rest.strip_prefix("reason=") {
            reason = Some(r);
            break;
        }
        let (field, tail) = rest.split_once(char::is_whitespace).unwrap_or((rest, ""));
        if let Some(value) = field.strip_prefix("expires=") {
            if expires.is_some() {
                return Err(entry_err(
                    IgnoreErrorKind::InvalidEntry,
                    "`expires=` given twice",
                ));
            }
            expires = Some(IgnoreDate::parse(value).ok_or_else(|| {
                entry_err(
                    IgnoreErrorKind::InvalidDate,
                    format!("{value:?} is not a valid YYYY-MM-DD date"),
                )
            })?);
            rest = tail;
        } else {
            return Err(entry_err(
                IgnoreErrorKind::InvalidEntry,
                format!(
                    "unknown field {field:?}; expected `expires=YYYY-MM-DD` then `reason=<text>`"
                ),
            ));
        }
    }
    let Some(reason) = reason.filter(|r| !r.trim().is_empty()) else {
        return Err(entry_err(
            IgnoreErrorKind::MissingReason,
            format!("vuln:{id} needs `reason=<text>`"),
        ));
    };
    VulnIgnore::new(id, expires, reason)
}

/// Parses Ignore_File text. `path` is only used in errors.
///
/// Accepts LF and CRLF line endings and a leading UTF-8 BOM. Duplicate
/// entries are kept in order (matching uses the first one that applies).
pub fn parse_ignore_entries(text: &str, path: &Path) -> Result<Vec<IgnoreEntry>, IgnoreFileError> {
    let text = text.strip_prefix('\u{feff}').unwrap_or(text);
    let mut entries = Vec::new();
    for (idx, raw) in text.split('\n').enumerate() {
        let line = raw.trim();
        if line.is_empty() || line.starts_with('#') {
            continue;
        }
        let entry = parse_line(line).map_err(|e| IgnoreFileError {
            kind: e.kind,
            path: path.to_path_buf(),
            line: Some(idx + 1),
            message: e.message,
        })?;
        entries.push(entry);
    }
    Ok(entries)
}

/// Writes entries one per line in canonical form, each ending in `\n`.
/// `parse_ignore_entries(&print_ignore_entries(e), p) == Ok(e)`.
pub fn print_ignore_entries(entries: &[IgnoreEntry]) -> String {
    let mut out = String::new();
    for e in entries {
        out.push_str(&e.to_string());
        out.push('\n');
    }
    out
}

/// A parsed Ignore_File with its path globs compiled for matching.
#[derive(Debug, Clone, Default)]
pub struct IgnoreFile {
    entries: Vec<IgnoreEntry>,
    globs: IgnoreGlobs,
}

impl PartialEq for IgnoreFile {
    fn eq(&self, other: &Self) -> bool {
        self.entries == other.entries
    }
}

impl IgnoreFile {
    pub fn parse(text: &str, path: &Path) -> Result<Self, IgnoreFileError> {
        let entries = parse_ignore_entries(text, path)?;
        Ok(IgnoreFile::from_entries(entries))
    }

    pub fn from_entries(entries: Vec<IgnoreEntry>) -> Self {
        let patterns: Vec<&str> = entries
            .iter()
            .filter_map(|e| match e {
                IgnoreEntry::Path(g) => Some(g.as_str()),
                _ => None,
            })
            .collect();
        // Each glob compiled on its own when its entry was built, so the set
        // compiles too; fall back to "no globs" rather than panic.
        let globs = IgnoreGlobs::new(&patterns).unwrap_or_default();
        IgnoreFile { entries, globs }
    }

    pub fn entries(&self) -> &[IgnoreEntry] {
        &self.entries
    }

    pub fn print(&self) -> String {
        print_ignore_entries(&self.entries)
    }

    /// True when a Target-relative `/` path matches a path glob. A file also
    /// matches when one of its parent directories matches, the same way the
    /// Walker prunes that directory.
    pub fn matches_path(&self, rel: &str) -> bool {
        if self.globs.is_empty() {
            return false;
        }
        if self.globs.matches_file(rel) {
            return true;
        }
        let mut end = rel.len();
        while let Some(i) = rel[..end].rfind('/') {
            if self.globs.matches_dir(&rel[..i]) {
                return true;
            }
            end = i;
        }
        false
    }

    /// True when a `id:` entry lists this Stable_ID.
    pub fn has_stable_id(&self, stable_id: &str) -> bool {
        self.entries
            .iter()
            .any(|e| matches!(e, IgnoreEntry::StableId(s) if s.0 == stable_id))
    }

    /// `vuln:` entries naming any of `ids`, in file order.
    pub fn vuln_entries_for<'a>(
        &'a self,
        ids: &'a [&'a str],
    ) -> impl Iterator<Item = &'a VulnIgnore> + 'a {
        self.entries.iter().filter_map(move |e| match e {
            IgnoreEntry::Vuln(v) if ids.iter().any(|id| v.matches_id(id)) => Some(v),
            _ => None,
        })
    }
}

/// Reads `<target_root>/.bellu-scan-ignore`. `Ok(None)` when it does not exist.
pub fn load_ignore_file(target_root: &Path) -> Result<Option<IgnoreFile>, IgnoreFileError> {
    let path = target_root.join(IGNORE_FILE_NAME);
    match std::fs::read_to_string(&path) {
        Ok(text) => IgnoreFile::parse(&text, &path).map(Some),
        Err(e) if e.kind() == std::io::ErrorKind::NotFound => Ok(None),
        Err(e) => Err(IgnoreFileError {
            kind: IgnoreErrorKind::Io,
            path,
            line: None,
            message: e.to_string(),
        }),
    }
}
