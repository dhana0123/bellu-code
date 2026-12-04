//! Standalone-boundary check for `bellu-scan/` (Requirement 42.2, 42.3).
//!
//! [`check`] walks a root folder and reports every reference that resolves
//! outside it:
//!
//! - Cargo manifests (`Cargo.toml`) and Cargo config files
//!   (`.cargo/config.toml`, `.cargo/config`): any string value whose `..`
//!   segments climb above the root, and absolute paths in path-like keys
//!   (`path`, `build`, `workspace`, `members`, `readme`, ...).
//! - Rust sources (`*.rs`): `include_str!`, `include_bytes!` and `include!`
//!   paths that leave the root or are absolute (including the
//!   `concat!(env!("CARGO_MANIFEST_DIR"), "...")` form), and any other string
//!   literal whose `..` segments climb above the root, resolved both from the
//!   file's folder and from the crate folder (the working directory of build
//!   scripts and tests).
//! - Build scripts (`build.rs`): additionally, absolute path literals and
//!   `cargo:` directives whose path value leaves the root.
//! - Symbolic links whose target resolves outside the root.
//!
//! Folders that hold data rather than code are not scanned: any folder named
//! `target`, `.git` or `testdata`, plus `bench/fixtures`, `fuzz/corpus` and
//! `fuzz/artifacts`. Scanner test corpora (lockfiles with path dependencies,
//! path traversal samples) belong there.
//!
//! A plain string literal that is test data, not a path bellu-scan reads (for
//! example a path traversal sample in a unit test), can be allowed with a
//! comment containing `boundary-check: allow` on the same line. The marker
//! does not apply to `include_*!` macros, build scripts or manifests.

use std::collections::HashSet;
use std::fmt;
use std::fs;
use std::io;
use std::path::{Path, PathBuf};

/// Comment marker that allows a plain string literal on the same line.
pub const ALLOW_MARKER: &str = "boundary-check: allow";

/// Folder names that are never scanned, wherever they appear.
const SKIP_DIR_NAMES: &[&str] = &["target", ".git", "testdata"];

/// Folders (relative to the root, `/`-separated) that are never scanned.
const SKIP_DIR_PATHS: &[&str] = &["bench/fixtures", "fuzz/corpus", "fuzz/artifacts"];

/// Manifest keys whose values are file system paths.
const PATH_KEYS: &[&str] = &[
    "path",
    "paths",
    "build",
    "workspace",
    "members",
    "default-members",
    "exclude",
    "include",
    "readme",
    "license-file",
    "target-dir",
];

/// One reference that leaves the root. Sorts by file, then line.
#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord)]
pub struct Violation {
    /// File path relative to the root, `/`-separated.
    pub file: String,
    /// 1-based line number (0 for symbolic links).
    pub line: usize,
    /// The offending path as written.
    pub path: String,
    /// Why the path is rejected.
    pub reason: String,
}

impl fmt::Display for Violation {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(f, "{}:{}: ", self.file, self.line)?;
        write!(f, "{}: {:?}", self.reason, self.path)
    }
}

/// Result of a [`check`] run.
#[derive(Debug, Default)]
pub struct Report {
    /// Every reference outside the root, sorted by file and line.
    pub violations: Vec<Violation>,
    /// Number of Cargo manifests and Cargo config files scanned.
    pub manifests: usize,
    /// Number of Rust source files scanned.
    pub rust_files: usize,
}

/// Scan `root` and return every reference that leaves it.
pub fn check(root: &Path) -> io::Result<Report> {
    let root = fs::canonicalize(root)?;
    let mut report = Report::default();
    walk(&root, &root, &mut Vec::new(), &mut report)?;
    report.violations.sort();
    Ok(report)
}

