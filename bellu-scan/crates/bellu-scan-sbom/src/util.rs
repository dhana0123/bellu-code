//! Helpers shared by the parsers.
use std::fs;
use std::io::Read;
use std::path::{Component, Path, PathBuf};

use serde_json::Value;

use crate::model::ParseCtx;

/// Parses JSON. On failure, tries to salvage the part before a truncation
/// point: the text is cut at the end of the last complete value and the open
/// brackets are closed. Returns the value and the original error message.
pub fn parse_json_lenient(text: &str) -> Result<(Value, Option<String>), String> {
    match serde_json::from_str::<Value>(text) {
        Ok(v) => Ok((v, None)),
        Err(e) => {
            let msg = e.to_string();
            match repair_truncated_json(text).and_then(|t| serde_json::from_str::<Value>(&t).ok()) {
                Some(v) => Ok((v, Some(msg))),
                None => Err(msg),
            }
        }
    }
}

/// Closes a truncated JSON document. Tries the end of the text first, then
/// the last comma outside a string.
fn repair_truncated_json(text: &str) -> Option<String> {
    let mut stack: Vec<char> = Vec::new();
    let mut in_str = false;
    let mut esc = false;
    // (byte offset of a comma, stack at that point)
    let mut last_comma: Option<(usize, Vec<char>)> = None;
    for (i, c) in text.char_indices() {
        if in_str {
            if esc {
                esc = false;
            } else if c == '\\' {
                esc = true;
            } else if c == '"' {
                in_str = false;
            }
            continue;
        }
        match c {
            '"' => in_str = true,
            '{' => stack.push('}'),
            '[' => stack.push(']'),
            '}' | ']' => {
                stack.pop();
            }
            ',' => last_comma = Some((i, stack.clone())),
            _ => {}
        }
    }
    let close = |base: &str, st: &[char]| {
        let mut s = base.to_owned();
        for c in st.iter().rev() {
            s.push(*c);
        }
        s
    };
    if !in_str {
        let candidate = close(text.trim_end().trim_end_matches(','), &stack);
        if serde_json::from_str::<Value>(&candidate).is_ok() {
            return Some(candidate);
        }
    }
    let (at, st) = last_comma?;
    Some(close(&text[..at], &st))
}

/// Parses TOML. A truncated file loses its last lines until the rest parses.
pub fn parse_toml_lenient(text: &str) -> Result<(toml::Table, Option<String>), String> {
    match toml::from_str::<toml::Table>(text) {
        Ok(t) => Ok((t, None)),
        Err(e) => {
            let msg = e.message().to_owned();
            let lines: Vec<&str> = text.lines().collect();
            let mut end = lines.len();
            for _ in 0..256 {
                if end == 0 {
                    break;
                }
                end -= 1;
                if let Ok(t) = toml::from_str::<toml::Table>(&lines[..end].join("\n")) {
                    return Ok((t, Some(msg)));
                }
            }
            Err(msg)
        }
    }
}

/// Removes `//` and `/* */` comments and trailing commas (JSONC), leaving
/// string contents alone.
pub fn strip_jsonc(text: &str) -> String {
    let b = text.as_bytes();
    let mut out: Vec<u8> = Vec::with_capacity(b.len());
    let mut i = 0;
    let mut in_str = false;
    while i < b.len() {
        let c = b[i];
        if in_str {
            out.push(c);
            if c == b'\\' && i + 1 < b.len() {
                out.push(b[i + 1]);
                i += 1;
            } else if c == b'"' {
                in_str = false;
            }
            i += 1;
            continue;
        }
        match c {
            b'"' => {
                in_str = true;
                out.push(c);
                i += 1;
            }
            b'/' if b.get(i + 1) == Some(&b'/') => {
                while i < b.len() && b[i] != b'\n' {
                    i += 1;
                }
            }
            b'/' if b.get(i + 1) == Some(&b'*') => {
                i += 2;
                while i + 1 < b.len() && !(b[i] == b'*' && b[i + 1] == b'/') {
                    i += 1;
                }
                i += 2;
            }
            b',' => {
                // Trailing comma: next significant byte closes a container.
                let mut j = i + 1;
                while j < b.len() && b[j].is_ascii_whitespace() {
                    j += 1;
                }
                if !matches!(b.get(j), Some(b'}' | b']')) {
                    out.push(c);
                }
                i += 1;
            }
            _ => {
                out.push(c);
                i += 1;
            }
        }
    }
    String::from_utf8(out).unwrap_or_default()
}

/// Lexically normalizes a `/` path relative to the Target. Returns `None`
/// when it leaves the Target (`..` above the root) or is absolute.
pub fn normalize_rel(path: &str) -> Option<String> {
    let mut parts: Vec<&str> = Vec::new();
    for seg in path.split(['/', '\\']) {
        match seg {
            "" | "." => {}
            ".." => {
                parts.pop()?;
            }
            s => parts.push(s),
        }
    }
    if path.starts_with('/') || path.starts_with('\\') || path.as_bytes().get(1) == Some(&b':') {
        return None;
    }
    Some(parts.join("/"))
}

/// The directory part of a `/` path (`""` for a top-level file).
pub fn dir_of(path: &str) -> &str {
    path.rsplit_once('/').map_or("", |(d, _)| d)
}

