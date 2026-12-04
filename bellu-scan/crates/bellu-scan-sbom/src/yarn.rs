//! Yarn classic and Berry `yarn.lock` (Req 11.1).
use std::collections::HashMap;

use bellu_scan_finding::Relationship;
use serde_json::Value as Json;
use serde_yaml_ng::Value;

use crate::model::{Builder, ParseCtx, RawPkg};
use crate::util::{dir_of, join_rel, parse_json_lenient, read_in_target, text_of};

const ECO: &str = "npm";

/// One lock entry before it becomes a package.
struct Entry {
    specs: Vec<String>,
    name: String,
    version: String,
    deps: Vec<(String, String)>,
}

/// `name` and `range` of a `name@range` spec. Aliases (`alias@npm:real@1.2.3`)
/// give the real name.
fn split_spec(spec: &str) -> Option<(String, String)> {
    let spec = spec.trim().trim_matches('"');
    let at = spec.char_indices().skip(1).find(|(_, c)| *c == '@')?.0;
    let (name, range) = (&spec[..at], &spec[at + 1..]);
    if let Some(rest) = range.strip_prefix("npm:")
        && let Some((n, _)) = split_spec(rest)
    {
        return Some((n, range.to_owned()));
    }
    Some((name.to_owned(), range.to_owned()))
}

pub fn parse_lock(content: &[u8], ctx: &ParseCtx<'_>) -> Builder {
    let text = text_of(content);
    let mut b = Builder::new();
    let berry = text.lines().any(|l| l.starts_with("__metadata:"));
    let entries = if berry {
        parse_berry(&text, &mut b)
    } else {
        parse_classic(&text, &mut b)
    };
    // spec -> id, and package ids.
    let mut spec_id: HashMap<String, String> = HashMap::new();
    for e in &entries {
        let id = format!("{}@{}", e.name, e.version);
        for s in &e.specs {
            spec_id.insert(s.clone(), id.clone());
            // `alias@npm:real@^1` also answers to `real@^1`.
            if let Some((_, range)) = s.split_once('@').filter(|(n, _)| !n.is_empty())
                && let Some(real) = range.strip_prefix("npm:")
                && real.contains('@')
            {
                spec_id.entry(real.to_owned()).or_insert_with(|| id.clone());
            }
        }
    }
    // Direct and dev information from the sibling package.json.
    let manifest = sibling_manifest(ctx);
    let default_rel = if manifest.is_some() {
        Relationship::Transitive
    } else {
        Relationship::Unknown
    };
    for e in &entries {
        let unpinned = !e.version.chars().next().is_some_and(|c| c.is_ascii_digit());
        b.add(RawPkg::new(ECO, &e.name, &e.version, default_rel).unpinned(unpinned));
    }
    for e in &entries {
        let from = format!("{}@{}", e.name, e.version);
        for (n, range) in &e.deps {
            let to = spec_id
                .get(&format!("{n}@{range}"))
                .or_else(|| spec_id.get(&format!("{n}@npm:{range}")));
            if let Some(to) = to {
                b.edge(&from, to);
            }
        }
    }
    if let Some((prod, dev)) = manifest {
        let mut prod_ids = Vec::new();
        for (n, r) in &prod {
            if let Some(id) = lookup(&spec_id, n, r) {
                if let Some(p) = b.get_mut(&id) {
                    p.rel = Relationship::Direct;
                }
                prod_ids.push(id);
            }
        }
        for (n, r) in &dev {
            if let Some(id) = lookup(&spec_id, n, r)
                && let Some(p) = b.get_mut(&id)
            {
                p.rel = Relationship::Direct;
            }
        }
        b.mark_dev_unreachable(&prod_ids);
    }
    b
}

fn lookup(spec_id: &HashMap<String, String>, n: &str, r: &str) -> Option<String> {
    spec_id
        .get(&format!("{n}@{r}"))
        .or_else(|| spec_id.get(&format!("{n}@npm:{r}")))
        .cloned()
}

/// Production and dev dependency (name, range) lists of the sibling
/// `package.json`, if there is one.
#[allow(clippy::type_complexity)]
fn sibling_manifest(ctx: &ParseCtx<'_>) -> Option<(Vec<(String, String)>, Vec<(String, String)>)> {
    let rel = join_rel(dir_of(ctx.path), "package.json");
    let bytes = read_in_target(ctx, &rel).ok()??;
    let (v, _) = parse_json_lenient(&text_of(&bytes)).ok()?;
    let list = |keys: &[&str]| -> Vec<(String, String)> {
        let mut out = Vec::new();
        for k in keys {
            if let Some(o) = v.get(*k).and_then(Json::as_object) {
                for (n, r) in o {
                    if let Some(r) = r.as_str() {
                        out.push((n.clone(), r.to_owned()));
                    }
                }
            }
        }
        out
    };
    Some((
        list(&["dependencies", "optionalDependencies"]),
        list(&["devDependencies", "peerDependencies"]),
    ))
}

fn unquote(s: &str) -> &str {
    s.trim().trim_matches('"')
}

