//! OCaml: opam `*.opam`, `*.opam.locked` and the copies of installed
//! packages under `.opam-switch/packages/<name>.<version>/opam` (Req 11.15).
use bellu_scan_finding::Relationship;

use crate::model::{Builder, ParseCtx, RawPkg};
use crate::util::{base_of, dir_of, text_of};

const ECO: &str = "opam";

#[derive(Debug, PartialEq)]
enum Tok {
    Str(String),
    Word(String),
    Punct(char),
}

/// Tokens of an opam value starting at byte `from`, up to the `]` that closes
/// the first `[`. `Err` carries the tokens read and the problem.
fn list_tokens(src: &str, from: usize) -> (Vec<Tok>, Option<&'static str>) {
    let b = src.as_bytes();
    let mut i = from;
    let mut depth = 0usize;
    let mut out = Vec::new();
    while i < b.len() {
        let c = b[i];
        match c {
            b'#' => {
                while i < b.len() && b[i] != b'\n' {
                    i += 1;
                }
            }
            b'"' => match string_at(src, i) {
                Some((text, end)) => {
                    out.push(Tok::Str(text));
                    i = end;
                }
                None => return (out, Some("unterminated string")),
            },
            b'[' => {
                depth += 1;
                out.push(Tok::Punct('['));
                i += 1;
            }
            b']' => {
                out.push(Tok::Punct(']'));
                i += 1;
                depth = depth.saturating_sub(1);
                if depth == 0 {
                    return (out, None);
                }
            }
            c if c.is_ascii_whitespace() => i += 1,
            c if c.is_ascii_alphabetic() || c == b'_' => {
                let s = i;
                while i < b.len()
                    && (b[i].is_ascii_alphanumeric() || matches!(b[i], b'_' | b'-' | b':' | b'.'))
                {
                    i += 1;
                }
                out.push(Tok::Word(src[s..i].to_owned()));
            }
            _ => {
                let ch = src[i..].chars().next().unwrap_or(' ');
                if ch.is_ascii() {
                    out.push(Tok::Punct(ch));
                }
                i += ch.len_utf8();
            }
        }
    }
    (out, Some("unterminated list"))
}

/// The quoted string (`"..."` or `"""..."""`) that starts at `i`: its text
/// and the index after it. `None` when the text ends first.
fn string_at(src: &str, i: usize) -> Option<(String, usize)> {
    let b = src.as_bytes();
    let triple = src[i..].starts_with("\"\"\"");
    let mut j = i + if triple { 3 } else { 1 };
    let mut s = String::new();
    while j < b.len() {
        if b[j] == b'\\' && j + 1 < b.len() {
            s.push(char::from(b[j + 1]));
            j += 2;
        } else if triple && src[j..].starts_with("\"\"\"") {
            return Some((s, j + 3));
        } else if !triple && b[j] == b'"' {
            return Some((s, j + 1));
        } else {
            let ch = src[j..].chars().next()?;
            s.push(ch);
            j += ch.len_utf8();
        }
    }
    None
}

/// Byte offset of the `[` of the top-level field `depends:`. Strings,
/// comments and nested values are skipped, so text that only looks like the
/// field (inside `description: """..."""`) does not count.
fn depends_start(text: &str) -> Option<usize> {
    let b = text.as_bytes();
    let mut i = 0;
    let mut depth = 0usize;
    while i < b.len() {
        match b[i] {
            b'#' => {
                while i < b.len() && b[i] != b'\n' {
                    i += 1;
                }
            }
            b'"' => match string_at(text, i) {
                Some((_, end)) => i = end,
                None => return None,
            },
            b'[' | b'{' | b'(' => {
                depth += 1;
                i += 1;
            }
            b']' | b'}' | b')' => {
                depth = depth.saturating_sub(1);
                i += 1;
            }
            c if depth == 0
                && c.is_ascii_alphabetic()
                && (i == 0 || b[i - 1].is_ascii_whitespace()) =>
            {
                let s = i;
                while i < b.len() && (b[i].is_ascii_alphanumeric() || matches!(b[i], b'-' | b'_')) {
                    i += 1;
                }
                if &text[s..i] == "depends" && b.get(i) == Some(&b':') {
                    let rest = text[i + 1..].trim_start();
                    let at = text.len() - rest.len();
                    return rest.starts_with('[').then_some(at);
                }
            }
            _ => i += 1,
        }
    }
    None
}

