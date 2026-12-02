//! Lua: LuaRocks `*.rockspec` and `luarocks.lock` (Req 11.15).
//!
//! A rockspec is Lua code, but its fields are plain assignments. The reader
//! below tokenizes Lua (comments, quoted and long strings) and evaluates
//! only `name = <string | table>` statements at the top level; it never runs
//! anything. Nesting deeper than [`MAX_DEPTH`] is an error.
use bellu_scan_finding::Relationship;

use crate::model::{Builder, ParseCtx, RawPkg};
use crate::util::text_of;

const ECO: &str = "luarocks";
const MAX_DEPTH: usize = 32;
const MAX_TOKENS: usize = 2_000_000;

#[derive(Debug, Clone, PartialEq)]
enum Tok {
    Ident(String),
    Str(String),
    Num,
    Punct(char),
}

/// Splits Lua source into tokens. Returns an error text for an unterminated
/// string or comment; the tokens before it are kept.
fn tokenize(src: &str) -> (Vec<Tok>, Option<String>) {
    let b = src.as_bytes();
    let mut out = Vec::new();
    let mut i = 0;
    while i < b.len() {
        if out.len() > MAX_TOKENS {
            return (out, Some("too many tokens".to_owned()));
        }
        let c = b[i];
        if c.is_ascii_whitespace() {
            i += 1;
        } else if c == b'-' && b.get(i + 1) == Some(&b'-') {
            i += 2;
            if let Some(level) = long_bracket_level(b, i) {
                match skip_long(b, i, level) {
                    Some((_, end)) => i = end,
                    None => return (out, Some("unterminated long comment".to_owned())),
                }
            } else {
                while i < b.len() && b[i] != b'\n' {
                    i += 1;
                }
            }
        } else if c == b'"' || c == b'\'' {
            let mut s = Vec::new();
            i += 1;
            let mut closed = false;
            while i < b.len() {
                match b[i] {
                    q if q == c => {
                        closed = true;
                        i += 1;
                        break;
                    }
                    b'\\' if i + 1 < b.len() => {
                        s.push(match b[i + 1] {
                            b'n' => b'\n',
                            b't' => b'\t',
                            other => other,
                        });
                        i += 2;
                    }
                    b'\n' => break,
                    other => {
                        s.push(other);
                        i += 1;
                    }
                }
            }
            if !closed {
                return (out, Some("unterminated string".to_owned()));
            }
            out.push(Tok::Str(String::from_utf8_lossy(&s).into_owned()));
        } else if c == b'[' && long_bracket_level(b, i).is_some() {
            let level = long_bracket_level(b, i).unwrap_or(0);
            match skip_long(b, i, level) {
                Some((s, end)) => {
                    out.push(Tok::Str(s));
                    i = end;
                }
                None => return (out, Some("unterminated long string".to_owned())),
            }
        } else if c.is_ascii_digit() {
            while i < b.len() && (b[i].is_ascii_alphanumeric() || b[i] == b'.') {
                i += 1;
            }
            out.push(Tok::Num);
        } else if c.is_ascii_alphabetic() || c == b'_' {
            let s = i;
            while i < b.len() && (b[i].is_ascii_alphanumeric() || b[i] == b'_') {
                i += 1;
            }
            out.push(Tok::Ident(src[s..i].to_owned()));
        } else {
            // A multi-byte character outside strings is skipped whole.
            let ch = src[i..].chars().next().unwrap_or(' ');
            if ch.is_ascii() {
                out.push(Tok::Punct(ch));
            }
            i += ch.len_utf8();
        }
    }
    (out, None)
}

/// `[[` or `[=*[` at `i`: the number of `=`.
fn long_bracket_level(b: &[u8], i: usize) -> Option<usize> {
    if b.get(i) != Some(&b'[') {
        return None;
    }
    let mut j = i + 1;
    while b.get(j) == Some(&b'=') {
        j += 1;
    }
    (b.get(j) == Some(&b'[')).then_some(j - i - 1)
}

/// The text of the long bracket at `i` and the index after its end.
fn skip_long(b: &[u8], i: usize, level: usize) -> Option<(String, usize)> {
    let start = i + level + 2;
    let mut close = vec![b']'];
    close.extend(std::iter::repeat_n(b'=', level));
    close.push(b']');
    let mut j = start;
    while j + close.len() <= b.len() {
        if b[j..j + close.len()] == close[..] {
            let text = String::from_utf8_lossy(&b[start..j]).into_owned();
            return Some((text, j + close.len()));
        }
        j += 1;
    }
    None
}

#[derive(Debug, Clone, PartialEq)]
enum Val {
    Str(String),
    Table(Vec<(Option<String>, Val)>),
    Other,
}

struct Reader {
    toks: Vec<Tok>,
    pos: usize,
    error: Option<String>,
}

impl Reader {
    fn peek(&self) -> Option<&Tok> {
        self.toks.get(self.pos)
    }