fn walk(root: &Path, dir: &Path, rel: &mut Vec<String>, report: &mut Report) -> io::Result<()> {
    let mut entries: Vec<_> = fs::read_dir(dir)?.collect::<Result<_, _>>()?;
    entries.sort_by_key(|e| e.file_name());
    for entry in entries {
        let name = entry.file_name().to_string_lossy().into_owned();
        let path = entry.path();
        let file_type = entry.file_type()?;
        rel.push(name.clone());
        let rel_str = rel.join("/");
        if file_type.is_symlink() {
            let target = fs::canonicalize(&path).ok();
            if target.is_some_and(|t| !t.starts_with(root)) {
                let link = fs::read_link(&path).unwrap_or_default();
                report.violations.push(Violation {
                    file: rel_str,
                    line: 0,
                    path: link.to_string_lossy().into_owned(),
                    reason: "symbolic link points outside the root".into(),
                });
            }
        } else if file_type.is_dir() {
            let skip = SKIP_DIR_NAMES.contains(&name.as_str())
                || SKIP_DIR_PATHS.contains(&rel_str.as_str());
            if !skip {
                walk(root, &path, rel, report)?;
            }
        } else if file_type.is_file() {
            let parent = &rel[..rel.len() - 1];
            let in_cargo_dir = parent.last().map(String::as_str) == Some(".cargo");
            if name == "Cargo.toml" {
                report.manifests += 1;
                let text = read_text(&path)?;
                check_manifest(&rel_str, parent, &text, &mut report.violations);
            } else if in_cargo_dir && (name == "config.toml" || name == "config") {
                report.manifests += 1;
                let text = read_text(&path)?;
                // Paths in Cargo config are relative to the folder holding `.cargo/`.
                let base = &parent[..parent.len() - 1];
                check_manifest(&rel_str, base, &text, &mut report.violations);
            } else if name.ends_with(".rs") {
                report.rust_files += 1;
                let text = read_text(&path)?;
                let krate = crate_dir(root, parent);
                check_rust(&rel_str, parent, &krate, &text, &mut report.violations);
            }
        }
        rel.pop();
    }
    Ok(())
}

fn read_text(path: &Path) -> io::Result<String> {
    let bytes = fs::read(path)?;
    Ok(String::from_utf8_lossy(&bytes).into_owned())
}

/// Nearest folder at or above `dir` (relative to the root) that holds a
/// `Cargo.toml`; the root itself if none does.
fn crate_dir(root: &Path, dir: &[String]) -> Vec<String> {
    for len in (0..=dir.len()).rev() {
        let mut p = PathBuf::from(root);
        p.extend(&dir[..len]);
        if p.join("Cargo.toml").is_file() {
            return dir[..len].to_vec();
        }
    }
    Vec::new()
}

/// True when `literal` contains a `..` path segment.
pub fn has_parent_segment(literal: &str) -> bool {
    literal.split(['/', '\\']).any(|s| s == "..")
}

/// True when resolving `literal` from `base` (folder components relative to
/// the root) climbs above the root.
pub fn escapes(base: &[String], literal: &str) -> bool {
    let mut depth = base.len();
    for seg in literal.split(['/', '\\']) {
        match seg {
            "" | "." => {}
            ".." => {
                if depth == 0 {
                    return true;
                }
                depth -= 1;
            }
            _ => depth += 1,
        }
    }
    false
}

/// True for Unix, home-relative, UNC and Windows drive absolute paths.
pub fn is_absolute(literal: &str) -> bool {
    if literal.starts_with(['/', '\\']) || literal.starts_with("~/") {
        return true;
    }
    let b = literal.as_bytes();
    let drive = b.len() >= 3 && b[0].is_ascii_alphabetic() && b[1] == b':';
    drive && (b[2] == b'\\' || b[2] == b'/')
}

// ---------------------------------------------------------------------------
// Cargo manifests
// ---------------------------------------------------------------------------

/// Check one manifest. `base` is the folder that relative paths resolve from.
pub fn check_manifest(file: &str, base: &[String], text: &str, out: &mut Vec<Violation>) {
    let chars: Vec<char> = text.chars().collect();
    let mut i = 0;
    let mut line = 1;
    let mut word = String::new();
    let mut last_atom: Option<String> = None;
    let mut key = String::new();

    while i < chars.len() {
        let c = chars[i];
        match c {
            '\n' => {
                flush(&mut word, &mut last_atom);
                line += 1;
                i += 1;
            }
            '#' => {
                flush(&mut word, &mut last_atom);
                while i < chars.len() && chars[i] != '\n' {
                    i += 1;
                }
            }
            '"' | '\'' => {
                flush(&mut word, &mut last_atom);
                let start_line = line;
                let triple = i + 2 < chars.len() && chars[i + 1] == c && chars[i + 2] == c;
                let (value, next, lines) = read_toml_string(&chars, i, c, triple);
                i = next;
                line += lines;
                // A string directly followed by `=` or `.` is a key.
                let mut j = i;
                while j < chars.len() && (chars[j] == ' ' || chars[j] == '\t') {
                    j += 1;
                }
                if j < chars.len() && (chars[j] == '=' || chars[j] == '.') {
                    last_atom = Some(value);
                    continue;
                }
                let path_key = PATH_KEYS.contains(&key.as_str());
                if has_parent_segment(&value) && escapes(base, &value) {
                    out.push(Violation {
                        file: file.into(),
                        line: start_line,
                        path: value,
                        reason: format!("manifest value `{key}` resolves outside the root"),
                    });
                } else if path_key && is_absolute(&value) {
                    out.push(Violation {
                        file: file.into(),
                        line: start_line,
                        path: value,
                        reason: format!("manifest key `{key}` uses an absolute path"),
                    });
                }
                last_atom = None;
            }
            '=' => {
                flush(&mut word, &mut last_atom);
                if let Some(k) = last_atom.take() {
                    key = k;
                }
                i += 1;
            }
            c if c.is_ascii_alphanumeric() || c == '_' || c == '-' => {
                word.push(c);
                i += 1;
            }
            _ => {
                // `.` in dotted keys keeps the last part as the key.
                flush(&mut word, &mut last_atom);
                if c != '.' && c != ' ' && c != '\t' && c != '\r' {
                    last_atom = None;
                }
                i += 1;
            }
        }
    }
}