/// The file name of a `/` path.
pub fn base_of(path: &str) -> &str {
    path.rsplit_once('/').map_or(path, |(_, b)| b)
}

/// Joins a directory and a name with `/`.
pub fn join_rel(dir: &str, name: &str) -> String {
    if dir.is_empty() {
        name.to_owned()
    } else {
        format!("{dir}/{name}")
    }
}

/// Reads a file below the Target root. `Ok(None)` means: no root, missing,
/// or not a regular file. Fails when the path escapes the Target or the file
/// exceeds the size limit.
pub fn read_in_target(ctx: &ParseCtx<'_>, rel: &str) -> Result<Option<Vec<u8>>, String> {
    let Some(root) = ctx.root else {
        return Ok(None);
    };
    let Some(norm) = normalize_rel(rel) else {
        return Err(format!("path {rel:?} escapes the target"));
    };
    let mut full = PathBuf::from(root);
    for c in Path::new(&norm).components() {
        if let Component::Normal(s) = c {
            full.push(s);
        }
    }
    let Ok(meta) = fs::metadata(&full) else {
        return Ok(None);
    };
    if !meta.is_file() {
        return Ok(None);
    }
    // A symlink that leads outside the Target is not followed.
    if let (Ok(canon), Ok(canon_root)) = (full.canonicalize(), root.canonicalize())
        && !canon.starts_with(&canon_root)
    {
        return Err(format!("path {rel:?} escapes the target"));
    }
    if meta.len() > ctx.max_file_size {
        return Err(format!("file {rel:?} is larger than the size limit"));
    }
    let mut buf = Vec::new();
    let f = fs::File::open(&full).map_err(|e| e.to_string())?;
    f.take(ctx.max_file_size.saturating_add(1))
        .read_to_end(&mut buf)
        .map_err(|e| e.to_string())?;
    Ok(Some(buf))
}

/// A version that names one release: digits with dots, an optional
/// pre-release and build part, optional `v` prefix when allowed.
pub fn is_exact_version(v: &str) -> bool {
    let v = v.strip_prefix('v').unwrap_or(v);
    let mut chars = v.chars();
    match chars.next() {
        Some(c) if c.is_ascii_digit() => {}
        _ => return false,
    }
    v.chars()
        .all(|c| c.is_ascii_alphanumeric() || matches!(c, '.' | '-' | '+' | '_' | '!'))
}

/// Strips a UTF-8 BOM.
pub fn text_of(content: &[u8]) -> String {
    let s = String::from_utf8_lossy(content);
    s.strip_prefix('\u{feff}').unwrap_or(&s).to_owned()
}

/// Splits text into blocks that start at a line equal to `header`. The text
/// before the first header is returned as the first element (possibly empty).
pub fn split_blocks<'a>(text: &'a str, header: &str) -> Vec<&'a str> {
    let mut starts: Vec<usize> = Vec::new();
    let mut off = 0;
    for line in text.split_inclusive('\n') {
        if line.trim_end() == header {
            starts.push(off);
        }
        off += line.len();
    }
    let mut out = Vec::new();
    let first = starts.first().copied().unwrap_or(text.len());
    out.push(&text[..first]);
    for (i, s) in starts.iter().enumerate() {
        let end = starts.get(i + 1).copied().unwrap_or(text.len());
        out.push(&text[*s..end]);
    }
    out
}

/// Number of leading spaces of a line.
pub fn indent_of(line: &str) -> usize {
    line.len() - line.trim_start_matches(' ').len()
}

/// Removes one pair of matching quotes. `None` when a quote is opened and not
/// closed (a line cut in the middle of a value).
pub fn unquote(s: &str) -> Option<&str> {
    let s = s.trim();
    match s.as_bytes().first() {
        Some(q @ (b'"' | b'\'')) => {
            let inner = s.get(1..)?;
            inner.strip_suffix(char::from(*q))
        }
        _ => Some(s),
    }
}

/// `key: value` split at the first `: ` (or a trailing `:`), both trimmed.
pub fn key_value(line: &str) -> Option<(&str, &str)> {
    let t = line.trim();
    if let Some(k) = t.strip_suffix(':') {
        return Some((k.trim_matches(['"', '\'']), ""));
    }
    let (k, v) = t.split_once(": ")?;
    Some((k.trim_matches(['"', '\'']), v.trim()))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn repairs_truncated_json() {
        let (v, err) = parse_json_lenient(r#"{"a":[1,2],"b":{"c":"x","d":"#).unwrap();
        assert!(err.is_some());
        assert_eq!(v["a"][1], 2);
        assert_eq!(v["b"]["c"], "x");
    }

    #[test]
    fn jsonc_strips_comments_and_commas() {
        let t = strip_jsonc("{\n // c\n \"a\": \"//x\", /* y */ \"b\": [1,],\n}");
        let v: Value = serde_json::from_str(&t).unwrap();
        assert_eq!(v["a"], "//x");
        assert_eq!(v["b"][0], 1);
    }

    #[test]
    fn normalizes_paths() {
        assert_eq!(normalize_rel("a/./b/../c").as_deref(), Some("a/c"));
        assert_eq!(normalize_rel("../x"), None);
        assert_eq!(normalize_rel("/etc/passwd"), None);
    }
}