fn parse_classic(text: &str, b: &mut Builder) -> Vec<Entry> {
    let mut out: Vec<Entry> = Vec::new();
    let mut cur: Option<Entry> = None;
    let mut in_deps = false;
    let flush = |cur: &mut Option<Entry>, out: &mut Vec<Entry>| {
        if let Some(e) = cur.take()
            && !e.version.is_empty()
        {
            out.push(e);
        }
    };
    for line in text.lines() {
        if line.trim().is_empty() {
            flush(&mut cur, &mut out);
            in_deps = false;
            continue;
        }
        if line.trim_start().starts_with('#') {
            continue;
        }
        let indent = line.len() - line.trim_start().len();
        if indent == 0 {
            flush(&mut cur, &mut out);
            in_deps = false;
            let header = line.trim_end().trim_end_matches(':');
            let specs: Vec<String> = header
                .split(',')
                .map(|s| unquote(s).to_owned())
                .filter(|s| !s.is_empty())
                .collect();
            let Some(first) = specs.first().and_then(|s| split_spec(s)) else {
                b.fail(format!("unrecognized yarn.lock header: {}", line.trim()));
                continue;
            };
            cur = Some(Entry {
                specs,
                name: first.0,
                version: String::new(),
                deps: Vec::new(),
            });
        } else if let Some(e) = cur.as_mut() {
            let t = line.trim();
            if indent == 2 {
                in_deps = t == "dependencies:" || t == "optionalDependencies:";
                if let Some(v) = t.strip_prefix("version ") {
                    e.version = unquote(v).to_owned();
                }
            } else if indent >= 4
                && in_deps
                && let Some((n, r)) = t.split_once(' ')
            {
                e.deps.push((unquote(n).to_owned(), unquote(r).to_owned()));
            }
        }
    }
    flush(&mut cur, &mut out);
    out
}

fn parse_berry(text: &str, b: &mut Builder) -> Vec<Entry> {
    let mut out = Vec::new();
    for block in text.split("\n\n") {
        let trimmed = block.trim();
        if trimmed.is_empty() || trimmed.starts_with("__metadata:") {
            continue;
        }
        // Skip comment-only blocks and strip leading comment lines.
        let body: String = block
            .lines()
            .filter(|l| !l.starts_with('#'))
            .collect::<Vec<_>>()
            .join("\n");
        if body.trim().is_empty() {
            continue;
        }
        if body.starts_with("__metadata:") {
            continue;
        }
        let doc: Value = match serde_yaml_ng::from_str(&body) {
            Ok(v) => v,
            Err(e) => {
                b.fail(e.to_string());
                break;
            }
        };
        let Some(map) = doc.as_mapping() else {
            continue;
        };
        for (k, v) in map {
            let Some(key) = k.as_str() else { continue };
            let resolution = v.get("resolution").and_then(Value::as_str).unwrap_or("");
            if resolution.contains("@workspace:") || key.contains("@workspace:") {
                continue;
            }
            let specs: Vec<String> = key.split(',').map(|s| unquote(s).to_owned()).collect();
            let name = split_spec(resolution)
                .or_else(|| specs.first().and_then(|s| split_spec(s)))
                .map(|(n, _)| n);
            let version = v.get("version").and_then(|x| match x {
                Value::String(s) => Some(s.clone()),
                Value::Number(n) => Some(n.to_string()),
                _ => None,
            });
            let (Some(name), Some(version)) = (name, version) else {
                continue;
            };
            let mut deps = Vec::new();
            for section in ["dependencies"] {
                if let Some(m) = v.get(section).and_then(Value::as_mapping) {
                    for (n, r) in m {
                        if let (Some(n), Some(r)) = (n.as_str(), r.as_str()) {
                            deps.push((n.to_owned(), r.to_owned()));
                        }
                    }
                }
            }
            out.push(Entry {
                specs,
                name,
                version,
                deps,
            });
        }
    }
    out
}

#[cfg(test)]
mod tests {
    use super::*;

    fn ctx() -> ParseCtx<'static> {
        ParseCtx {
            path: "yarn.lock",
            root: None,
            max_file_size: 1 << 20,
        }
    }

    #[test]
    fn classic_multi_spec_alias_and_eof() {
        let t = "# yarn lockfile v1\n\n\"@a/b@^1.0.0\", \"@a/b@^1.2.0\":\n  version \"1.2.3\"\n  dependencies:\n    c \"^2.0.0\"\n\nalias@npm:c@^2.0.0:\n  version \"2.0.1\"";
        let p = parse_lock(t.as_bytes(), &ctx()).finish("yarn.lock");
        assert_eq!(p.packages.len(), 2);
        assert_eq!(p.packages[0].name, "@a/b");
        assert_eq!(p.packages[1].name, "c");
        assert_eq!(p.dependencies.len(), 1);
    }

    #[test]
    fn berry_blocks() {
        let t = "__metadata:\n  version: 6\n\n\"a@npm:^1.0.0\":\n  version: 1.0.0\n  resolution: \"a@npm:1.0.0\"\n  dependencies:\n    b: ^2.0.0\n\n\"b@npm:^2.0.0\":\n  version: 2.0.0\n  resolution: \"b@npm:2.0.0\"\n\n\"root@workspace:.\":\n  version: 0.0.0-use.local\n  resolution: \"root@workspace:.\"\n";
        let p = parse_lock(t.as_bytes(), &ctx()).finish("yarn.lock");
        assert_eq!(p.packages.len(), 2);
        assert_eq!(p.dependencies.len(), 1);
    }
}
