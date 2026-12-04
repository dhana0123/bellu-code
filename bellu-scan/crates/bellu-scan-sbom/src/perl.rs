//! Perl: `cpanfile`, `cpanfile.snapshot` (Carton) and the `META.json` /
//! `META.yml` that CPAN clients keep under `.cpan` (Req 11.15). Packages are
//! `cpan` purls: modules of a `cpanfile` by module name (`Foo::Bar`),
//! distributions of a snapshot or META file by distribution name (`Foo-Bar`).
use std::collections::HashSet;

use bellu_scan_finding::Relationship;
use serde_json::Value;

use crate::model::{Builder, ParseCtx, RawPkg};
use crate::util::{indent_of, parse_json_lenient, read_in_target, text_of};

const ECO: &str = "cpan";

/// Reads a top-level scalar of a META file by key.
type Lookup = Box<dyn Fn(&str) -> Option<String>>;

/// Removes a `#` comment that is not inside a quoted string.
fn strip_comment(line: &str) -> &str {
    let mut quote: Option<char> = None;
    for (i, c) in line.char_indices() {
        match (quote, c) {
            (Some(q), c) if c == q => quote = None,
            (None, '\'' | '"') => quote = Some(c),
            (None, '#') => return &line[..i],
            _ => {}
        }
    }
    line
}

/// The first quoted string or bare word/number of `s` and the rest after it.
fn next_arg(s: &str) -> Option<(String, &str)> {
    let s = s.trim_start_matches(|c: char| c.is_whitespace() || c == ',' || c == '(');
    let s = s.strip_prefix("=>").map_or(s, |r| r.trim_start());
    let first = s.chars().next()?;
    if first == '\'' || first == '"' {
        let body = &s[1..];
        let end = body.find(first)?;
        return Some((body[..end].to_owned(), &body[end + 1..]));
    }
    let end = s
        .find(|c: char| c.is_whitespace() || matches!(c, ',' | ';' | ')'))
        .unwrap_or(s.len());
    (end > 0).then(|| (s[..end].to_owned(), &s[end..]))
}

/// A CPAN version requirement: a bare version means "at least"; `0` means any.
fn requirement(v: &str) -> (String, bool) {
    let v = v.trim();
    if v.is_empty() || v == "0" || v == "0.0" {
        return (String::new(), true);
    }
    if let Some(exact) = v.strip_prefix("==")
        && !exact.trim().is_empty()
        && !exact.contains([',', '<', '>', '!'])
    {
        return (exact.trim().to_owned(), false);
    }
    let compact: String = v.chars().filter(|c| !c.is_whitespace()).collect();
    if compact.starts_with(|c: char| c.is_ascii_digit()) {
        return (format!(">={compact}"), true);
    }
    (compact, true)
}

pub fn parse_cpanfile(content: &[u8], _ctx: &ParseCtx<'_>) -> Builder {
    let text = text_of(content);
    let mut b = Builder::new();
    let mut dev = false;
    let mut open = false;
    for raw in text.lines() {
        let line = strip_comment(raw).trim();
        if line.is_empty() {
            continue;
        }
        if let Some(rest) = line.strip_prefix("on ") {
            let phase = next_arg(rest).map(|(p, _)| p).unwrap_or_default();
            dev = matches!(phase.as_str(), "test" | "develop");
            open = line.contains('{');
            continue;
        }
        if open && line.starts_with('}') {
            dev = false;
            open = false;
            continue;
        }
        let Some(rest) = line.strip_prefix("requires") else {
            continue;
        };
        if !rest.starts_with(|c: char| c.is_whitespace() || c == '\'' || c == '"' || c == '(') {
            continue;
        }
        let Some((name, rest)) = next_arg(rest) else {
            continue;
        };
        if name == "perl" || name.is_empty() {
            continue;
        }
        // The second argument is the version unless it is an option name.
        let version = match next_arg(rest) {
            Some((v, _))
                if v.starts_with(|c: char| {
                    c.is_ascii_digit() || matches!(c, '=' | '>' | '<' | '!')
                }) =>
            {
                v
            }
            _ => String::new(),
        };
        let (version, unpinned) = requirement(&version);
        b.add(
            RawPkg::new(ECO, &name, &version, Relationship::Direct)
                .unpinned(unpinned)
                .dev(dev),
        );
    }
    b
}

