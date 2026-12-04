//! npm: `package-lock.json`, `npm-shrinkwrap.json` (lock versions 1 to 3) and
//! `package.json` (Req 11.1, 11.7).
use std::collections::HashMap;

use bellu_scan_finding::Relationship;
use serde_json::{Map, Value};

use crate::model::{Builder, ParseCtx, RawPkg};
use crate::util::{is_exact_version, parse_json_lenient, text_of};

const ECO: &str = "npm";
const NM: &str = "node_modules/";

fn str_of<'a>(v: &'a Value, key: &str) -> Option<&'a str> {
    v.get(key).and_then(Value::as_str)
}

fn flag(v: &Value, key: &str) -> bool {
    v.get(key).and_then(Value::as_bool).unwrap_or(false)
}

/// Licenses as the lockfile declares them. Odd shapes give no license.
fn licenses_of(v: &Value) -> Vec<String> {
    let one = |x: &Value| -> Option<String> {
        match x {
            Value::String(s) if !s.trim().is_empty() => Some(s.trim().to_owned()),
            Value::Object(o) => o
                .get("type")
                .and_then(Value::as_str)
                .map(|s| s.trim().to_owned()),
            _ => None,
        }
    };
    match v.get("license") {
        Some(Value::Array(a)) => a.iter().filter_map(one).collect(),
        Some(x) => one(x).into_iter().collect(),
        None => Vec::new(),
    }
}

/// `real@1.2.3` from an `npm:` alias spec.
fn alias_target(spec: &str) -> Option<(String, String)> {
    let rest = spec.strip_prefix("npm:")?;
    let at = rest.char_indices().skip(1).find(|(_, c)| *c == '@')?.0;
    Some((rest[..at].to_owned(), rest[at + 1..].to_owned()))
}

fn commit_of(url: &str) -> Option<&str> {
    let (_, frag) = url.rsplit_once('#')?;
    (frag.len() >= 7 && frag.chars().all(|c| c.is_ascii_hexdigit())).then_some(frag)
}

fn is_gitish(s: &str) -> bool {
    s.starts_with("git+")
        || s.starts_with("git:")
        || s.starts_with("github:")
        || s.starts_with("gitlab:")
        || s.starts_with("bitbucket:")
        || s.contains("://github.com/")
}

/// Version and unpinned flag of a lock entry. `None` when the entry has no
/// usable version information at all.
fn version_of(entry: &Value) -> Option<(String, bool)> {
    let version = str_of(entry, "version");
    let resolved = str_of(entry, "resolved");
    if let Some(r) = resolved
        && is_gitish(r)
        && let Some(c) = commit_of(r)
    {
        return Some((c.to_owned(), false));
    }
    match version {
        Some(v) if v.starts_with("file:") || v.starts_with("link:") => Some((String::new(), true)),
        Some(v) if is_gitish(v) || v.contains("://") => match commit_of(v) {
            Some(c) => Some((c.to_owned(), false)),
            None => Some((v.to_owned(), true)),
        },
        Some(v) => Some((v.to_owned(), false)),
        None => match resolved {
            Some(r) if r.starts_with("file:") => Some((String::new(), true)),
            _ => None,
        },
    }
}

pub fn parse_lock(content: &[u8], _ctx: &ParseCtx<'_>) -> Builder {
    let mut b = Builder::new();
    let (v, err) = match parse_json_lenient(&text_of(content)) {
        Ok(x) => x,
        Err(e) => {
            b.fail(e);
            return b;
        }
    };
    if let Some(e) = err {
        b.fail(e);
    }
    if let Some(pk) = v.get("packages").and_then(Value::as_object) {
        parse_v2(pk, &mut b);
    } else if let Some(deps) = v.get("dependencies").and_then(Value::as_object) {
        parse_v1(deps, &mut b);
    }
    b
}

fn name_from_key(key: &str) -> Option<&str> {
    key.rfind(NM).map(|i| &key[i + NM.len()..])
}

fn parent_key(base: &str) -> String {
    match base.rfind(NM) {
        Some(i) => base[..i].trim_end_matches('/').to_owned(),
        None => String::new(),
    }
}

/// Node-style resolution of `dep` from the package at `base`.
fn resolve(packages: &Map<String, Value>, base: &str, dep: &str) -> Option<String> {
    let mut base = base.to_owned();
    loop {
        let cand = if base.is_empty() {
            format!("{NM}{dep}")
        } else {
            format!("{base}/{NM}{dep}")
        };
        if packages.contains_key(&cand) {
            return Some(cand);
        }
        if base.is_empty() {
            return None;
        }
        base = parent_key(&base);
    }
}

