//! Go: `go.mod` and `go.sum` (Req 11.3). Go binaries are in `binary.rs`.
use std::collections::{BTreeMap, HashSet};

use bellu_scan_finding::Relationship;

use crate::model::{Builder, ParseCtx, RawPkg};
use crate::util::{dir_of, join_rel, read_in_target, text_of};

const ECO: &str = "golang";

#[derive(Debug)]
struct Require {
    path: String,
    version: String,
    indirect: bool,
}

#[derive(Debug)]
struct Replace {
    old: String,
    old_version: Option<String>,
    new: String,
    new_version: Option<String>,
}

/// Compares `v1.2.3`-style versions numerically on the leading numbers.
fn version_key(v: &str) -> (Vec<u64>, bool, String) {
    let core = v.trim_start_matches('v');
    let (num, pre) = match core.split_once('-') {
        Some((n, p)) => (n, Some(p)),
        None => (core, None),
    };
    let nums = num
        .split('+')
        .next()
        .unwrap_or("")
        .split('.')
        .map(|p| p.parse::<u64>().unwrap_or(0))
        .collect();
    // A release sorts after its pre-releases.
    (nums, pre.is_none(), pre.unwrap_or("").to_owned())
}

fn strip_comment(line: &str) -> (&str, bool) {
    match line.find("//") {
        Some(i) => (
            line[..i].trim(),
            line[i + 2..].trim().starts_with("indirect"),
        ),
        None => (line.trim(), false),
    }
}

fn unquote(s: &str) -> &str {
    s.trim().trim_matches(['"', '`'])
}

pub fn parse_go_mod(content: &[u8], ctx: &ParseCtx<'_>) -> Builder {
    let text = text_of(content);
    let mut b = Builder::new();
    let mut requires: Vec<Require> = Vec::new();
    let mut replaces: Vec<Replace> = Vec::new();
    let mut excludes: HashSet<(String, String)> = HashSet::new();
    let mut go_version: Option<String> = None;
    let mut block: Option<String> = None;
    for (i, raw) in text.lines().enumerate() {
        let (line, indirect) = strip_comment(raw);
        if line.is_empty() {
            continue;
        }
        if let Some(kind) = &block {
            if line == ")" {
                block = None;
                continue;
            }
            let kind = kind.clone();
            handle_directive(
                &kind,
                line,
                indirect,
                i + 1,
                &mut requires,
                &mut replaces,
                &mut excludes,
                &mut b,
            );
            continue;
        }
        let (word, rest) = line.split_once(char::is_whitespace).unwrap_or((line, ""));
        let rest = rest.trim();
        if rest == "(" {
            block = Some(word.to_owned());
            continue;
        }
        if word == "go" {
            go_version = Some(rest.to_owned());
            continue;
        }
        handle_directive(
            word,
            rest,
            indirect,
            i + 1,
            &mut requires,
            &mut replaces,
            &mut excludes,
            &mut b,
        );
    }
    if let Some(k) = block {
        b.fail(format!("go.mod: unterminated `{k} (` block"));
    }
    // Go below 1.17 does not list indirect requirements: skip them here and
    // recover them from go.sum.
    let old_go = go_version.as_deref().is_none_or(|v| {
        let mut it = v.split('.');
        let major: u32 = it.next().and_then(|x| x.parse().ok()).unwrap_or(1);
        let minor: u32 = it.next().and_then(|x| x.parse().ok()).unwrap_or(0);
        (major, minor) < (1, 17)
    });
    let mut have: HashSet<String> = HashSet::new();
    for r in &requires {
        if old_go && r.indirect {
            continue;
        }
        if excludes.contains(&(r.path.clone(), r.version.clone())) {
            continue;
        }
        let (path, version) = apply_replace(&r.path, &r.version, &replaces);
        have.insert(r.path.clone());
        let rel = if r.indirect {
            Relationship::Transitive
        } else {
            Relationship::Direct
        };
        b.add(RawPkg::new(ECO, &path, &version, rel));
    }
    if old_go {
        let sum = join_rel(dir_of(ctx.path), "go.sum");
        match read_in_target(ctx, &sum) {
            Ok(Some(bytes)) => {
                for (path, version) in highest_per_module(&text_of(&bytes)) {
                    if have.contains(&path) || excludes.contains(&(path.clone(), version.clone())) {
                        continue;
                    }
                    let (p, v) = apply_replace(&path, &version, &replaces);
                    b.add(RawPkg::new(ECO, &p, &v, Relationship::Transitive));
                }
            }
            Ok(None) => {}
            Err(e) => b.warn(e),
        }
    }
    b
}

