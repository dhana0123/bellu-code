//! Nim: `*.nimble` (`requires` lines), `nimble.lock` and the `.nimble` file of
//! an installed package under `pkgs/` or `pkgs2/` (Req 11.15).
use std::collections::HashMap;

use bellu_scan_finding::Relationship;
use serde_json::Value;

use crate::model::{Builder, ParseCtx, RawPkg};
use crate::util::{base_of, dir_of, parse_json_lenient, text_of};

const ECO: &str = "nim";

/// Removes a `#` comment outside quotes. `#` also starts a branch or commit
/// in a requirement, but only inside the quotes.
fn strip_comment(line: &str) -> &str {
    let mut in_str = false;
    for (i, c) in line.char_indices() {
        match c {
            '"' => in_str = !in_str,
            '#' if !in_str => return &line[..i],
            _ => {}
        }
    }
    line
}

/// The string literals of one line.
fn strings(line: &str) -> Vec<&str> {
    let mut out = Vec::new();
    let mut rest = line;
    while let Some(s) = rest.find('"') {
        let body = &rest[s + 1..];
        let Some(e) = body.find('"') else { break };
        out.push(&body[..e]);
        rest = &body[e + 1..];
    }
    out
}

/// `jester >= 0.5.0`, `foo#head`, `https://github.com/a/b.git` into name,
/// version text and whether the version names exactly one release.
fn split_requirement(spec: &str) -> Option<(String, String, bool)> {
    let spec = spec.trim();
    if spec.is_empty() {
        return None;
    }
    let (head, rest) =
        match spec.find(|c: char| c.is_whitespace() || matches!(c, '<' | '>' | '=' | '~' | '^')) {
            Some(i) => (&spec[..i], spec[i..].trim()),
            None => (spec, ""),
        };
    let (name, rev) = match head.split_once('#') {
        Some((n, r)) => (n, format!("#{r}")),
        None => (head, String::new()),
    };
    let name = if name.contains("://") {
        name.rsplit('/')
            .next()
            .unwrap_or("")
            .trim_end_matches(".git")
    } else {
        name
    };
    if name.is_empty() {
        return None;
    }
    if !rev.is_empty() {
        return Some((name.to_owned(), rev, false));
    }
    if rest.is_empty() {
        return Some((name.to_owned(), String::new(), false));
    }
    if let Some(v) = rest.strip_prefix("==") {
        let v = v.trim();
        if !v.is_empty() && !v.contains(char::is_whitespace) {
            return Some((name.to_owned(), v.to_owned(), true));
        }
    }
    let compact: String = rest.chars().filter(|c| !c.is_whitespace()).collect();
    Some((name.to_owned(), compact, false))
}

pub fn parse_nimble(content: &[u8], _ctx: &ParseCtx<'_>) -> Builder {
    let text = text_of(content);
    let mut b = Builder::new();
    let mut open = false;
    let mut parens = 0i32;
    for raw in text.lines() {
        let line = strip_comment(raw);
        let t = line.trim();
        let mut specs: Vec<&str> = Vec::new();
        if open {
            specs = strings(t);
        } else if let Some(rest) = t.strip_prefix("requires")
            && rest.starts_with(|c: char| c.is_whitespace() || matches!(c, '"' | '('))
        {
            specs = strings(rest);
            open = true;
            parens = 0;
        }
        if open {
            parens += t.matches('(').count() as i32 - t.matches(')').count() as i32;
            open = t.ends_with(',') || parens > 0;
        }
        for spec in specs {
            let Some((name, version, exact)) = split_requirement(spec) else {
                continue;
            };
            // The compiler is not a package; a range on it names none.
            if name == "nim" && !exact {
                continue;
            }
            b.add(RawPkg::new(ECO, &name, &version, Relationship::Direct).unpinned(!exact));
        }
    }
    b
}

