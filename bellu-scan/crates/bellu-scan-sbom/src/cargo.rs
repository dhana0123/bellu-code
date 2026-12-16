//! Rust `Cargo.lock` (Req 11.4).
use std::collections::HashMap;

use bellu_scan_finding::Relationship;
use toml::Value;

use crate::model::{Builder, ParseCtx, RawPkg};
use crate::util::{split_blocks, text_of};

const ECO: &str = "cargo";

struct Item {
    id: Option<String>,
    deps: Vec<String>,
}

pub fn parse_lock(content: &[u8], _ctx: &ParseCtx<'_>) -> Builder {
    let text = text_of(content);
    let mut b = Builder::new();
    let mut items: Vec<Item> = Vec::new();
    // Three spellings a dependency may use: name, name+version, and
    // name+version+source (the lockfile writes the shortest unambiguous one).
    let mut by_name: HashMap<String, Vec<String>> = HashMap::new();
    let mut by_name_version: HashMap<String, Vec<String>> = HashMap::new();
    let mut by_full: HashMap<String, String> = HashMap::new();
    for block in split_blocks(&text, "[[package]]").into_iter().skip(1) {
        let t = match toml::from_str::<toml::Table>(block) {
            Ok(t) => t,
            Err(e) => {
                b.fail(e.message().to_owned());
                break;
            }
        };
        let Some(p) = t
            .get("package")
            .and_then(Value::as_array)
            .and_then(|a| a.first())
        else {
            continue;
        };
        let (Some(name), Some(version)) = (
            p.get("name").and_then(Value::as_str),
            p.get("version").and_then(Value::as_str),
        ) else {
            continue;
        };
        let source = p.get("source").and_then(Value::as_str);
        let deps: Vec<String> = p
            .get("dependencies")
            .and_then(Value::as_array)
            .map(|a| {
                a.iter()
                    .filter_map(|d| d.as_str().map(str::to_owned))
                    .collect()
            })
            .unwrap_or_default();
        // A package without `source` is a workspace member: the project.
        let id = source.map(|_| {
            let id = format!("{name}@{version}");
            by_name.entry(name.to_owned()).or_default().push(id.clone());
            by_name_version
                .entry(format!("{name} {version}"))
                .or_default()
                .push(id.clone());
            if let Some(s) = source {
                by_full.insert(format!("{name} {version} ({s})"), id.clone());
            }
            id
        });
        if let Some(id) = &id {
            let pkg = RawPkg::new(ECO, name, version, Relationship::Transitive);
            debug_assert_eq!(&pkg.id, id);
            b.add(pkg);
        }
        items.push(Item { id, deps });
    }
    let has_root = items.iter().any(|i| i.id.is_none());
    let resolve = |dep: &str| -> Option<String> {
        if let Some(id) = by_full.get(dep) {
            return Some(id.clone());
        }
        if let Some(v) = by_name_version.get(dep) {
            return v.first().cloned();
        }
        by_name.get(dep).and_then(|v| v.first().cloned())
    };
    let mut direct = Vec::new();
    for item in &items {
        for d in &item.deps {
            let Some(to) = resolve(d) else { continue };
            match &item.id {
                Some(from) => b.edge(from, &to),
                None => direct.push(to),
            }
        }
    }
    if has_root {
        for id in direct {
            if let Some(p) = b.get_mut(&id) {
                p.rel = Relationship::Direct;
            }
        }
    } else {
        let ids: Vec<String> = b.ids().to_vec();
        for id in ids {
            if let Some(p) = b.get_mut(&id) {
                p.rel = Relationship::Unknown;
            }
        }
    }
    b
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn short_dependency_names() {
        let t = "version = 3\n\n[[package]]\nname = \"app\"\nversion = \"0.1.0\"\ndependencies = [\n \"a\",\n]\n\n[[package]]\nname = \"a\"\nversion = \"1.0.0\"\nsource = \"registry+https://github.com/rust-lang/crates.io-index\"\ndependencies = [\n \"b 2.0.0\",\n]\n\n[[package]]\nname = \"b\"\nversion = \"2.0.0\"\nsource = \"registry+https://github.com/rust-lang/crates.io-index\"\n";
        let ctx = ParseCtx {
            path: "Cargo.lock",
            root: None,
            max_file_size: 1 << 20,
        };
        let p = parse_lock(t.as_bytes(), &ctx).finish("Cargo.lock");
        assert_eq!(p.packages.len(), 2);
        assert_eq!(p.dependencies.len(), 1);
        assert_eq!(p.packages[0].relationship, Relationship::Direct);
        assert_eq!(p.packages[1].relationship, Relationship::Transitive);
    }
}