#[allow(clippy::too_many_arguments)]
fn handle_directive(
    word: &str,
    rest: &str,
    indirect: bool,
    line_no: usize,
    requires: &mut Vec<Require>,
    replaces: &mut Vec<Replace>,
    excludes: &mut HashSet<(String, String)>,
    b: &mut Builder,
) {
    let fields: Vec<&str> = rest.split_whitespace().collect();
    match word {
        "require" => match fields.as_slice() {
            [path, version, ..] => requires.push(Require {
                path: unquote(path).to_owned(),
                version: unquote(version).to_owned(),
                indirect,
            }),
            _ => b.fail(format!("go.mod:{line_no}: malformed require")),
        },
        "exclude" => {
            if let [path, version, ..] = fields.as_slice() {
                excludes.insert((unquote(path).to_owned(), unquote(version).to_owned()));
            }
        }
        "replace" => {
            let Some(arrow) = fields.iter().position(|f| *f == "=>") else {
                b.fail(format!("go.mod:{line_no}: malformed replace"));
                return;
            };
            let (left, right) = (&fields[..arrow], &fields[arrow + 1..]);
            let (Some(old), Some(new)) = (left.first(), right.first()) else {
                b.fail(format!("go.mod:{line_no}: malformed replace"));
                return;
            };
            replaces.push(Replace {
                old: unquote(old).to_owned(),
                old_version: left.get(1).map(|v| unquote(v).to_owned()),
                new: unquote(new).to_owned(),
                new_version: right.get(1).map(|v| unquote(v).to_owned()),
            });
        }
        _ => {}
    }
}

/// A replace without a left version covers every version; with one, only
/// that version. A local path target keeps the original module.
fn apply_replace(path: &str, version: &str, replaces: &[Replace]) -> (String, String) {
    for r in replaces {
        if r.old != path {
            continue;
        }
        if let Some(ov) = &r.old_version
            && ov != version
        {
            continue;
        }
        let local = r.new.starts_with("./") || r.new.starts_with("../") || r.new.starts_with('/');
        if local {
            return (path.to_owned(), version.to_owned());
        }
        if let Some(nv) = &r.new_version {
            return (r.new.clone(), nv.clone());
        }
    }
    (path.to_owned(), version.to_owned())
}

/// The highest version per module of a go.sum text.
fn highest_per_module(text: &str) -> BTreeMap<String, String> {
    let mut best: BTreeMap<String, String> = BTreeMap::new();
    for line in text.lines() {
        let mut f = line.split_whitespace();
        let (Some(path), Some(ver)) = (f.next(), f.next()) else {
            continue;
        };
        let ver = ver.strip_suffix("/go.mod").unwrap_or(ver);
        match best.get(path) {
            Some(old) if version_key(old) >= version_key(ver) => {}
            _ => {
                best.insert(path.to_owned(), ver.to_owned());
            }
        }
    }
    best
}

/// `go.sum`: modules whose source archive hash is listed. Relationship is
/// unknown because go.sum has no graph.
pub fn parse_go_sum(content: &[u8], _ctx: &ParseCtx<'_>) -> Builder {
    let text = text_of(content);
    let mut b = Builder::new();
    let mut zip_lines: Vec<(String, String)> = Vec::new();
    for (i, line) in text.lines().enumerate() {
        if line.trim().is_empty() {
            continue;
        }
        let f: Vec<&str> = line.split_whitespace().collect();
        let [path, ver, hash] = f.as_slice() else {
            b.fail(format!("go.sum:{}: malformed line", i + 1));
            continue;
        };
        if !hash.starts_with("h1:") {
            b.fail(format!("go.sum:{}: malformed hash", i + 1));
            continue;
        }
        // `/go.mod` lines record modules only read for their requirements.
        if !ver.ends_with("/go.mod") {
            zip_lines.push(((*path).to_owned(), (*ver).to_owned()));
        }
    }
    for (p, v) in zip_lines {
        b.add(RawPkg::new(ECO, &p, &v, Relationship::Unknown));
    }
    b
}

#[cfg(test)]
mod tests {
    use super::*;

    fn ctx() -> ParseCtx<'static> {
        ParseCtx {
            path: "go.mod",
            root: None,
            max_file_size: 1 << 20,
        }
    }

    #[test]
    fn requires_replace_exclude() {
        let t = "module m\n\ngo 1.21\n\nrequire (\n\ta.io/x v1.0.0\n\tb.io/y v2.0.0 // indirect\n\tc.io/z v3.0.0\n)\nreplace a.io/x => d.io/x v1.5.0\nexclude c.io/z v3.0.0\n";
        let p = parse_go_mod(t.as_bytes(), &ctx()).finish("go.mod");
        let names: Vec<_> = p
            .packages
            .iter()
            .map(|x| (&x.name[..], &x.version[..]))
            .collect();
        assert_eq!(names, vec![("d.io/x", "v1.5.0"), ("b.io/y", "v2.0.0")]);
    }

    #[test]
    fn unterminated_block_is_error_with_prefix() {
        let t = "module m\ngo 1.21\nrequire (\n a.io/x v1.0.0\n";
        let b = parse_go_mod(t.as_bytes(), &ctx());
        assert!(b.error.is_some());
        assert_eq!(b.finish("go.mod").packages.len(), 1);
    }
}
