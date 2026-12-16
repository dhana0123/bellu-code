//! pnpm `pnpm-lock.yaml`, lock versions 5 to 9 (Req 11.1).
use std::collections::HashMap;

use bellu_scan_finding::Relationship;
use serde_yaml_ng::Value;

use crate::model::{Builder, ParseCtx, RawPkg};
use crate::util::text_of;

const ECO: &str = "npm";

fn get<'a>(v: &'a Value, key: &str) -> Option<&'a Value> {
    v.as_mapping()?.get(key)
}

fn scalar(v: &Value) -> Option<String> {
    match v {
        Value::String(s) => Some(s.clone()),
        Value::Number(n) => Some(n.to_string()),
        _ => None,
    }
}

/// Parses YAML. A truncated file loses its last lines until the rest parses.
fn parse_yaml_lenient(text: &str) -> Result<(Value, Option<String>), String> {
    match serde_yaml_ng::from_str::<Value>(text) {
        Ok(v) => Ok((v, None)),
        Err(e) => {
            let msg = e.to_string();
            let lines: Vec<&str> = text.lines().collect();
            let mut end = lines.len();
            for _ in 0..256 {
                if end == 0 {
                    break;
                }
                end -= 1;
                let cut = lines[..end].join("\n");
                if let Ok(v) = serde_yaml_ng::from_str::<Value>(&cut)
                    && v.is_mapping()
                {
                    return Ok((v, Some(msg)));
                }
            }
            Err(msg)
        }
    }
}

/// `(name, version)` from a `packages:` or `snapshots:` key.
fn parse_key(key: &str, legacy: bool) -> Option<(String, String)> {
    let s = key.trim_start_matches('/');
    let s = s.split('(').next().unwrap_or(s);
    if legacy {
        let (name, ver) = s.rsplit_once('/')?;
        let ver = ver.split('_').next().unwrap_or(ver);
        return Some((name.to_owned(), ver.to_owned()));
    }
    let at = s.char_indices().skip(1).find(|(_, c)| *c == '@')?.0;
    Some((s[..at].to_owned(), s[at + 1..].to_owned()))
}

fn looks_unpinned(v: &str) -> bool {
    !v.chars().next().is_some_and(|c| c.is_ascii_digit()) || v.contains("://")
}