    fn fail(&mut self, msg: &str) {
        if self.error.is_none() {
            self.error = Some(msg.to_owned());
        }
    }

    fn value(&mut self, depth: usize) -> Val {
        let mut v = self.primary(depth);
        // `"a" .. x` and other operators make the value unknown.
        while matches!(self.peek(), Some(Tok::Punct('.')))
            && matches!(self.toks.get(self.pos + 1), Some(Tok::Punct('.')))
        {
            self.pos += 2;
            self.primary(depth);
            v = Val::Other;
        }
        v
    }

    fn primary(&mut self, depth: usize) -> Val {
        match self.toks.get(self.pos).cloned() {
            Some(Tok::Str(s)) => {
                self.pos += 1;
                Val::Str(s)
            }
            Some(Tok::Punct('{')) => {
                self.pos += 1;
                self.table(depth + 1)
            }
            Some(Tok::Ident(_) | Tok::Num) => {
                self.pos += 1;
                // Calls such as `f(...)` and indexes are skipped as a unit.
                while matches!(self.peek(), Some(Tok::Punct('.' | ':')))
                    && matches!(self.toks.get(self.pos + 1), Some(Tok::Ident(_)))
                {
                    self.pos += 2;
                }
                if matches!(self.peek(), Some(Tok::Punct('('))) {
                    self.skip_balanced('(', ')');
                }
                Val::Other
            }
            Some(Tok::Punct(_)) => {
                self.pos += 1;
                Val::Other
            }
            None => Val::Other,
        }
    }

    fn skip_balanced(&mut self, open: char, close: char) {
        let mut depth = 0usize;
        while let Some(t) = self.toks.get(self.pos) {
            self.pos += 1;
            match t {
                Tok::Punct(c) if *c == open => depth += 1,
                Tok::Punct(c) if *c == close => {
                    depth -= 1;
                    if depth == 0 {
                        return;
                    }
                }
                _ => {}
            }
        }
        self.fail("unterminated bracket");
    }

    /// After the opening `{`.
    fn table(&mut self, depth: usize) -> Val {
        if depth > MAX_DEPTH {
            self.fail("nesting is deeper than 32 levels");
            self.pos = self.toks.len();
            return Val::Other;
        }
        let mut items = Vec::new();
        loop {
            match self.peek().cloned() {
                None => {
                    self.fail("unterminated table");
                    break;
                }
                Some(Tok::Punct('}')) => {
                    self.pos += 1;
                    break;
                }
                Some(Tok::Punct(',' | ';')) => self.pos += 1,
                Some(Tok::Punct('[')) => {
                    self.pos += 1;
                    let key = match self.value(depth) {
                        Val::Str(s) => Some(s),
                        _ => None,
                    };
                    if matches!(self.peek(), Some(Tok::Punct(']'))) {
                        self.pos += 1;
                    }
                    if matches!(self.peek(), Some(Tok::Punct('='))) {
                        self.pos += 1;
                        let v = self.value(depth);
                        items.push((key, v));
                    }
                }
                Some(Tok::Ident(name))
                    if matches!(self.toks.get(self.pos + 1), Some(Tok::Punct('='))) =>
                {
                    self.pos += 2;
                    let v = self.value(depth);
                    items.push((Some(name), v));
                }
                Some(_) => {
                    let before = self.pos;
                    let v = self.value(depth);
                    items.push((None, v));
                    if self.pos == before {
                        self.pos += 1;
                    }
                }
            }
        }
        Val::Table(items)
    }
}

/// The top-level `name = value` statements of a Lua file.
fn assignments(text: &str) -> (Vec<(String, Val)>, Option<String>) {
    let (toks, tok_err) = tokenize(text);
    let mut r = Reader {
        toks,
        pos: 0,
        error: tok_err,
    };
    let mut out = Vec::new();
    while r.pos < r.toks.len() {
        let after_dot = r.pos > 0 && matches!(r.toks[r.pos - 1], Tok::Punct('.' | ':'));
        if let Tok::Ident(name) = &r.toks[r.pos]
            && !after_dot
            && matches!(r.toks.get(r.pos + 1), Some(Tok::Punct('=')))
            && !matches!(r.toks.get(r.pos + 2), Some(Tok::Punct('=')))
        {
            let name = name.clone();
            r.pos += 2;
            let v = r.value(0);
            out.push((name, v));
        } else {
            r.pos += 1;
        }
    }
    (out, r.error)
}

fn field<'a>(a: &'a [(String, Val)], name: &str) -> Option<&'a Val> {
    a.iter().rev().find(|(n, _)| n == name).map(|(_, v)| v)
}

fn str_field(a: &[(String, Val)], name: &str) -> Option<String> {
    match field(a, name) {
        Some(Val::Str(s)) if !s.is_empty() => Some(s.clone()),
        _ => None,
    }
}

