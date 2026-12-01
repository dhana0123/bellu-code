//! C and C++ (Req 11.12): Conan `conan.lock` (versions 1 and 2) and vcpkg
//! `vcpkg.json` manifests.
use std::collections::HashMap;

use bellu_scan_finding::Relationship;
use serde_json::Value;

use crate::model::{Builder, ParseCtx, RawPkg};
use crate::util::{parse_json_lenient, text_of};

/// `name/1.2.3@user/channel#revision%timestamp` to name and version. The user
/// and channel, the recipe revision and the timestamp are not part of the
/// package identity.
fn conan_ref(r: &str) -> Option<(&str, &str)> {
    let r = r.split(['#', '%']).next().unwrap_or(r);
    let r = r.split('@').next().unwrap_or(r);
    let (name, version) = r.split_once('/')?;
    // A version range `[>=1.0 <2]` is not a resolved version.
    (!name.is_empty() && !version.is_empty() && !version.starts_with('['))
        .then_some((name, version))
}

pub fn parse_conan_lock(content: &[u8], _ctx: &ParseCtx<'_>) -> Builder {
    let text = text_of(content);
    let mut b = Builder::new();
    let (doc, err) = match parse_json_lenient(&text) {
        Ok(v) => v,
        Err(e) => {
            b.fail(e);
            return b;
        }
    };
    if let Some(e) = err {
        b.fail(e);
    }
    let strs = |v: Option<&Value>| -> Vec<String> {
        v.and_then(Value::as_array)
            .map(|a| {
                a.iter()
                    .filter_map(|s| s.as_str().map(str::to_owned))
                    .collect()
            })
            .unwrap_or_default()
    };
    // Version 2: flat lists of references.
    for (key, dev) in [("requires", false), ("build_requires", true)] {
        for r in strs(doc.get(key)) {
            if let Some((n, v)) = conan_ref(&r) {
                b.add(RawPkg::new("conan", n, v, Relationship::Direct).dev(dev));
            }
        }
    }
    // Version 1: a graph of nodes; node 0 is the consumer.
    let Some(nodes) = doc
        .get("graph_lock")
        .and_then(|g| g.get("nodes"))
        .and_then(Value::as_object)
    else {
        if b.ids().is_empty() && b.error.is_none() && doc.get("version").is_none() {
            b.fail("no `graph_lock.nodes` or `requires`");
        }
        return b;
    };
    let mut ids: HashMap<&str, String> = HashMap::new();
    for (k, n) in nodes {
        // Node 0 is the consumer (the project), not a dependency.
        if k == "0" {
            continue;
        }
        if let Some((name, version)) = n.get("ref").and_then(Value::as_str).and_then(conan_ref) {
            let p = RawPkg::new("conan", name, version, Relationship::Transitive);
            ids.insert(k.as_str(), p.id.clone());
            b.add(p);
        }
    }
    for (k, n) in nodes {
        for r in strs(n.get("requires")) {
            let Some(to) = ids.get(r.as_str()) else {
                continue;
            };
            match ids.get(k.as_str()) {
                Some(from) => b.edge(from, to),
                None if k == "0" => {
                    if let Some(p) = b.get_mut(to) {
                        p.rel = Relationship::Direct;
                    }
                }
                None => {}
            }
        }
    }
    b
}

/// `vcpkg.json`: the dependencies of the manifest. A version is known only
/// from an `overrides` entry; a `version>=` bound is a range.
pub fn parse_vcpkg(content: &[u8], _ctx: &ParseCtx<'_>) -> Builder {
    let text = text_of(content);
    let mut b = Builder::new();
    let (doc, err) = match parse_json_lenient(&text) {
        Ok(v) => v,
        Err(e) => {
            b.fail(e);
            return b;
        }
    };
    if let Some(e) = err {
        b.fail(e);
    }
    let Some(deps) = doc.get("dependencies").and_then(Value::as_array) else {
        return b;
    };
    let mut overrides: HashMap<&str, String> = HashMap::new();
    for o in doc
        .get("overrides")
        .and_then(Value::as_array)
        .into_iter()
        .flatten()
    {
        let (Some(n), Some(v)) = (
            o.get("name").and_then(Value::as_str),
            o.get("version")
                .or_else(|| o.get("version-string"))
                .or_else(|| o.get("version-semver"))
                .or_else(|| o.get("version-date"))
                .and_then(Value::as_str),
        ) else {
            continue;
        };
        overrides.insert(n, v.to_owned());
    }
    for d in deps {
        let (name, bound, host) = match d {
            Value::String(s) => (s.as_str(), None, false),
            Value::Object(o) => (
                o.get("name").and_then(Value::as_str).unwrap_or(""),
                o.get("version>=").and_then(Value::as_str),
                o.get("host").and_then(Value::as_bool).unwrap_or(false),
            ),
            _ => continue,
        };
        if name.is_empty() {
            continue;
        }
        let p = match (overrides.get(name), bound) {
            (Some(v), _) => RawPkg::new("vcpkg", name, v, Relationship::Direct),
            (None, Some(v)) => {
                RawPkg::new("vcpkg", name, &format!(">={v}"), Relationship::Direct).unpinned(true)
            }
            (None, None) => RawPkg::new("vcpkg", name, "", Relationship::Direct).unpinned(true),
        };
        // A host dependency is a build tool.
        b.add(p.dev(host));
    }
    b
}