/// Move a finished bare word into `last`.
fn flush(word: &mut String, last: &mut Option<String>) {
    if !word.is_empty() {
        *last = Some(std::mem::take(word));
    }
}

/// Read a TOML string starting at `start` (the opening quote). Returns the
/// value, the index after the closing quote, and the number of newlines.
fn read_toml_string(chars: &[char], start: usize, q: char, triple: bool) -> (String, usize, usize) {
    let literal = q == '\'';
    let mut i = start + if triple { 3 } else { 1 };
    let mut value = String::new();
    let mut lines = 0;
    while i < chars.len() {
        let c = chars[i];
        if triple {
            if c == q && i + 2 < chars.len() && chars[i + 1] == q && chars[i + 2] == q {
                return (value, i + 3, lines);
            }
        } else if c == q || c == '\n' {
            return (value, if c == q { i + 1 } else { i }, lines);
        }
        if c == '\n' {
            lines += 1;
        }
        if c == '\\' && !literal && i + 1 < chars.len() {
            value.push(unescape(chars[i + 1]));
            i += 2;
            continue;
        }
        value.push(c);
        i += 1;
    }
    (value, i, lines)
}

fn unescape(c: char) -> char {
    match c {
        'n' => '\n',
        't' => '\t',
        'r' => '\r',
        '0' => '\0',
        other => other,
    }
}

// ---------------------------------------------------------------------------
// Rust sources
// ---------------------------------------------------------------------------

#[derive(Debug, Clone, PartialEq, Eq)]
enum Tok {
    Ident(String),
    Str(String),
    Punct(char),
}

/// A token and its 1-based line.
type Token = (Tok, usize);

struct Lexed {
    tokens: Vec<Token>,
    allowed_lines: HashSet<usize>,
}