pub fn parse_lock(content: &[u8], _ctx: &ParseCtx<'_>) -> Builder {
    let mut b = Builder::new();
    let (doc, err) = match parse_yaml_lenient(&text_of(content)) {
        Ok(x) => x,
        Err(e) => {
            b.fail(e);
            return b;
        }
    };
    if let Some(e) = err {
        b.fail(e);
    }
    let lock_version = get(&doc, "lockfileVersion")
        .and_then(scalar)
        .and_then(|s| s.split('.').next().and_then(|m| m.parse::<u32>().ok()))
        .unwrap_or(9);
    let legacy = lock_version < 6;
    let packages = get(&doc, "packages").and_then(Value::as_mapping);
    let snapshots = get(&doc, "snapshots").and_then(Value::as_mapping);
    let graph = snapshots.or(packages);
    let has_importers = get(&doc, "importers").is_some() || get(&doc, "dependencies").is_some();
    let default_rel = if has_importers {
        Relationship::Transitive
    } else {
        Relationship::Unknown
    };

    // Packages come from `packages` (metadata) and, in v9, snapshots.
    let mut seen_dev_flag: HashMap<String, bool> = HashMap::new();
    for source in [packages, snapshots].into_iter().flatten() {
        for (k, entry) in source {
            let Some(key) = k.as_str() else { continue };
            let Some((name, version)) = parse_key(key, legacy) else {
                continue;
            };
            // Non-registry packages carry their identity in the entry.
            let (name, version) = match (
                get(entry, "name").and_then(scalar),
                get(entry, "version").and_then(scalar),
            ) {
                (Some(n), Some(v)) if !key.contains('@') || legacy => (n, v),
                _ => (name, version),
            };
            let dev = get(entry, "dev").and_then(Value::as_bool).unwrap_or(false);
            let unpinned = looks_unpinned(&version);
            let id = format!("{name}@{version}");
            seen_dev_flag
                .entry(id)
                .and_modify(|d| *d = *d && dev)
                .or_insert(dev);
            b.add(
                RawPkg::new(ECO, &name, &version, default_rel)
                    .unpinned(unpinned)
                    .dev(dev),
            );
        }
    }

    // Edges.
    let id_of = |key: &str| -> Option<String> {
        let (n, v) = parse_key(key, legacy)?;
        Some(format!("{n}@{v}"))
    };
    let dep_id = |name: &str, spec: &str| -> Option<String> {
        if legacy {
            if spec.starts_with('/') {
                id_of(spec)
            } else {
                id_of(&format!("/{name}/{spec}"))
            }
        } else if spec.split('(').next().is_some_and(|s| s.contains('@'))
            && !spec.starts_with("link:")
            && !spec.starts_with("file:")
        {
            // alias: `real@1.2.3`
            id_of(spec)
        } else {
            id_of(&format!("{name}@{spec}"))
        }
    };
    if let Some(graph) = graph {
        for (k, entry) in graph {
            let Some(from) = k.as_str().and_then(id_of) else {
                continue;
            };
            for section in ["dependencies", "optionalDependencies"] {
                let Some(m) = get(entry, section).and_then(Value::as_mapping) else {
                    continue;
                };
                for (n, s) in m {
                    let (Some(n), Some(s)) = (n.as_str(), scalar(s)) else {
                        continue;
                    };
                    if let Some(to) = dep_id(n, &s)
                        && b.has(&to)
                    {
                        b.edge(&from, &to);
                    }
                }
            }
        }
    }

    // Direct dependencies from importers (v6+) or the top level (v5).
    let mut importer_maps: Vec<&Value> = Vec::new();
    if let Some(imps) = get(&doc, "importers").and_then(Value::as_mapping) {
        importer_maps.extend(imps.values());
    } else {
        importer_maps.push(&doc);
    }
    let mut prod_roots: Vec<String> = Vec::new();
    for imp in importer_maps {
        for (section, dev) in [
            ("dependencies", false),
            ("optionalDependencies", false),
            ("devDependencies", true),
        ] {
            let Some(m) = get(imp, section).and_then(Value::as_mapping) else {
                continue;
            };
            for (n, s) in m {
                let Some(n) = n.as_str() else { continue };
                // v6+: {specifier, version}; v5: the version itself.
                let ver = get(s, "version").and_then(scalar).or_else(|| scalar(s));
                let Some(ver) = ver else { continue };
                if ver.starts_with("link:") || ver.starts_with("file:") {
                    continue;
                }
                if let Some(id) = dep_id(n, &ver)
                    && let Some(p) = b.get_mut(&id)
                {
                    p.rel = Relationship::Direct;
                    if !dev {
                        prod_roots.push(id);
                    }
                }
            }
        }
    }
    if snapshots.is_some() && !prod_roots.is_empty() {
        b.mark_dev_unreachable(&prod_roots);
    }
    b
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn v9_snapshots_and_direct() {
        let y = "lockfileVersion: '9.0'\nimporters:\n  .:\n    dependencies:\n      a:\n        specifier: ^1\n        version: 1.0.0\npackages:\n  a@1.0.0:\n    resolution: {integrity: x}\n  b@2.0.0:\n    resolution: {integrity: y}\nsnapshots:\n  a@1.0.0:\n    dependencies:\n      b: 2.0.0\n  b@2.0.0: {}\n";
        let ctx = ParseCtx {
            path: "pnpm-lock.yaml",
            root: None,
            max_file_size: 1 << 20,
        };
        let p = parse_lock(y.as_bytes(), &ctx).finish("pnpm-lock.yaml");
        assert_eq!(p.packages.len(), 2);
        assert_eq!(p.packages[0].relationship, Relationship::Direct);
        assert_eq!(p.dependencies.len(), 1);
    }

    #[test]
    fn legacy_key() {
        assert_eq!(
            parse_key("/@s/n/1.2.3_react@18.0.0", true),
            Some(("@s/n".into(), "1.2.3".into()))
        );
        assert_eq!(
            parse_key("/@s/n@1.2.3(react@18.0.0)", false),
            Some(("@s/n".into(), "1.2.3".into()))
        );
    }
}
