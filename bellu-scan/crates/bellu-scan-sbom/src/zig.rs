//! Zig `build.zig.zon` (Req 11.15). The file is a Zig struct literal; it is
//! read as data, nothing is evaluated. A dependency's `.hash` is
//! `<name>-<version>-<44 characters>` for packages made with Zig 0.12 or
//! later; older `1220...` hashes carry no version, and then the version comes
//! from a `#<commit>` URL fragment or a tag file name.
use bellu_scan_finding::Relationship;

use crate::model::{Builder, ParseCtx, RawPkg};
use crate::util::text_of;

const ECO: &str = "zig";
const MAX_DEPTH: usize = 32;
/// Length of the base64 package id that ends a sized hash.
const SIZED_HASH_LEN: usize = 44;

#[derive(Debug, Clone, PartialEq)]
enum Tok {
    /// `.{`
    Open,
    Close,
    /// `.name` or `.@"name"`
    Dot(String),
    Str(String),
    Eq,
    Comma,
    Other,
}

fn tokenize(src: &str) -> (Vec<Tok>, Option<&'static str>) {
    let b = src.as_bytes();
    let mut out = Vec::new();
    let mut i = 0;
    while i < b.len() {
        let c = b[i];
        if c.is_ascii_whitespace() {
            i += 1;
        } else if c == b'/' && b.get(i + 1) == Some(&b'/') {
            while i < b.len() && b[i] != b'\n' {
                i += 1;
            }
        } else if c == b'\\' && b.get(i + 1) == Some(&b'\\') {
            // Multi-line string: every line starts with `\\`.
            let mut s = String::new();
            while i < b.len() {
                let line_start = i;
                let mut j = i;
                while j < b.len() && b[j].is_ascii_whitespace() && b[j] != b'\n' {
                    j += 1;
                }
                if !src[j..].starts_with("\\\\") {
                    i = line_start;
                    break;
                }
                let end = src[j..].find('\n').map_or(b.len(), |n| j + n);
                if !s.is_empty() {
                    s.push('\n');
                }
                s.push_str(&src[j + 2..end]);
                i = (end + 1).min(b.len());
            }
            out.push(Tok::Str(s));
        } else if c == b'"' {
            match string_at(src, i) {
                Some((s, end)) => {
                    out.push(Tok::Str(s));
                    i = end;
                }
                None => return (out, Some("unterminated string")),
            }
        } else if c == b'.' && b.get(i + 1) == Some(&b'{') {
            out.push(Tok::Open);
            i += 2;
        } else if c == b'.' && b.get(i + 1) == Some(&b'@') && b.get(i + 2) == Some(&b'"') {
            match string_at(src, i + 2) {
                Some((s, end)) => {
                    out.push(Tok::Dot(s));
                    i = end;
                }
                None => return (out, Some("unterminated string")),
            }
        } else if c == b'.'
            && b.get(i + 1)
                .is_some_and(|d| d.is_ascii_alphabetic() || *d == b'_')
        {
            let s = i + 1;
            i += 1;
            while i < b.len() && (b[i].is_ascii_alphanumeric() || b[i] == b'_') {
                i += 1;
            }
            out.push(Tok::Dot(src[s..i].to_owned()));
        } else if c == b'}' {
            out.push(Tok::Close);
            i += 1;
        } else if c == b'=' {
            out.push(Tok::Eq);
            i += 1;
        } else if c == b',' {
            out.push(Tok::Comma);
            i += 1;
        } else {
            out.push(Tok::Other);
            i += src[i..].chars().next().map_or(1, char::len_utf8);
        }
    }
    (out, None)
}

/// The Zig string literal that starts at the `"` at `i`, with its end.
fn string_at(src: &str, i: usize) -> Option<(String, usize)> {
    let b = src.as_bytes();
    let mut j = i + 1;
    let mut s = String::new();
    while j < b.len() {
        match b[j] {
            b'"' => return Some((s, j + 1)),
            b'\\' if j + 1 < b.len() => {
                match b[j + 1] {
                    b'n' => s.push('\n'),
                    b't' => s.push('\t'),
                    b'r' => s.push('\r'),
                    b'u' => {
                        // `\u{1F600}`
                        let close = src[j..].find('}')?;
                        let code = src.get(j + 3..j + close)?;
                        if let Some(ch) =
                            u32::from_str_radix(code, 16).ok().and_then(char::from_u32)
                        {
                            s.push(ch);
                        }
                        j += close - 1;
                    }
                    b'x' => {
                        let code = src.get(j + 2..j + 4)?;
                        if let Ok(n) = u8::from_str_radix(code, 16) {
                            s.push(char::from(n));
                        }
                        j += 2;
                    }
                    other => s.push(char::from(other)),
                }
                j += 2;
            }
            b'\n' => return None,
            _ => {
                let ch = src[j..].chars().next()?;
                s.push(ch);
                j += ch.len_utf8();
            }
        }
    }
    None
}

#[derive(Debug, Clone, PartialEq)]
enum Val {
    Str(String),
    /// The fields and whether the closing `}` was found.
    Struct(Vec<(Option<String>, Val)>, bool),
    Other,
}

struct Reader {
    toks: Vec<Tok>,
    pos: usize,
    error: Option<String>,
}

