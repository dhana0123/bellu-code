//! Julia: `Manifest.toml` (resolved packages) and `Project.toml` (declared
//! packages with `[compat]` ranges) (Req 11.15). Purl type `julia` with the
//! package `uuid` as qualifier.
use std::collections::{HashMap, HashSet};

use bellu_scan_finding::Relationship;
use toml::Value;

use crate::model::{Builder, ParseCtx, RawPkg};
use crate::util::{dir_of, join_rel, parse_toml_lenient, read_in_target, text_of};

const ECO: &str = "julia";

fn load(text: &str, b: &mut Builder) -> Option<toml::Table> {
    match parse_toml_lenient(text) {
        Ok((t, err)) => {
            if let Some(e) = err {
                b.fail(e);
            }
            Some(t)
        }
        Err(e) => {
            b.fail(e);
            None
        }
    }
}

/// The names under `[deps]` of a `Project.toml`.
fn project_deps(bytes: &[u8]) -> HashSet<String> {
    let mut scratch = Builder::new();
    load(&text_of(bytes), &mut scratch)
        .and_then(|t| t.get("deps").and_then(Value::as_table).cloned())
        .map(|d| d.keys().cloned().collect())
        .unwrap_or_default()
}

pub fn parse_manifest(content: &[u8], ctx: &ParseCtx<'_>) -> Builder {
    let text = text_of(content);
    let mut b = Builder::new();
    let Some(table) = load(&text, &mut b) else {
        return b;
    };
    // Format 2.0 nests the packages under `[deps]`; 1.0 has them at the top.
    let entries: Vec<(&String, &Value)> = if table.contains_key("manifest_format") {
        match table.get("deps").and_then(Value::as_table) {
            Some(d) => d.iter().collect(),
            None => Vec::new(),
        }
    } else {
        table.iter().collect()
    };
    if entries.is_empty() && b.error.is_none() && !table.contains_key("manifest_format") {
        b.fail("no package entries");
    }
    struct Item {
        id: String,
        deps: Vec<String>,
    }
    let mut items: Vec<Item> = Vec::new();
    let mut id_of: HashMap<String, String> = HashMap::new();
    for (name, v) in &entries {
        let Some(list) = v.as_array() else { continue };
        for e in list {
            // Standard libraries have no `version`; they ship with Julia.
            let Some(version) = e
                .get("version")
                .and_then(Value::as_str)
                .filter(|v| !v.is_empty())
            else {
                continue;
            };
            let mut pkg = RawPkg::new(ECO, name, version, Relationship::Unknown);
            if let Some(u) = e.get("uuid").and_then(Value::as_str) {
                pkg = pkg.qualifier("uuid", u);
            }
            if let Some(u) = e.get("repo-url").and_then(Value::as_str) {
                pkg = pkg.qualifier("vcs_url", u);
            }
            let id = pkg.id.clone();
            id_of.entry((*name).clone()).or_insert_with(|| id.clone());
            b.add(pkg);
            // `deps` is a list of names (1.0, 2.0) or a table of name = uuid.
            let deps = match e.get("deps") {
                Some(Value::Array(a)) => a
                    .iter()
                    .filter_map(|d| d.as_str().map(str::to_owned))
                    .collect(),
                Some(Value::Table(t)) => t.keys().cloned().collect(),
                _ => Vec::new(),
            };
            items.push(Item { id, deps });
        }
    }
    for it in &items {
        for d in &it.deps {
            if let Some(to) = id_of.get(d) {
                b.edge(&it.id, to);
            }
        }
    }
    // `direct` needs the Project.toml that this manifest belongs to.
    for sibling in ["Project.toml", "JuliaProject.toml"] {
        let path = join_rel(dir_of(ctx.path), sibling);
        let Ok(Some(bytes)) = read_in_target(ctx, &path) else {
            continue;
        };
        let roots = project_deps(&bytes);
        let all: Vec<(String, String)> =
            id_of.iter().map(|(n, i)| (n.clone(), i.clone())).collect();
        for (name, id) in all {
            if let Some(p) = b.get_mut(&id) {
                p.rel = if roots.contains(&name) {
                    Relationship::Direct
                } else {
                    Relationship::Transitive
                };
            }
        }
        break;
    }
    b
}

pub fn parse_project(content: &[u8], _ctx: &ParseCtx<'_>) -> Builder {
    let text = text_of(content);
    let mut b = Builder::new();
    let Some(table) = load(&text, &mut b) else {
        return b;
    };
    let compat = table.get("compat").and_then(Value::as_table);
    // Packages listed only in `[extras]` are test or tooling extras.
    let mut sections: Vec<(&toml::Table, bool)> = Vec::new();
    if let Some(d) = table.get("deps").and_then(Value::as_table) {
        sections.push((d, false));
    }
    if let Some(e) = table.get("extras").and_then(Value::as_table) {
        sections.push((e, true));
    }
    for (section, dev) in sections {
        for (name, uuid) in section {
            if name == "julia" {
                continue;
            }
            let c = compat
                .and_then(|c| c.get(name))
                .and_then(Value::as_str)
                .unwrap_or("")
                .trim();
            let (version, exact) = match c.strip_prefix('=') {
                Some(v) if !v.contains(',') && !v.trim().is_empty() => (v.trim().to_owned(), true),
                _ => (
                    c.split(',').map(str::trim).collect::<Vec<_>>().join(","),
                    false,
                ),
            };
            let mut pkg = RawPkg::new(ECO, name, &version, Relationship::Direct)
                .unpinned(!exact)
                .dev(dev);
            if let Some(u) = uuid.as_str() {
                pkg = pkg.qualifier("uuid", u);
            }
            b.add(pkg);
        }
    }
    b
}