pub fn parse_lock(content: &[u8], _ctx: &ParseCtx<'_>) -> Builder {
    let text = text_of(content);
    let mut b = Builder::new();
    let (doc, err) = match parse_json_lenient(&text) {
        Ok(v) => v,
        Err(e) => {
            b.fail(e);
            return b;
        }
    };
    if let Some(e) = err {
        b.fail(e);
    }
    let Some(pkgs) = doc.get("packages").and_then(Value::as_object) else {
        if b.error.is_none() {
            b.fail("no `packages` object");
        }
        return b;
    };
    let mut ids: HashMap<&str, String> = HashMap::new();
    for (name, p) in pkgs {
        let Some(version) = p
            .get("version")
            .and_then(Value::as_str)
            .filter(|v| !v.is_empty())
        else {
            continue;
        };
        let mut pkg = RawPkg::new(ECO, name, version, Relationship::Unknown);
        if let Some(u) = p.get("url").and_then(Value::as_str) {
            pkg = pkg.qualifier("vcs_url", u);
        }
        ids.insert(name, pkg.id.clone());
        b.add(pkg);
    }
    for (name, p) in pkgs {
        let Some(from) = ids.get(name.as_str()) else {
            continue;
        };
        for d in p
            .get("dependencies")
            .and_then(Value::as_array)
            .into_iter()
            .flatten()
            .filter_map(Value::as_str)
        {
            if let Some(to) = ids.get(d) {
                b.edge(from, to);
            }
        }
    }
    b
}

/// `pkgs2/<name>-<version>-<hash>/<name>.nimble`: the installed package.
pub fn parse_installed(_content: &[u8], ctx: &ParseCtx<'_>) -> Builder {
    let mut b = Builder::new();
    let dir = base_of(dir_of(ctx.path));
    match split_dir(dir) {
        Some((n, v)) => b.add(RawPkg::new(ECO, &n, &v, Relationship::Unknown)),
        None => b.fail(format!(
            "directory {dir:?} is not `<name>-<version>[-<hash>]`"
        )),
    }
    b
}

/// `name-1.2.3` or `name-1.2.3-<hex checksum>`.
fn split_dir(dir: &str) -> Option<(String, String)> {
    let parts: Vec<&str> = dir.split('-').collect();
    let is_version = |p: &str| {
        !p.is_empty()
            && p.split('.')
                .all(|s| !s.is_empty() && s.bytes().all(|c| c.is_ascii_digit()))
    };
    let at = (1..parts.len()).find(|&i| is_version(parts[i]))?;
    let tail = &parts[at + 1..];
    let tail_ok = tail.is_empty()
        || (tail.len() == 1
            && !tail[0].is_empty()
            && tail[0]
                .bytes()
                .all(|c| c.is_ascii_hexdigit() && !c.is_ascii_uppercase()));
    tail_ok.then(|| (parts[..at].join("-"), parts[at].to_owned()))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn requirement_forms() {
        assert_eq!(
            split_requirement("jester >= 0.5.0"),
            Some(("jester".into(), ">=0.5.0".into(), false))
        );
        assert_eq!(
            split_requirement("a == 1.0"),
            Some(("a".into(), "1.0".into(), true))
        );
        assert_eq!(
            split_requirement("b#head"),
            Some(("b".into(), "#head".into(), false))
        );
        assert_eq!(
            split_requirement("https://github.com/x/y.git"),
            Some(("y".into(), String::new(), false))
        );
        assert_eq!(split_requirement("  "), None);
    }

    #[test]
    fn install_directories() {
        assert_eq!(
            split_dir("jester-0.5.0-ab12cd"),
            Some(("jester".into(), "0.5.0".into()))
        );
        assert_eq!(
            split_dir("my-pkg-1.2"),
            Some(("my-pkg".into(), "1.2".into()))
        );
        assert_eq!(split_dir("nover"), None);
        assert_eq!(split_dir("x-1.0-ZZ"), None);
    }
}