/// Splits `Moose-2.2015` or `Foo-Bar-v1.2.3` into name and version.
fn split_dist(s: &str) -> Option<(&str, &str)> {
    let mut at = None;
    for (i, _) in s.match_indices('-') {
        let rest = &s[i + 1..];
        let mut it = rest.chars();
        let first = it.next();
        let digit_after_v = first == Some('v') && it.next().is_some_and(|c| c.is_ascii_digit());
        if first.is_some_and(|c| c.is_ascii_digit()) || digit_after_v {
            at = Some(i);
        }
    }
    let i = at?;
    (i > 0).then(|| (&s[..i], &s[i + 1..]))
}

fn strip_archive(file: &str) -> &str {
    for ext in [".tar.gz", ".tar.bz2", ".tar.xz", ".tgz", ".zip"] {
        if let Some(s) = file.strip_suffix(ext) {
            return s;
        }
    }
    file
}

/// `cpanfile.snapshot`: one distribution per entry, edges from the modules a
/// distribution requires to the distribution that provides them. When a
/// sibling `cpanfile` exists, the distributions that provide its modules are
/// `direct` and the rest `transitive`.
pub fn parse_snapshot(content: &[u8], ctx: &ParseCtx<'_>) -> Builder {
    struct Dist {
        id: String,
        provides: Vec<String>,
        requires: Vec<String>,
    }
    let text = text_of(content);
    let mut b = Builder::new();
    let mut dists: Vec<Dist> = Vec::new();
    let mut in_dists = false;
    let mut section = "";
    let mut key: Option<(String, String)> = None;
    let mut cur: Option<Dist> = None;
    let mut saw_header = false;
    let flush = |cur: &mut Option<Dist>,
                 key: &mut Option<(String, String)>,
                 dists: &mut Vec<Dist>,
                 b: &mut Builder| {
        if let (Some(mut d), Some((name, version))) = (cur.take(), key.take()) {
            d.id = format!("{name}@{version}");
            b.add(RawPkg::new(ECO, &name, &version, Relationship::Unknown));
            dists.push(d);
        }
    };
    for line in text.lines() {
        if line.trim().is_empty() || line.trim_start().starts_with('#') {
            continue;
        }
        saw_header = true;
        let ind = indent_of(line);
        let t = line.trim();
        if ind == 0 {
            flush(&mut cur, &mut key, &mut dists, &mut b);
            in_dists = t == "DISTRIBUTIONS";
            continue;
        }
        if !in_dists {
            continue;
        }
        if ind == 2 {
            flush(&mut cur, &mut key, &mut dists, &mut b);
            section = "";
            // `Moose-2.2015`; replaced by the pathname when that is clearer.
            key = split_dist(t).map(|(n, v)| (n.to_owned(), v.to_owned()));
            cur = Some(Dist {
                id: String::new(),
                provides: Vec::new(),
                requires: Vec::new(),
            });
            continue;
        }
        if ind == 4 {
            if let Some(path) = t.strip_prefix("pathname:") {
                let file = path.trim().rsplit('/').next().unwrap_or("");
                if let Some((n, v)) = split_dist(strip_archive(file)) {
                    key = Some((n.to_owned(), v.to_owned()));
                }
                section = "";
            } else {
                section = t.trim_end_matches(':');
            }
            continue;
        }
        if let Some(d) = cur.as_mut() {
            let module = t.split_whitespace().next().unwrap_or("");
            match section {
                "provides" => d.provides.push(module.to_owned()),
                "requirements" if module != "perl" => d.requires.push(module.to_owned()),
                _ => {}
            }
        }
    }
    flush(&mut cur, &mut key, &mut dists, &mut b);
    if !saw_header {
        b.fail("empty cpanfile.snapshot");
        return b;
    }
    let provider = |module: &str| {
        dists
            .iter()
            .find(|d| d.provides.iter().any(|p| p == module))
            .map(|d| d.id.clone())
    };
    for d in &dists {
        for m in &d.requires {
            if let Some(to) = provider(m) {
                b.edge(&d.id, &to);
            }
        }
    }
    // Direct distributions come from the cpanfile next to the snapshot.
    let dir = crate::util::dir_of(ctx.path);
    let sibling = crate::util::join_rel(dir, "cpanfile");
    if let Ok(Some(bytes)) = read_in_target(ctx, &sibling) {
        let roots: HashSet<String> = parse_cpanfile(&bytes, ctx)
            .ids()
            .iter()
            .filter_map(|id| id.split_once('@').map(|(n, _)| n.to_owned()))
            .collect();
        let direct: Vec<String> = dists
            .iter()
            .filter(|d| d.provides.iter().any(|p| roots.contains(p)))
            .map(|d| d.id.clone())
            .collect();
        for id in direct {
            if let Some(p) = b.get_mut(&id) {
                p.rel = Relationship::Direct;
            }
        }
        let all: Vec<String> = dists.iter().map(|d| d.id.clone()).collect();
        for id in all {
            if let Some(p) = b.get_mut(&id)
                && p.rel == Relationship::Unknown
            {
                p.rel = Relationship::Transitive;
            }
        }
    }
    b
}