fn dep_names<'a>(entry: &'a Value, sections: &[&str]) -> Vec<&'a str> {
    let mut out = Vec::new();
    for s in sections {
        if let Some(o) = entry.get(*s).and_then(Value::as_object) {
            out.extend(o.keys().map(String::as_str));
        }
    }
    out
}

fn parse_v2(packages: &Map<String, Value>, b: &mut Builder) {
    let root = packages.get("");
    // link key -> target key
    let mut link_target: HashMap<&str, &str> = HashMap::new();
    // target key -> link key (the install path of a workspace member)
    let mut target_link: HashMap<&str, &str> = HashMap::new();
    for (key, entry) in packages {
        if key.is_empty() || !flag(entry, "link") {
            continue;
        }
        let resolved = str_of(entry, "resolved").unwrap_or("");
        match packages.get_key_value(resolved) {
            Some((tk, _)) if !resolved.is_empty() => {
                link_target.insert(key.as_str(), tk.as_str());
                target_link.entry(tk.as_str()).or_insert(key.as_str());
            }
            _ => b.warn(format!("{key}: broken link, entry skipped")),
        }
    }
    let default_rel = if root.is_some() {
        Relationship::Transitive
    } else {
        Relationship::Unknown
    };
    let mut key_id: HashMap<&str, String> = HashMap::new();
    for (key, entry) in packages {
        if key.is_empty() || link_target.contains_key(key.as_str()) || flag(entry, "link") {
            continue;
        }
        let name = str_of(entry, "name")
            .map(str::to_owned)
            .or_else(|| {
                target_link
                    .get(key.as_str())
                    .and_then(|l| name_from_key(l))
                    .map(str::to_owned)
            })
            .or_else(|| name_from_key(key).map(str::to_owned))
            .unwrap_or_else(|| key.rsplit('/').next().unwrap_or(key).to_owned());
        if name.is_empty() {
            continue;
        }
        let Some((version, unpinned)) = version_of(entry) else {
            continue;
        };
        let pkg = RawPkg::new(ECO, &name, &version, default_rel)
            .unpinned(unpinned)
            .dev(flag(entry, "dev"))
            .licenses(licenses_of(entry));
        key_id.insert(key.as_str(), pkg.id.clone());
        b.add(pkg);
    }
    for (l, t) in &link_target {
        if let Some(id) = key_id.get(t).cloned() {
            key_id.insert(l, id);
        }
    }
    if let Some(root) = root {
        let mut direct: Vec<String> = Vec::new();
        let names = dep_names(
            root,
            &[
                "dependencies",
                "optionalDependencies",
                "devDependencies",
                "peerDependencies",
            ],
        );
        for n in names {
            if let Some(k) = resolve(packages, "", n)
                && let Some(id) = key_id.get(k.as_str())
            {
                direct.push(id.clone());
            }
        }
        // Root-level links (workspace members, `file:` deps) are direct.
        for l in link_target.keys() {
            if name_from_key(l).is_some_and(|n| format!("{NM}{n}") == *l)
                && let Some(id) = key_id.get(l)
            {
                direct.push(id.clone());
            }
        }
        for id in direct {
            if let Some(p) = b.get_mut(&id) {
                p.rel = Relationship::Direct;
            }
        }
    }
    for (key, entry) in packages {
        if key.is_empty() || flag(entry, "link") {
            continue;
        }
        let Some(from) = key_id.get(key.as_str()) else {
            continue;
        };
        for dep in dep_names(
            entry,
            &["dependencies", "optionalDependencies", "peerDependencies"],
        ) {
            if let Some(k) = resolve(packages, key, dep)
                && let Some(to) = key_id.get(k.as_str())
            {
                b.edge(from, to);
            }
        }
    }
}

type Scope = HashMap<String, String>;

/// Name and version of a v1 entry (`npm:` aliases take the real name).
fn v1_identity(name: &str, entry: &Value) -> Option<(String, String, bool)> {
    if let Some(spec) = str_of(entry, "version")
        && let Some((real, ver)) = alias_target(spec)
    {
        return Some((real, ver, false));
    }
    let (v, unpinned) = version_of(entry)?;
    Some((name.to_owned(), v, unpinned))
}

