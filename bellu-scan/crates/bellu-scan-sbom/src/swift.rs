//! Swift Package Manager `Package.resolved` and CocoaPods `Podfile.lock`
//! (Req 11.12).
use std::collections::HashSet;

use bellu_scan_finding::Relationship;
use serde_json::Value;

use crate::model::{Builder, ParseCtx, RawPkg};
use crate::util::{indent_of, parse_json_lenient, text_of, unquote};

/// `host/owner/repo` from a clone URL: scheme, credentials and a `.git`
/// suffix removed, `git@host:owner/repo` rewritten with a slash.
fn swift_name(location: &str) -> Option<String> {
    let mut s = location.trim();
    if let Some((_, rest)) = s.split_once("://") {
        s = rest;
    }
    if let Some((_, rest)) = s.split_once('@') {
        s = rest;
    }
    let s = s.replacen(':', "/", 1);
    let s = s.trim_end_matches('/').trim_end_matches(".git");
    (s.contains('/') && !s.starts_with('/')).then(|| s.to_owned())
}

pub fn parse_resolved(content: &[u8], _ctx: &ParseCtx<'_>) -> Builder {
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
    // Version 1 nests the pins under `object`; versions 2 and 3 do not.
    let pins = doc
        .get("pins")
        .or_else(|| doc.get("object").and_then(|o| o.get("pins")))
        .and_then(Value::as_array);
    let Some(pins) = pins else {
        if b.error.is_none() {
            b.fail("no `pins` array");
        }
        return b;
    };
    for pin in pins {
        let kind = pin.get("kind").and_then(Value::as_str).unwrap_or("");
        if kind == "fileSystem" || kind == "localSourceControl" {
            continue;
        }
        let location = pin
            .get("location")
            .or_else(|| pin.get("repositoryURL"))
            .and_then(Value::as_str)
            .unwrap_or("");
        let Some(name) = swift_name(location) else {
            continue;
        };
        let state = pin.get("state");
        let field = |k: &str| {
            state
                .and_then(|s| s.get(k))
                .and_then(Value::as_str)
                .filter(|s| !s.is_empty())
        };
        // A branch or revision pin has no release number: the commit is the identity.
        let (version, unpinned) = match (field("version"), field("revision")) {
            (Some(v), _) => (v, false),
            (None, Some(r)) => (r, false),
            (None, None) => ("", true),
        };
        b.add(RawPkg::new("swift", &name, version, Relationship::Unknown).unpinned(unpinned));
    }
    b
}

/// `Name (1.2.3)` or `Name (1.2.3):` from a `- ` entry, with the subspec
/// (`Name/Sub`) folded into the pod.
fn pod_entry(t: &str) -> Option<(String, String)> {
    let t = t.strip_prefix("- ")?.trim_end_matches(':');
    let t = unquote(t)?;
    let open = t.find(" (")?;
    let version = t[open + 2..].strip_suffix(')')?;
    let name = t[..open].split('/').next().unwrap_or("");
    (!name.is_empty()).then(|| (name.to_owned(), version.to_owned()))
}

pub fn parse_podfile_lock(content: &[u8], _ctx: &ParseCtx<'_>) -> Builder {
    let text = text_of(content);
    let mut b = Builder::new();
    let mut section = "";
    let mut cur: Option<String> = None;
    let mut deps: Vec<String> = Vec::new();
    let mut local: HashSet<String> = HashSet::new();
    let mut ext_cur: Option<String> = None;
    let mut edges: Vec<(String, String)> = Vec::new();
    let mut by_name: std::collections::HashMap<String, String> = std::collections::HashMap::new();
    for (i, line) in text.lines().enumerate() {
        if line.trim().is_empty() {
            continue;
        }
        let ind = indent_of(line);
        let t = line.trim();
        if ind == 0 {
            section = t.trim_end_matches(':');
            continue;
        }
        match section {
            "PODS" if ind == 2 => {
                let Some((name, version)) = pod_entry(t) else {
                    b.fail(format!("line {}: malformed pod entry {t:?}", i + 1));
                    cur = None;
                    continue;
                };
                let p = RawPkg::new("cocoapods", &name, &version, Relationship::Transitive);
                by_name.insert(name.clone(), p.id.clone());
                cur = Some(p.id.clone());
                b.add(p);
            }
            "PODS" if ind == 4 => {
                // `- Dep (= 1.0)` or `- Dep`: a requirement, not a version.
                let dep = t.strip_prefix("- ").unwrap_or(t);
                let dep = dep.split([' ', '/']).next().unwrap_or("");
                if let Some(from) = &cur
                    && !dep.is_empty()
                {
                    edges.push((from.clone(), dep.to_owned()));
                }
            }
            "DEPENDENCIES" => {
                let dep = t.strip_prefix("- ").unwrap_or(t);
                let name = dep.split([' ', '/']).next().unwrap_or("").to_owned();
                // `Name (from `../path`)` and `Name (~> 1.0, path ...)` form: local.
                if dep.contains("from `") && !dep.contains("://") && !dep.contains("git@") {
                    local.insert(name.clone());
                }
                deps.push(name);
            }
            "EXTERNAL SOURCES" => {
                if ind == 2 {
                    ext_cur = Some(
                        t.trim_end_matches(':')
                            .split('/')
                            .next()
                            .unwrap_or("")
                            .to_owned(),
                    );
                } else if t.starts_with(":path:")
                    && let Some(n) = &ext_cur
                {
                    local.insert(n.clone());
                }
            }
            _ => {}
        }
    }
    for (from, dep) in edges {
        if let Some(to) = by_name.get(&dep) {
            b.edge(&from, to);
        }
    }
    for name in deps {
        if let Some(id) = by_name.get(&name)
            && let Some(p) = b.get_mut(id)
        {
            p.rel = Relationship::Direct;
        }
    }
    // A pod that lives in the project (`:path:`) is tagged, not dropped: a cut
    // file lists it before the section that names it local.
    for name in &local {
        if let Some(id) = by_name.get(name).cloned()
            && let Some(p) = b.get_mut(&id)
        {
            p.tags.push("local");
        }
    }
    b
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn names_from_urls() {
        assert_eq!(
            swift_name("https://github.com/apple/swift-nio.git").as_deref(),
            Some("github.com/apple/swift-nio")
        );
        assert_eq!(
            swift_name("git@github.com:a/b.git").as_deref(),
            Some("github.com/a/b")
        );
        assert_eq!(swift_name("/Users/me/pkg"), None);
    }
}