/// `META.json` or `META.yml` of a distribution kept by a CPAN client.
pub fn parse_meta(content: &[u8], ctx: &ParseCtx<'_>) -> Builder {
    let text = text_of(content);
    let mut b = Builder::new();
    let s: Lookup = if ctx.path.ends_with(".json") {
        let doc: Value = match parse_json_lenient(&text) {
            Ok((v, err)) => {
                if let Some(e) = err {
                    b.fail(e);
                }
                v
            }
            Err(e) => {
                b.fail(e);
                return b;
            }
        };
        Box::new(move |k| {
            doc.get(k)
                .and_then(|v| match v {
                    Value::String(s) => Some(s.clone()),
                    Value::Number(n) => Some(n.to_string()),
                    _ => None,
                })
                .filter(|s| !s.is_empty())
        })
    } else {
        // `version: 0.10` must stay `0.10`, which a YAML number would not:
        // read the top-level scalar lines as text.
        Box::new(move |k| {
            text.lines().find_map(|l| {
                let v = l.strip_prefix(k)?.strip_prefix(':')?.trim();
                let v = v.trim_matches(|c| c == '\'' || c == '"');
                (!v.is_empty()).then(|| v.to_owned())
            })
        })
    };
    match (s("name"), s("version")) {
        (Some(n), Some(v)) => b.add(RawPkg::new(ECO, &n, &v, Relationship::Unknown)),
        _ => b.warn("META file has no name and version"),
    }
    b
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn distribution_names() {
        assert_eq!(split_dist("Moose-2.2015"), Some(("Moose", "2.2015")));
        assert_eq!(split_dist("Foo-Bar-v1.2.3"), Some(("Foo-Bar", "v1.2.3")));
        assert_eq!(split_dist("Foo-2-Bar-1.0"), Some(("Foo-2-Bar", "1.0")));
        assert_eq!(split_dist("NoVersion"), None);
        assert_eq!(split_dist("-1.0"), None);
    }

    #[test]
    fn requirements() {
        assert_eq!(requirement("0"), (String::new(), true));
        assert_eq!(requirement("1.2"), (">=1.2".to_owned(), true));
        assert_eq!(requirement("== 1.2"), ("1.2".to_owned(), false));
        assert_eq!(requirement(">= 1, < 2"), (">=1,<2".to_owned(), true));
    }

    #[test]
    fn comments_inside_quotes_stay() {
        assert_eq!(strip_comment("requires 'A#B'; # c"), "requires 'A#B'; ");
    }
}
