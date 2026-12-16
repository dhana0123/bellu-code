//! .NET: `packages.lock.json`, `*.deps.json`, `*.csproj` and
//! `packages.config` (Req 11.6).
use std::collections::HashMap;

use bellu_scan_finding::Relationship;
use serde_json::Value;

use crate::model::{Builder, ParseCtx, RawPkg};
use crate::util::{is_exact_version, parse_json_lenient, text_of};
use crate::xml::{self, Node};

const ECO: &str = "nuget";

pub fn parse_packages_lock(content: &[u8], _ctx: &ParseCtx<'_>) -> Builder {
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
    let Some(tfms) = v.get("dependencies").and_then(Value::as_object) else {
        return b;
    };
    for pkgs in tfms.values() {
        let Some(pkgs) = pkgs.as_object() else {
            continue;
        };
        let mut ids: HashMap<&str, String> = HashMap::new();
        for (name, e) in pkgs {
            let ty = e.get("type").and_then(Value::as_str).unwrap_or("");
            if ty == "Project" {
                continue;
            }
            let Some(resolved) = e.get("resolved").and_then(Value::as_str) else {
                continue;
            };
            let rel = match ty {
                "Direct" => Relationship::Direct,
                "Transitive" | "CentralTransitive" => Relationship::Transitive,
                _ => Relationship::Unknown,
            };
            let pkg = RawPkg::new(ECO, name, resolved, rel);
            ids.insert(name.as_str(), pkg.id.clone());
            b.add(pkg);
        }
        for (name, e) in pkgs {
            let (Some(from), Some(deps)) = (
                ids.get(name.as_str()),
                e.get("dependencies").and_then(Value::as_object),
            ) else {
                continue;
            };
            for d in deps.keys() {
                if let Some(to) = ids.get(d.as_str()) {
                    b.edge(from, to);
                }
            }
        }
    }
    b
}

pub fn parse_deps_json(content: &[u8], _ctx: &ParseCtx<'_>) -> Builder {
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
    let Some(libs) = v.get("libraries").and_then(Value::as_object) else {
        return b;
    };
    let mut by_name: HashMap<&str, String> = HashMap::new();
    for (key, lib) in libs {
        if lib.get("type").and_then(Value::as_str) != Some("package") {
            continue;
        }
        let Some((name, version)) = key.split_once('/') else {
            continue;
        };
        let pkg = RawPkg::new(ECO, name, version, Relationship::Unknown);
        by_name.insert(name, pkg.id.clone());
        b.add(pkg);
    }
    if let Some(targets) = v.get("targets").and_then(Value::as_object) {
        for t in targets.values().filter_map(Value::as_object) {
            for (key, e) in t {
                let Some((name, _)) = key.split_once('/') else {
                    continue;
                };
                let (Some(from), Some(deps)) = (
                    by_name.get(name),
                    e.get("dependencies").and_then(Value::as_object),
                ) else {
                    continue;
                };
                for d in deps.keys() {
                    if let Some(to) = by_name.get(d.as_str()) {
                        b.edge(from, to);
                    }
                }
            }
        }
    }
    b
}

/// A NuGet version that names one release.
fn nuget_pinned(v: &str) -> bool {
    is_exact_version(v) && !v.contains('*')
}

fn collect_properties(root: &Node) -> HashMap<String, String> {
    let mut props = HashMap::new();
    if let Some(project) = root.child("Project") {
        for g in project.children_named("PropertyGroup") {
            for p in g.children.iter().filter(|c| c.closed) {
                props.insert(p.name.clone(), p.text.trim().to_owned());
            }
        }
    }
    props
}

fn expand_msbuild(v: &str, props: &HashMap<String, String>) -> (String, bool) {
    let mut cur = v.trim().to_owned();
    for _ in 0..5 {
        let Some(start) = cur.find("$(") else {
            return (cur, true);
        };
        let Some(end) = cur[start..].find(')').map(|e| start + e) else {
            return (cur, false);
        };
        match props.get(&cur[start + 2..end]) {
            Some(val) => cur = format!("{}{}{}", &cur[..start], val, &cur[end + 1..]),
            None => return (cur, false),
        }
    }
    let ok = !cur.contains("$(");
    (cur, ok)
}

pub fn parse_csproj(content: &[u8], _ctx: &ParseCtx<'_>) -> Builder {
    let mut b = Builder::new();
    let (root, err) = xml::parse(&text_of(content));
    if let Some(e) = err {
        b.fail(e);
    }
    let props = collect_properties(&root);
    let Some(project) = root.child("Project") else {
        return b;
    };
    for g in project.children_named("ItemGroup") {
        for r in g.children_named("PackageReference") {
            let Some(name) = r.attr("Include").or_else(|| r.attr("Update")) else {
                continue;
            };
            let version = r
                .attr("Version")
                .or_else(|| r.attr("VersionOverride"))
                .map(str::to_owned)
                .or_else(|| r.child_text("Version"));
            let (version, resolved) = match version {
                Some(v) => expand_msbuild(&v, &props),
                None => (String::new(), false),
            };
            let pinned = resolved && nuget_pinned(&version);
            let dev = r
                .attr("PrivateAssets")
                .is_some_and(|p| p.eq_ignore_ascii_case("all"));
            b.add(
                RawPkg::new(ECO, name, &version, Relationship::Direct)
                    .unpinned(!pinned)
                    .dev(dev),
            );
        }
    }
    b
}

pub fn parse_packages_config(content: &[u8], _ctx: &ParseCtx<'_>) -> Builder {
    let mut b = Builder::new();
    let (root, err) = xml::parse(&text_of(content));
    if let Some(e) = err {
        b.fail(e);
    }
    let Some(pkgs) = root.child("packages") else {
        return b;
    };
    for p in pkgs.children_named("package") {
        let (Some(id), Some(version)) = (p.attr("id"), p.attr("version")) else {
            continue;
        };
        let dev = p
            .attr("developmentDependency")
            .is_some_and(|d| d.eq_ignore_ascii_case("true"));
        b.add(
            RawPkg::new(ECO, id, version, Relationship::Unknown)
                .unpinned(!nuget_pinned(version))
                .dev(dev),
        );
    }
    b
}