/// Small Rust lexer: identifiers, string literals (normal, byte, C, raw) and
/// punctuation. Comments are dropped; lines whose comment holds
/// [`ALLOW_MARKER`] are recorded. Char literals and lifetimes are skipped.
fn lex(text: &str) -> Lexed {
    let chars: Vec<char> = text.chars().collect();
    let n = chars.len();
    let mut tokens = Vec::new();
    let mut allowed_lines = HashSet::new();
    let mut i = 0;
    let mut line = 1;

    while i < n {
        let c = chars[i];
        if c == '\n' {
            line += 1;
            i += 1;
        } else if c.is_whitespace() {
            i += 1;
        } else if c == '/' && i + 1 < n && chars[i + 1] == '/' {
            let start = i;
            while i < n && chars[i] != '\n' {
                i += 1;
            }
            let comment: String = chars[start..i].iter().collect();
            if comment.contains(ALLOW_MARKER) {
                allowed_lines.insert(line);
            }
        } else if c == '/' && i + 1 < n && chars[i + 1] == '*' {
            let mut depth = 0;
            let start = i;
            let start_line = line;
            while i < n {
                if chars[i] == '/' && i + 1 < n && chars[i + 1] == '*' {
                    depth += 1;
                    i += 2;
                } else if chars[i] == '*' && i + 1 < n && chars[i + 1] == '/' {
                    depth -= 1;
                    i += 2;
                    if depth == 0 {
                        break;
                    }
                } else {
                    if chars[i] == '\n' {
                        line += 1;
                    }
                    i += 1;
                }
            }
            let comment: String = chars[start..i].iter().collect();
            if comment.contains(ALLOW_MARKER) {
                allowed_lines.insert(start_line);
            }
        } else if c == '"' {
            let (value, next, lines) = read_rust_string(&chars, i + 1);
            tokens.push((Tok::Str(value), line));
            i = next;
            line += lines;
        } else if c == '\'' {
            // Char literal or lifetime.
            if i + 1 < n && chars[i + 1] == '\\' {
                i += 2;
                while i < n && chars[i] != '\'' && chars[i] != '\n' {
                    i += 1;
                }
                i += 1;
            } else if i + 2 < n && chars[i + 2] == '\'' {
                if chars[i + 1] == '\n' {
                    line += 1;
                }
                i += 3;
            } else {
                i += 1;
            }
        } else if c.is_alphabetic() || c == '_' {
            let start = i;
            while i < n && (chars[i].is_alphanumeric() || chars[i] == '_') {
                i += 1;
            }
            let ident: String = chars[start..i].iter().collect();
            match ident.as_str() {
                "r" | "br" | "cr" if i < n && (chars[i] == '"' || chars[i] == '#') => {
                    let mut j = i;
                    while j < n && chars[j] == '#' {
                        j += 1;
                    }
                    if j < n && chars[j] == '"' {
                        let hashes = j - i;
                        let (value, next, lines) = read_raw_string(&chars, j + 1, hashes);
                        tokens.push((Tok::Str(value), line));
                        i = next;
                        line += lines;
                    } else {
                        // Raw identifier such as `r#type`.
                        tokens.push((Tok::Ident(ident), line));
                    }
                }
                "b" | "c" if i < n && chars[i] == '"' => {
                    let (value, next, lines) = read_rust_string(&chars, i + 1);
                    tokens.push((Tok::Str(value), line));
                    i = next;
                    line += lines;
                }
                _ => tokens.push((Tok::Ident(ident), line)),
            }
        } else if c.is_ascii_digit() {
            while i < n && (chars[i].is_alphanumeric() || chars[i] == '_') {
                i += 1;
            }
        } else {
            tokens.push((Tok::Punct(c), line));
            i += 1;
        }
    }
    Lexed {
        tokens,
        allowed_lines,
    }
}

/// Read a normal string body starting after the opening quote.
fn read_rust_string(chars: &[char], mut i: usize) -> (String, usize, usize) {
    let mut value = String::new();
    let mut lines = 0;
    while i < chars.len() {
        let c = chars[i];
        if c == '"' {
            return (value, i + 1, lines);
        }
        if c == '\n' {
            lines += 1;
        }
        if c == '\\' && i + 1 < chars.len() {
            let e = chars[i + 1];
            if e == '\n' {
                // Line continuation: skip the newline and leading whitespace.
                lines += 1;
                i += 2;
                while i < chars.len() && chars[i].is_whitespace() {
                    if chars[i] == '\n' {
                        lines += 1;
                    }
                    i += 1;
                }
                continue;
            }
            value.push(unescape(e));
            i += 2;
            continue;
        }
        value.push(c);
        i += 1;
    }
    (value, i, lines)
}

/// Read a raw string body starting after the opening quote.
fn read_raw_string(chars: &[char], mut i: usize, hashes: usize) -> (String, usize, usize) {
    let mut value = String::new();
    let mut lines = 0;
    while i < chars.len() {
        if chars[i] == '"' && closes_raw(&chars[i + 1..], hashes) {
            return (value, i + 1 + hashes, lines);
        }
        if chars[i] == '\n' {
            lines += 1;
        }
        value.push(chars[i]);
        i += 1;
    }
    (value, i, lines)
}

/// True when `rest` starts with `hashes` `#` characters.
fn closes_raw(rest: &[char], hashes: usize) -> bool {
    rest.len() >= hashes && rest[..hashes].iter().all(|&c| c == '#')
}

const INCLUDE_MACROS: &[&str] = &["include_str", "include_bytes", "include"];

/// Name of the include macro invoked at token `i`, if any.
fn include_macro(tokens: &[Token], i: usize) -> Option<&str> {
    let name = match &tokens.get(i)?.0 {
        Tok::Ident(name) if INCLUDE_MACROS.contains(&name.as_str()) => name,
        _ => return None,
    };
    let bang = tokens.get(i + 1)?.0 == Tok::Punct('!');
    let open = matches!(tokens.get(i + 2)?.0, Tok::Punct('(' | '[' | '{'));
    (bang && open).then_some(name.as_str())
}