impl Reader {
    fn value(&mut self, depth: usize) -> Val {
        match self.toks.get(self.pos).cloned() {
            Some(Tok::Str(s)) => {
                self.pos += 1;
                Val::Str(s)
            }
            Some(Tok::Open) => {
                self.pos += 1;
                self.container(depth + 1)
            }
            Some(_) => {
                self.pos += 1;
                Val::Other
            }
            None => Val::Other,
        }
    }

    fn container(&mut self, depth: usize) -> Val {
        if depth > MAX_DEPTH {
            self.error
                .get_or_insert_with(|| "nesting is deeper than 32 levels".to_owned());
            self.pos = self.toks.len();
            return Val::Other;
        }
        let mut items = Vec::new();
        let mut complete = false;
        loop {
            match self.toks.get(self.pos).cloned() {
                None => {
                    self.error
                        .get_or_insert_with(|| "unterminated struct".to_owned());
                    break;
                }
                Some(Tok::Close) => {
                    self.pos += 1;
                    complete = true;
                    break;
                }
                Some(Tok::Comma) => self.pos += 1,
                Some(Tok::Dot(name)) if self.toks.get(self.pos + 1) == Some(&Tok::Eq) => {
                    self.pos += 2;
                    let v = self.value(depth);
                    items.push((Some(name), v));
                }
                Some(_) => {
                    let v = self.value(depth);
                    items.push((None, v));
                }
            }
        }
        Val::Struct(items, complete)
    }
}

fn get<'a>(items: &'a [(Option<String>, Val)], name: &str) -> Option<&'a Val> {
    items
        .iter()
        .find(|(k, _)| k.as_deref() == Some(name))
        .map(|(_, v)| v)
}

fn get_str<'a>(items: &'a [(Option<String>, Val)], name: &str) -> Option<&'a str> {
    match get(items, name) {
        Some(Val::Str(s)) => Some(s),
        _ => None,
    }
}

/// `name-version-<44 characters>`: the name and the version.
fn split_hash(hash: &str) -> Option<(&str, &str)> {
    if hash.starts_with("1220") || hash.len() <= SIZED_HASH_LEN + 1 {
        return None;
    }
    let cut = hash.len() - SIZED_HASH_LEN;
    if hash.as_bytes().get(cut - 1) != Some(&b'-') || !hash.is_char_boundary(cut - 1) {
        return None;
    }
    let (name, version) = hash[..cut - 1].split_once('-')?;
    // The template written by `zig init`.
    if (name == "N" && version == "V") || name.is_empty() || version.is_empty() {
        return None;
    }
    Some((name, version))
}

/// A version from the URL: the `#fragment` (a commit or tag), else a tag
/// file name such as `v1.2.3.tar.gz`.
fn version_from_url(url: &str) -> Option<String> {
    if let Some((_, frag)) = url.rsplit_once('#')
        && !frag.is_empty()
    {
        return Some(frag.to_owned());
    }
    let file = url.split(['?', '#']).next()?.rsplit('/').next()?;
    let stem = [".tar.gz", ".tar.xz", ".tar.zst", ".tgz", ".zip"]
        .iter()
        .find_map(|e| file.strip_suffix(e))?;
    let v = stem.strip_prefix('v').unwrap_or(stem);
    (v.starts_with(|c: char| c.is_ascii_digit())
        && v.chars()
            .all(|c| c.is_ascii_alphanumeric() || matches!(c, '.' | '-' | '+' | '_')))
    .then(|| stem.to_owned())
}

pub fn parse_zon(content: &[u8], _ctx: &ParseCtx<'_>) -> Builder {
    let text = text_of(content);
    let mut b = Builder::new();
    let (toks, tok_err) = tokenize(&text);
    let mut r = Reader {
        toks,
        pos: 0,
        error: tok_err.map(str::to_owned),
    };
    let root = r.value(0);
    if let Some(e) = r.error.take() {
        b.fail(e);
    }
    let Val::Struct(items, _) = root else {
        if b.error.is_none() {
            b.fail("not a struct literal");
        }
        return b;
    };
    let Some(Val::Struct(deps, _)) = get(&items, "dependencies") else {
        return b;
    };
    for (key, v) in deps {
        let (Some(key), Val::Struct(d, true)) = (key, v) else {
            continue;
        };
        // A `.path` dependency is a directory of this project.
        if get(d, "path").is_some() && get(d, "url").is_none() {
            continue;
        }
        let hash = get_str(d, "hash").unwrap_or("");
        let url = get_str(d, "url").unwrap_or("");
        let (name, version) = match split_hash(hash) {
            Some((n, v)) => (n.to_owned(), v.to_owned()),
            None => (key.clone(), version_from_url(url).unwrap_or_default()),
        };
        let unpinned = version.is_empty();
        b.add(RawPkg::new(ECO, &name, &version, Relationship::Direct).unpinned(unpinned));
    }
    b
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn hashes_and_urls() {
        let id = "A".repeat(SIZED_HASH_LEN);
        assert_eq!(
            split_hash(&format!("zap-0.9.1-{id}")),
            Some(("zap", "0.9.1"))
        );
        assert_eq!(split_hash(&format!("N-V-{id}")), None);
        assert_eq!(split_hash("1220abcdef"), None);
        assert_eq!(
            version_from_url("https://x/y/archive/v1.2.3.tar.gz"),
            Some("v1.2.3".into())
        );
        assert_eq!(
            version_from_url("git+https://x/y#abc123"),
            Some("abc123".into())
        );
        assert_eq!(version_from_url("https://x/y/master.tar.gz"), None);
    }
}
