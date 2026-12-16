//! Bun `bun.lock` (JSONC text lockfile; Req 11.1).
use std::collections::HashMap;

use bellu_scan_finding::Relationship;
use serde_json::Value;

use crate::model::{Builder, ParseCtx, RawPkg};
use crate::util::{parse_json_lenient, strip_jsonc, text_of};

const ECO: &str = "npm";

/// `(name, version)` from an ident such as `@a/b@1.2.3` or
/// `alias@npm:real@1.2.3`.
fn split_ident(ident: &str) -> Option<(String, String)> {
    let at = ident.char_indices().skip(1).find(|(_, c)| *c == '@')?.0;
    let (name, rest) = (&ident[..at], &ident[at + 1..]);
    if let Some(r) = rest.strip_prefix("npm:") {
        return Some(split_ident(r).unwrap_or_else(|| (name.to_owned(), r.to_owned())));
    }
    Some((name.to_owned(), rest.to_owned()))
}

/// The install key of the package that nests `key` (`a/b` -> `a`,
/// `@s/a/@t/b` -> `@s/a`).
fn parent_scope(key: &str) -> String {
    let mut groups: Vec<String> = Vec::new();
    let mut it = key.split('/');
    while let Some(seg) = it.next() {
        if seg.starts_with('@')
            && let Some(next) = it.next()
        {
            groups.push(format!("{seg}/{next}"));
        } else {
            groups.push(seg.to_owned());
        }
    }
    groups.pop();
    groups.join("/")
}

pub fn parse_lock(content: &[u8], _ctx: &ParseCtx<'_>) -> Builder {
    let mut b = Builder::new();
    let (v, err) = match parse_json_lenient(&strip_jsonc(&text_of(content))) {
        Ok(x) => x,
        Err(e) => {
            b.fail(e);
            return b;
        }
    };
    if let Some(e) = err {
        b.fail(e);
    }
    let Some(packages) = v.get("packages").and_then(Value::as_object) else {
        return b;
    };
    // install key -> id
    let mut key_id: HashMap<&str, String> = HashMap::new();
    for (key, entry) in packages {
        let Some(ident) = entry.get(0).and_then(Value::as_str) else {
            continue;
        };
        if ident.contains("@workspace:") {
            continue;
        }
        let Some((name, version)) = split_ident(ident) else {
            continue;
        };
        let unpinned = !version.chars().next().is_some_and(|c| c.is_ascii_digit());
        let pkg = RawPkg::new(ECO, &name, &version, Relationship::Transitive).unpinned(unpinned);
        key_id.insert(key.as_str(), pkg.id.clone());
        b.add(pkg);
    }
    let resolve = |from_key: &str, dep: &str| -> Option<&str> {
        let mut scope = from_key.to_owned();
        loop {
            let cand = if scope.is_empty() {
                dep.to_owned()
            } else {
                format!("{scope}/{dep}")
            };
            if let Some((k, _)) = packages.get_key_value(&cand) {
                return Some(k.as_str());
            }
            if scope.is_empty() {
                return None;
            }
            scope = parent_scope(&scope);
        }
    };
    for (key, entry) in packages {
        let Some(from) = key_id.get(key.as_str()) else {
            continue;
        };
        let Some(meta) = entry.get(2) else { continue };
        for section in ["dependencies", "optionalDependencies", "peerDependencies"] {
            if let Some(m) = meta.get(section).and_then(Value::as_object) {
                for dep in m.keys() {
                    if let Some(k) = resolve(key, dep)
                        && let Some(to) = key_id.get(k)
                    {
                        b.edge(from, to);
                    }
                }
            }
        }
    }
    let mut prod: Vec<String> = Vec::new();
    if let Some(ws) = v.get("workspaces").and_then(Value::as_object) {
        for w in ws.values() {
            for (section, dev) in [
                ("dependencies", false),
                ("optionalDependencies", false),
                ("devDependencies", true),
                ("peerDependencies", true),
            ] {
                let Some(m) = w.get(section).and_then(Value::as_object) else {
                    continue;
                };
                for dep in m.keys() {
                    if let Some(id) = key_id.get(dep.as_str()) {
                        if let Some(p) = b.get_mut(id) {
                            p.rel = Relationship::Direct;
                        }
                        if !dev {
                            prod.push(id.clone());
                        }
                    }
                }
            }
        }
        b.mark_dev_unreachable(&prod);
    }
    b
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn jsonc_lock() {
        let t = r#"{
  "lockfileVersion": 1,
  "workspaces": { "": { "name": "x", "dependencies": { "a": "^1" }, "devDependencies": { "d": "1" } } },
  "packages": {
    "a": ["a@1.0.0", "", { "dependencies": { "b": "^2" } }, "sha"],
    "b": ["b@2.0.0", "", {}, "sha"],
    "d": ["d@1.0.0", "", {}, "sha"],
  }
}"#;
        let ctx = ParseCtx {
            path: "bun.lock",
            root: None,
            max_file_size: 1 << 20,
        };
        let p = parse_lock(t.as_bytes(), &ctx).finish("bun.lock");
        assert_eq!(p.packages.len(), 3);
        assert_eq!(p.dependencies.len(), 1);
        let d = p.packages.iter().find(|x| x.name == "d").unwrap();
        assert!(d.tags.contains(&"dev".to_owned()));
        assert_eq!(d.relationship, Relationship::Direct);
    }
}
