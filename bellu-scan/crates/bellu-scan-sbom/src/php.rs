//! PHP Composer `composer.lock` (Req 11.6).
use std::collections::HashMap;

use bellu_scan_finding::Relationship;
use serde_json::Value;

use crate::model::{Builder, ParseCtx, RawPkg};
use crate::util::{dir_of, join_rel, parse_json_lenient, read_in_target, text_of};

const ECO: &str = "composer";

fn is_platform(name: &str) -> bool {
    name == "php"
        || name.starts_with("ext-")
        || name.starts_with("lib-")
        || name == "composer-plugin-api"
}

fn licenses_of(p: &Value) -> Vec<String> {
    match p.get("license") {
        Some(Value::Array(a)) => a
            .iter()
            .filter_map(|x| x.as_str().map(str::to_owned))
            .collect(),
        Some(Value::String(s)) => vec![s.clone()],
        _ => Vec::new(),
    }
}

pub fn parse_lock(content: &[u8], ctx: &ParseCtx<'_>) -> Builder {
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
    // Direct names come from the sibling composer.json.
    let manifest = read_in_target(ctx, &join_rel(dir_of(ctx.path), "composer.json"))
        .ok()
        .flatten()
        .and_then(|bytes| parse_json_lenient(&text_of(&bytes)).ok())
        .map(|(m, _)| m);
    let direct: Option<Vec<String>> = manifest.map(|m| {
        ["require", "require-dev"]
            .iter()
            .filter_map(|k| m.get(*k).and_then(Value::as_object))
            .flat_map(|o| o.keys().cloned())
            .collect()
    });
    let default_rel = if direct.is_some() {
        Relationship::Transitive
    } else {
        Relationship::Unknown
    };
    let mut by_name: HashMap<String, String> = HashMap::new();
    let mut requires: Vec<(String, Vec<String>)> = Vec::new();
    for (section, dev) in [("packages", false), ("packages-dev", true)] {
        let Some(list) = v.get(section).and_then(Value::as_array) else {
            continue;
        };
        for p in list {
            let (Some(name), Some(version)) = (
                p.get("name").and_then(Value::as_str),
                p.get("version").and_then(Value::as_str),
            ) else {
                continue;
            };
            let rel = match &direct {
                Some(d) if d.iter().any(|n| n == name) => Relationship::Direct,
                _ => default_rel,
            };
            let unpinned = version.starts_with("dev-") || version.ends_with("-dev");
            let pkg = RawPkg::new(ECO, name, version, rel)
                .unpinned(unpinned)
                .dev(dev)
                .licenses(licenses_of(p));
            by_name.insert(name.to_owned(), pkg.id.clone());
            let req: Vec<String> = p
                .get("require")
                .and_then(Value::as_object)
                .map(|o| o.keys().filter(|k| !is_platform(k)).cloned().collect())
                .unwrap_or_default();
            requires.push((pkg.id.clone(), req));
            b.add(pkg);
        }
    }
    for (from, req) in requires {
        for r in req {
            if let Some(to) = by_name.get(&r) {
                b.edge(&from, to);
            }
        }
    }
    b
}