/// Check one Rust source file. `dir` is the file's folder and `krate` the
/// crate folder, both relative to the root.
fn check_rust(file: &str, dir: &[String], krate: &[String], text: &str, out: &mut Vec<Violation>) {
    let lexed = lex(text);
    let tokens = &lexed.tokens;
    let is_build_script = file == "build.rs" || file.ends_with("/build.rs");
    let mut handled = vec![false; tokens.len()];

    let mut push = |line: usize, path: &str, reason: String| {
        out.push(Violation {
            file: file.into(),
            line,
            path: path.into(),
            reason,
        });
    };

    // Pass 1: include macros.
    let mut i = 0;
    while i < tokens.len() {
        let Some(name) = include_macro(tokens, i) else {
            i += 1;
            continue;
        };
        let end = matching_close(tokens, i + 2);
        let mut from_manifest_dir = false;
        let mut from_out_dir = false;
        let mut path = String::new();
        for (k, (tok, _)) in tokens.iter().enumerate().take(end).skip(i + 3) {
            if let Tok::Str(s) = tok {
                handled[k] = true;
                if is_env_arg(tokens, k) {
                    match s.as_str() {
                        "CARGO_MANIFEST_DIR" => from_manifest_dir = true,
                        "OUT_DIR" => from_out_dir = true,
                        _ => {}
                    }
                } else {
                    path.push_str(s);
                }
            }
        }
        let line = tokens[i].1;
        let outside = format!("{name}! path resolves outside the root");
        if from_out_dir {
            // Generated file under the build folder.
        } else if from_manifest_dir {
            let rel = path.trim_start_matches(['/', '\\']);
            if escapes(krate, rel) {
                push(line, &path, outside);
            }
        } else if is_absolute(&path) {
            push(line, &path, format!("{name}! uses an absolute path"));
        } else if escapes(dir, &path) {
            push(line, &path, outside);
        }
        i = end.max(i + 1);
    }

    // Pass 2: every other string literal.
    for (k, (tok, line)) in tokens.iter().enumerate() {
        let s = match tok {
            Tok::Str(s) if !handled[k] => s,
            _ => continue,
        };
        if !is_build_script && lexed.allowed_lines.contains(line) {
            continue;
        }
        if let Some(reason) = literal_reason(s, is_build_script, dir, krate) {
            push(*line, s, reason.to_string());
        }
    }
}

/// Why a plain string literal in a Rust file leaves the root, if it does.
fn literal_reason(
    s: &str,
    build_script: bool,
    dir: &[String],
    krate: &[String],
) -> Option<&'static str> {
    if build_script {
        if let Some(value) = cargo_directive_path(s) {
            if is_absolute(value) {
                return Some("build script directive uses an absolute path");
            }
            if escapes(krate, value) {
                return Some("build script directive resolves outside the root");
            }
        } else if is_absolute(s) && s.len() > 1 {
            return Some("build script uses an absolute path");
        }
    }
    if !has_parent_segment(s) {
        None
    } else if escapes(krate, s) {
        Some("path literal resolves outside the root (from the crate folder)")
    } else if escapes(dir, s) {
        Some("path literal resolves outside the root (from the file's folder)")
    } else {
        None
    }
}

/// Path value of a `cargo:` / `cargo::` build script directive that takes a
/// path (`rerun-if-changed`, `rustc-link-search`).
fn cargo_directive_path(s: &str) -> Option<&str> {
    let rest = match s.strip_prefix("cargo::") {
        Some(rest) => rest,
        None => s.strip_prefix("cargo:")?,
    };
    let (key, value) = rest.split_once('=')?;
    match key {
        "rerun-if-changed" => Some(value),
        "rustc-link-search" => Some(value.split_once('=').map_or(value, |(_, v)| v)),
        _ => None,
    }
}

/// True when the string at `k` is the argument of `env!(...)` or
/// `option_env!(...)`.
fn is_env_arg(tokens: &[Token], k: usize) -> bool {
    k >= 3
        && tokens[k - 1].0 == Tok::Punct('(')
        && tokens[k - 2].0 == Tok::Punct('!')
        && is_ident(&tokens[k - 3].0, &["env", "option_env"])
}

fn is_ident(tok: &Tok, names: &[&str]) -> bool {
    matches!(tok, Tok::Ident(n) if names.contains(&n.as_str()))
}