fn v1_scope(deps: &Map<String, Value>) -> Scope {
    deps.iter()
        .filter_map(|(n, e)| {
            v1_identity(n, e).map(|(name, v, _)| (n.clone(), format!("{name}@{v}")))
        })
        .collect()
}

fn parse_v1(deps: &Map<String, Value>, b: &mut Builder) {
    walk_v1(deps, &[], b, 0);
}

fn walk_v1(deps: &Map<String, Value>, parents: &[&Scope], b: &mut Builder, depth: usize) {
    if depth > 64 {
        b.fail("dependency tree is nested deeper than 64 levels");
        return;
    }
    let level = v1_scope(deps);
    let mut chain: Vec<&Scope> = parents.to_vec();
    chain.push(&level);
    for (name, entry) in deps {
        let Some((real, ver, unpinned)) = v1_identity(name, entry) else {
            continue;
        };
        let pkg = RawPkg::new(ECO, &real, &ver, Relationship::Unknown)
            .unpinned(unpinned)
            .dev(flag(entry, "dev"))
            .licenses(licenses_of(entry));
        let from = pkg.id.clone();
        b.add(pkg);
        let nested = entry.get("dependencies").and_then(Value::as_object);
        let nested_scope = nested.map(v1_scope).unwrap_or_default();
        if let Some(req) = entry.get("requires").and_then(Value::as_object) {
            for dep in req.keys() {
                let to = nested_scope
                    .get(dep)
                    .or_else(|| chain.iter().rev().find_map(|s| s.get(dep)));
                if let Some(to) = to {
                    b.edge(&from, to);
                }
            }
        }
        if let Some(n) = nested {
            walk_v1(n, &chain, b, depth + 1);
        }
    }
}

/// `package.json`: declared dependencies, version as written (Req 11.7).
pub fn parse_package_json(content: &[u8], _ctx: &ParseCtx<'_>) -> Builder {
    let mut b = Builder::new();
    let (v, err) = match parse_json_lenient(&text_of(content)) {
        Ok(x) => x,
        Err(e) => {
            b.fail(e);
            return b;
        }
    };
    if let Some(e) = err {
        b.fail(e);
    }
    for (section, dev) in [
        ("dependencies", false),
        ("optionalDependencies", false),
        ("devDependencies", true),
    ] {
        let Some(o) = v.get(section).and_then(Value::as_object) else {
            continue;
        };
        for (name, spec) in o {
            let Some(spec) = spec.as_str() else { continue };
            let spec = spec.trim();
            let (name, version, pinned) = match alias_target(spec) {
                Some((real, ver)) => {
                    let p = is_exact_version(&ver);
                    (real, ver, p)
                }
                None => (name.clone(), spec.to_owned(), is_exact_version(spec)),
            };
            b.add(
                RawPkg::new(ECO, &name, &version, Relationship::Direct)
                    .unpinned(!pinned)
                    .dev(dev),
            );
        }
    }
    b
}

#[cfg(test)]
mod tests {
    use super::*;

    fn ctx() -> ParseCtx<'static> {
        ParseCtx {
            path: "package-lock.json",
            root: None,
            max_file_size: 1 << 20,
        }
    }

    #[test]
    fn v3_direct_and_edges() {
        let lock = r#"{"lockfileVersion":3,"packages":{
          "":{"dependencies":{"a":"^1"}},
          "node_modules/a":{"version":"1.0.0","dependencies":{"b":"^1"}},
          "node_modules/b":{"version":"1.1.0","dev":true}}}"#;
        let b = parse_lock(lock.as_bytes(), &ctx());
        let p = b.finish("package-lock.json");
        assert_eq!(p.packages.len(), 2);
        assert_eq!(p.packages[0].relationship, Relationship::Direct);
        assert_eq!(p.packages[1].relationship, Relationship::Transitive);
        assert_eq!(p.dependencies.len(), 1);
    }

    #[test]
    fn alias_in_v1() {
        let lock = r#"{"lockfileVersion":1,"dependencies":{"x":{"version":"npm:real@2.0.0"}}}"#;
        let p = parse_lock(lock.as_bytes(), &ctx()).finish("package-lock.json");
        assert_eq!(p.packages[0].name, "real");
        assert_eq!(p.packages[0].version, "2.0.0");
        assert_eq!(p.packages[0].relationship, Relationship::Unknown);
    }
}