/// Name, version text, pinned flag and dev flag of each dependency.
fn dependencies(toks: &[Tok]) -> Vec<(String, String, bool, bool)> {
    let mut out = Vec::new();
    let mut i = 1; // after the opening `[`
    while i < toks.len() {
        match &toks[i] {
            Tok::Str(name) => {
                let mut cons: Vec<(String, String)> = Vec::new();
                let mut dev = false;
                i += 1;
                if matches!(toks.get(i), Some(Tok::Punct('{'))) {
                    i += 1;
                    let mut op = String::new();
                    while i < toks.len() && toks[i] != Tok::Punct('}') {
                        match &toks[i] {
                            Tok::Punct(c @ ('=' | '<' | '>' | '!' | '~')) => op.push(*c),
                            Tok::Str(v) if !op.is_empty() => {
                                cons.push((std::mem::take(&mut op), v.clone()));
                            }
                            Tok::Word(w) => {
                                op.clear();
                                if matches!(
                                    w.as_str(),
                                    "with-test" | "with-doc" | "with-dev-setup" | "dev"
                                ) {
                                    dev = true;
                                }
                            }
                            _ => op.clear(),
                        }
                        i += 1;
                    }
                    if i >= toks.len() {
                        // The file ends inside the filter: the entry is cut.
                        break;
                    }
                    i += 1;
                }
                let exact = cons.len() == 1 && cons[0].0 == "=";
                let version = if exact {
                    cons[0].1.clone()
                } else {
                    cons.iter()
                        .map(|(o, v)| format!("{o}{v}"))
                        .collect::<Vec<_>>()
                        .join(",")
                };
                out.push((name.clone(), version, exact, dev));
            }
            _ => i += 1,
        }
    }
    out
}

pub fn parse_opam(content: &[u8], ctx: &ParseCtx<'_>) -> Builder {
    let text = text_of(content);
    let mut b = Builder::new();
    let locked = ctx.path.ends_with(".locked");
    if !text.contains("opam-version:") && !text.contains("depends:") {
        b.fail("no `opam-version` or `depends` field");
        return b;
    }
    let Some(start) = depends_start(&text) else {
        return b;
    };
    let (toks, err) = list_tokens(&text, start);
    if let Some(e) = err {
        b.fail(e);
    }
    for (name, version, exact, dev) in dependencies(&toks) {
        if name.is_empty() || (name == "ocaml" && !exact) {
            continue;
        }
        let rel = if locked {
            Relationship::Unknown
        } else {
            Relationship::Direct
        };
        b.add(
            RawPkg::new(ECO, &name, &version, rel)
                .unpinned(!exact)
                .dev(dev),
        );
    }
    b
}

/// `.opam-switch/packages/<name>.<version>/opam`: the installed package.
pub fn parse_installed(_content: &[u8], ctx: &ParseCtx<'_>) -> Builder {
    let mut b = Builder::new();
    let dir = base_of(dir_of(ctx.path));
    match dir.split_once('.') {
        Some((n, v)) if !n.is_empty() && !v.is_empty() => {
            b.add(RawPkg::new(ECO, n, v, Relationship::Unknown));
        }
        _ => b.fail(format!("directory {dir:?} is not `<name>.<version>`")),
    }
    b
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn filters_and_versions() {
        let src = "depends: [\n \"dune\" {>= \"2.8\" & < \"4\"}\n \"fmt\" {= \"0.9.0\"}\n \"odoc\" {with-doc}\n \"x\"\n]\n";
        let (toks, err) = list_tokens(src, depends_start(src).unwrap());
        assert_eq!(err, None);
        let d = dependencies(&toks);
        assert_eq!(d[0], ("dune".into(), ">=2.8,<4".into(), false, false));
        assert_eq!(d[1], ("fmt".into(), "0.9.0".into(), true, false));
        assert_eq!(d[2], ("odoc".into(), String::new(), false, true));
        assert_eq!(d[3], ("x".into(), String::new(), false, false));
    }
}