/// `luasocket >= 3.0, < 4.0` into the name and the version text. The version
/// is exact only for a bare version or `==`.
fn split_dependency(spec: &str) -> Option<(String, String, bool)> {
    let spec = spec.trim();
    let end = spec
        .find(|c: char| c.is_whitespace() || matches!(c, '<' | '>' | '=' | '~' | '!'))
        .unwrap_or(spec.len());
    let name = &spec[..end];
    if name.is_empty() {
        return None;
    }
    let rest = spec[end..].trim();
    if rest.is_empty() {
        return Some((name.to_owned(), String::new(), true));
    }
    let single = !rest.contains(',');
    if single && let Some(v) = rest.strip_prefix("==") {
        let v = v.trim();
        if !v.is_empty() && !v.contains(char::is_whitespace) {
            return Some((name.to_owned(), v.to_owned(), false));
        }
    }
    if single && rest.starts_with(|c: char| c.is_ascii_digit()) && !rest.contains(' ') {
        return Some((name.to_owned(), rest.to_owned(), false));
    }
    let compact: String = rest.chars().filter(|c| !c.is_whitespace()).collect();
    Some((name.to_owned(), compact, true))
}

/// `rocks-5.4/<name>/<version>/<file>.rockspec` of an installed rock.
fn installed_rock(path: &str) -> Option<(String, String)> {
    let parts: Vec<&str> = path.split('/').collect();
    let n = parts.len();
    if n >= 4 && parts[n - 4].starts_with("rocks") {
        return Some((parts[n - 3].to_owned(), parts[n - 2].to_owned()));
    }
    None
}

pub fn parse_rockspec(content: &[u8], ctx: &ParseCtx<'_>) -> Builder {
    let text = text_of(content);
    let mut b = Builder::new();
    let (a, err) = assignments(&text);
    if let Some(e) = err {
        b.fail(e);
    }
    if let Some((dir_name, dir_version)) = installed_rock(ctx.path) {
        // The copy LuaRocks keeps of an installed rock describes that rock.
        let name = str_field(&a, "package").unwrap_or(dir_name);
        let version = str_field(&a, "version").unwrap_or(dir_version);
        b.add(RawPkg::new(ECO, &name, &version, Relationship::Unknown));
        return b;
    }
    if a.is_empty() && b.error.is_none() {
        b.fail("no rockspec fields");
    }
    for (key, dev) in [
        ("dependencies", false),
        ("build_dependencies", false),
        ("test_dependencies", true),
    ] {
        let Some(Val::Table(items)) = field(&a, key) else {
            continue;
        };
        for (_, v) in items {
            let Val::Str(spec) = v else { continue };
            let Some((name, version, unpinned)) = split_dependency(spec) else {
                continue;
            };
            // The interpreter is not a rock; a range on it names no package.
            if name == "lua" && unpinned {
                continue;
            }
            b.add(
                RawPkg::new(ECO, &name, &version, Relationship::Direct)
                    .unpinned(unpinned)
                    .dev(dev),
            );
        }
    }
    b
}

/// `luarocks.lock`: `return { dependencies = { ["name"] = "version-rev" } }`.
pub fn parse_lock(content: &[u8], _ctx: &ParseCtx<'_>) -> Builder {
    let text = text_of(content);
    let mut b = Builder::new();
    // The file is `return { ... }`; read it as the value of a name.
    let wrapped = text.replacen("return", "lock =", 1);
    let (a, err) = assignments(&wrapped);
    if let Some(e) = err {
        b.fail(e);
    }
    match field(&a, "lock") {
        Some(Val::Table(items)) => {
            let deps = items
                .iter()
                .find(|(k, _)| k.as_deref() == Some("dependencies"));
            if let Some((_, Val::Table(entries))) = deps {
                for (name, v) in entries {
                    if let (Some(name), Val::Str(version)) = (name, v)
                        && !name.is_empty()
                        && !version.is_empty()
                    {
                        b.add(RawPkg::new(ECO, name, version, Relationship::Unknown));
                    }
                }
            }
        }
        _ => {
            if b.error.is_none() {
                b.fail("no `return { ... }` table");
            }
        }
    }
    b
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn dependency_specs() {
        assert_eq!(
            split_dependency("luasocket ~> 3.0"),
            Some(("luasocket".into(), "~>3.0".into(), true))
        );
        assert_eq!(
            split_dependency("penlight == 1.13.1"),
            Some(("penlight".into(), "1.13.1".into(), false))
        );
        assert_eq!(
            split_dependency("a >= 1, < 2"),
            Some(("a".into(), ">=1,<2".into(), true))
        );
        assert_eq!(
            split_dependency("bare"),
            Some(("bare".into(), String::new(), true))
        );
        assert_eq!(split_dependency(""), None);
    }

    #[test]
    fn long_strings_and_comments_do_not_leak_fields() {
        let (a, err) = assignments("--[[ version = \"9\" ]]\nx = [==[ a ]] b ]==]\n-- y = \"1\"\n");
        assert_eq!(err, None);
        assert_eq!(a, vec![("x".to_owned(), Val::Str(" a ]] b ".to_owned()))]);
    }
}