/// Index of the delimiter closing the one at `open`.
fn matching_close(tokens: &[Token], open: usize) -> usize {
    let mut depth = 0usize;
    for (k, (tok, _)) in tokens.iter().enumerate().skip(open) {
        match tok {
            Tok::Punct('(' | '[' | '{') => depth += 1,
            Tok::Punct(')' | ']' | '}') => {
                depth -= 1;
                if depth == 0 {
                    return k;
                }
            }
            _ => {}
        }
    }
    tokens.len()
}

#[cfg(test)]
mod tests {
    use super::*;

    fn base(parts: &[&str]) -> Vec<String> {
        parts.iter().map(|s| s.to_string()).collect()
    }

    /// `n` parent segments joined by `sep`. Built at run time so this file
    /// holds no escaping literal of its own.
    fn up(n: usize, sep: &str) -> String {
        vec![".."; n].join(sep)
    }

    fn strings(text: &str) -> Vec<String> {
        lex(text)
            .tokens
            .into_iter()
            .filter_map(|(t, _)| match t {
                Tok::Str(s) => Some(s),
                _ => None,
            })
            .collect()
    }

    #[test]
    fn escapes_counts_depth_from_base() {
        let b = base(&["crates", "a"]);
        assert!(!escapes(&b, &up(1, "/")));
        assert!(!escapes(&b, &up(2, "/")));
        assert!(escapes(&b, &up(3, "/")));
        assert!(!escapes(&b, &format!("x/{}/y", up(3, "/"))));
        assert!(escapes(&b, &format!("x/{}/y", up(4, "/"))));
        assert!(escapes(&b, &format!("{}\\y", up(3, "\\"))));
        assert!(!escapes(&[], "a/./b"));
        assert!(escapes(&[], ".."));
    }

    #[test]
    fn absolute_paths_are_recognised() {
        for p in ["/etc/hosts", "\\\\server\\share", "~/x", "C:\\x", "d:/x"] {
            assert!(is_absolute(p), "{p}");
        }
        for p in ["a/b", "./a", "..", "", "c:"] {
            assert!(!is_absolute(p), "{p}");
        }
    }

    #[test]
    fn lexer_reads_all_string_forms_and_skips_comments_chars_lifetimes() {
        let src = "fn f<'a>(x: &'a str) { let c = '\"'; let d = '\\''; \
                   let s = \"one\"; let r = r#\"two \"quoted\"\"#; \
                   let b = b\"three\"; let rr = br\"four\"; // \"comment\"\n \
                   /* \"block\" /* nested */ */ let e = \"fi\\\"ve\"; }";
        assert_eq!(
            strings(src),
            ["one", "two \"quoted\"", "three", "four", "fi\"ve"]
        );
    }

    #[test]
    fn lexer_tracks_lines_and_allow_marker() {
        let src = "let a = 1;\nlet p = \"x\"; // boundary-check: allow\n";
        let lexed = lex(src);
        assert!(lexed.allowed_lines.contains(&2));
        assert!(lexed.tokens.contains(&(Tok::Str("x".into()), 2)));
    }

    #[test]
    fn raw_identifiers_are_not_strings() {
        assert!(strings("let r#type = 1; let r = 2;").is_empty());
    }

    #[test]
    fn manifest_keys_are_tracked_through_inline_tables_and_arrays() {
        let text = "[dependencies]\n\
                    a = { version = \"1\", path = \"/abs/a\" }\n\
                    [workspace]\n\
                    members = [\n  \"crates/*\",\n  \"/abs/m\",\n]\n\
                    [package]\n\
                    description = \"/not/a/path\"\n";
        let mut out = Vec::new();
        check_manifest("Cargo.toml", &[], text, &mut out);
        let lines: Vec<usize> = out.iter().map(|v| v.line).collect();
        assert_eq!(lines, [2, 6]);
        assert!(out[0].reason.contains("`path`"));
        assert!(out[1].reason.contains("`members`"));
    }

    #[test]
    fn cargo_directives_expose_path_values() {
        assert_eq!(
            cargo_directive_path("cargo:rerun-if-changed=src/x"),
            Some("src/x")
        );
        assert_eq!(
            cargo_directive_path("cargo::rustc-link-search=native=/usr/lib"),
            Some("/usr/lib")
        );
        assert_eq!(cargo_directive_path("cargo:rustc-cfg=foo"), None);
        assert_eq!(cargo_directive_path("plain"), None);
    }
}
