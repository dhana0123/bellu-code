//! Java: Maven `pom.xml`, Gradle lockfiles, and JAR, WAR and EAR archives
//! (Req 11.5).
use std::collections::HashMap;

use bellu_scan_finding::Relationship;

use crate::model::{Builder, ParseCtx, RawPkg};
use crate::util::text_of;
use crate::xml::{self, Node};
use crate::zip::{self, Zip};

const ECO: &str = "maven";

/// Replaces `${name}` from `props`. Returns the text and whether every
/// reference was resolved.
fn expand(s: &str, props: &HashMap<String, String>) -> (String, bool) {
    let mut cur = s.trim().to_owned();
    for _ in 0..10 {
        if !cur.contains("${") {
            return (cur, true);
        }
        let mut out = String::with_capacity(cur.len());
        let mut rest = cur.as_str();
        let mut changed = false;
        while let Some(i) = rest.find("${") {
            out.push_str(&rest[..i]);
            let after = &rest[i + 2..];
            match after.find('}') {
                Some(e) => {
                    match props.get(&after[..e]) {
                        Some(v) => {
                            out.push_str(v);
                            changed = true;
                        }
                        None => {
                            out.push_str(&rest[i..i + 2 + e + 1]);
                        }
                    }
                    rest = &after[e + 1..];
                }
                None => {
                    out.push_str(&rest[i..]);
                    rest = "";
                }
            }
        }
        out.push_str(rest);
        if !changed {
            return (out, false);
        }
        cur = out;
    }
    let ok = !cur.contains("${");
    (cur, ok)
}

fn is_range(v: &str) -> bool {
    v.starts_with('[') || v.starts_with('(') || v.contains(',') || v == "LATEST" || v == "RELEASE"
}

pub fn parse_pom(content: &[u8], _ctx: &ParseCtx<'_>) -> Builder {
    let mut b = Builder::new();
    let (root, err) = xml::parse(&text_of(content));
    if let Some(e) = err {
        b.fail(e);
    }
    let Some(project) = root.child("project") else {
        return b;
    };
    let mut props: HashMap<String, String> = HashMap::new();
    if let Some(p) = project.child("properties") {
        for c in p.children.iter().filter(|c| c.closed) {
            props.insert(c.name.clone(), c.text.trim().to_owned());
        }
    }
    let parent = project.child("parent");
    let pget = |k: &str| parent.and_then(|p| p.child_text(k));
    let group = project.child_text("groupId").or_else(|| pget("groupId"));
    let version = project.child_text("version").or_else(|| pget("version"));
    for (k, v) in [
        ("project.groupId", group.clone()),
        ("pom.groupId", group.clone()),
        ("groupId", group.clone()),
        ("project.version", version.clone()),
        ("pom.version", version.clone()),
        ("version", version.clone()),
        ("project.artifactId", project.child_text("artifactId")),
        ("project.parent.version", pget("version")),
        ("project.parent.groupId", pget("groupId")),
    ] {
        if let Some(v) = v {
            props.entry(k.to_owned()).or_insert(v);
        }
    }
    let dep_fields = |d: &Node| -> Option<(String, String, Option<String>, Option<String>)> {
        let g = d.child_text("groupId")?;
        let a = d.child_text("artifactId")?;
        let (g, gok) = expand(&g, &props);
        let (a, aok) = expand(&a, &props);
        if !gok || !aok || g.is_empty() || a.is_empty() {
            return None;
        }
        Some((g, a, d.child_text("version"), d.child_text("scope")))
    };
    let mut managed: HashMap<String, String> = HashMap::new();
    if let Some(m) = project
        .child("dependencyManagement")
        .and_then(|m| m.child("dependencies"))
    {
        for d in m.children_named("dependency").filter(|d| d.closed) {
            if let Some((g, a, Some(v), _)) = dep_fields(d) {
                managed.insert(format!("{g}:{a}"), v);
            }
        }
    }
    if let Some(deps) = project.child("dependencies") {
        for d in deps.children_named("dependency").filter(|d| d.closed) {
            let Some((g, a, v, scope)) = dep_fields(d) else {
                continue;
            };
            let v = v.or_else(|| managed.get(&format!("{g}:{a}")).cloned());
            let (version, unpinned) = match v {
                Some(v) => {
                    let (ev, ok) = expand(&v, &props);
                    let bad = !ok || is_range(&ev);
                    (ev, bad)
                }
                None => (String::new(), true),
            };
            let dev = scope.as_deref() == Some("test");
            b.add(
                RawPkg::new(ECO, &format!("{g}:{a}"), &version, Relationship::Direct)
                    .unpinned(unpinned)
                    .dev(dev),
            );
        }
    }
    b
}

/// `gradle.lockfile`: `group:artifact:version=conf1,conf2` lines.
pub fn parse_gradle_lock(content: &[u8], _ctx: &ParseCtx<'_>) -> Builder {
    let mut b = Builder::new();
    for (i, line) in text_of(content).lines().enumerate() {
        let line = line.trim();
        if line.is_empty() || line.starts_with('#') || line.starts_with("empty=") {
            continue;
        }
        let Some((coords, confs)) = line.split_once('=') else {
            b.fail(format!(
                "line {}: expected `group:artifact:version=configurations`",
                i + 1
            ));
            continue;
        };
        let parts: Vec<&str> = coords.split(':').collect();
        let [g, a, v] = parts.as_slice() else {
            b.fail(format!("line {}: malformed coordinates {coords:?}", i + 1));
            continue;
        };
        let dev = confs
            .split(',')
            .all(|c| c.trim().to_ascii_lowercase().starts_with("test"));
        b.add(RawPkg::new(ECO, &format!("{g}:{a}"), v, Relationship::Unknown).dev(dev));
    }
    b
}

/// Total bytes inflated from one archive and its nested archives.
const BUDGET: u64 = 256 * 1024 * 1024;
const MAX_SMALL: u64 = 1024 * 1024;
const MAX_NESTED: u64 = 64 * 1024 * 1024;

struct Budget {
    left: u64,
}

impl Budget {
    fn take(&mut self, n: u64) -> Result<(), String> {
        self.left = self
            .left
            .checked_sub(n)
            .ok_or("archive exceeds the decompression budget")?;
        Ok(())
    }
}

fn props_of(text: &str) -> HashMap<String, String> {
    text.lines()
        .filter(|l| !l.trim_start().starts_with('#'))
        .filter_map(|l| l.split_once('='))
        .map(|(k, v)| (k.trim().to_owned(), v.trim().to_owned()))
        .collect()
}

/// `Key: value` pairs of a manifest, with continuation lines joined.
fn manifest_of(text: &str) -> HashMap<String, String> {
    let mut out: HashMap<String, String> = HashMap::new();
    let mut last: Option<String> = None;
    for line in text.lines() {
        if line.is_empty() {
            // Only the main section counts.
            break;
        }
        if let Some(cont) = line.strip_prefix(' ') {
            if let Some(k) = &last
                && let Some(v) = out.get_mut(k)
            {
                v.push_str(cont);
            }
            continue;
        }
        if let Some((k, v)) = line.split_once(':') {
            out.insert(k.trim().to_owned(), v.trim().to_owned());
            last = Some(k.trim().to_owned());
        }
    }
    out
}

fn scan_archive(z: &Zip<'_>, depth: u8, b: &mut Builder, budget: &mut Budget) {
    let mut found_pom_props = false;
    let mut manifest: Option<HashMap<String, String>> = None;
    for e in z.entries() {
        if !zip::safe_name(&e.name) {
            b.warn(format!(
                "archive entry {:?} has an unsafe name, skipped",
                e.name
            ));
            continue;
        }
        let lower = e.name.to_ascii_lowercase();
        if e.name.starts_with("META-INF/maven/") && e.name.ends_with("/pom.properties") {
            match z
                .read(e, MAX_SMALL)
                .and_then(|d| budget.take(d.len() as u64).map(|()| d))
            {
                Ok(d) => {
                    let p = props_of(&text_of(&d));
                    if let (Some(g), Some(a), Some(v)) =
                        (p.get("groupId"), p.get("artifactId"), p.get("version"))
                    {
                        found_pom_props = true;
                        b.add(RawPkg::new(
                            ECO,
                            &format!("{g}:{a}"),
                            v,
                            Relationship::Unknown,
                        ));
                    }
                }
                Err(m) => b.warn(m),
            }
        } else if e.name == "META-INF/MANIFEST.MF" {
            match z
                .read(e, MAX_SMALL)
                .and_then(|d| budget.take(d.len() as u64).map(|()| d))
            {
                Ok(d) => manifest = Some(manifest_of(&text_of(&d))),
                Err(m) => b.warn(m),
            }
        } else if depth == 0
            && !e.name.starts_with("META-INF/")
            && (lower.ends_with(".jar") || lower.ends_with(".war") || lower.ends_with(".ear"))
        {
            let data = match z
                .read(e, MAX_NESTED)
                .and_then(|d| budget.take(d.len() as u64).map(|()| d))
            {
                Ok(d) => d,
                Err(m) => {
                    b.warn(m);
                    continue;
                }
            };
            match Zip::new(&data) {
                Ok(inner) => scan_archive(&inner, 1, b, budget),
                Err(m) => b.warn(format!("nested archive {:?}: {m}", e.name)),
            }
        }
        if budget.left == 0 {
            b.fail("archive exceeds the decompression budget");
            return;
        }
    }
    if !found_pom_props && let Some(m) = manifest {
        let name = m
            .get("Implementation-Title")
            .or_else(|| m.get("Bundle-SymbolicName"))
            .map(|s| s.split(';').next().unwrap_or(s).trim().to_owned());
        let version = m
            .get("Implementation-Version")
            .or_else(|| m.get("Bundle-Version"))
            .cloned();
        if let (Some(n), Some(v)) = (name, version)
            && !n.is_empty()
            && !v.is_empty()
        {
            match m.get("Implementation-Vendor-Id") {
                Some(g) if !g.is_empty() => {
                    b.add(RawPkg::new(
                        ECO,
                        &format!("{g}:{n}"),
                        &v,
                        Relationship::Unknown,
                    ));
                }
                _ => b.add(RawPkg::new("generic", &n, &v, Relationship::Unknown)),
            }
        }
    }
}

pub fn parse_jar(content: &[u8], _ctx: &ParseCtx<'_>) -> Builder {
    let mut b = Builder::new();
    match Zip::new(content) {
        Ok(z) => scan_archive(&z, 0, &mut b, &mut Budget { left: BUDGET }),
        Err(e) => b.fail(e),
    }
    b
}

#[cfg(test)]
mod tests {
    use super::*;

    fn ctx() -> ParseCtx<'static> {
        ParseCtx {
            path: "pom.xml",
            root: None,
            max_file_size: 1 << 20,
        }
    }

    #[test]
    fn pom_properties_and_managed() {
        let pom = r#"<project xmlns="http://maven.apache.org/POM/4.0.0">
          <groupId>g</groupId><version>1.0</version>
          <properties><lib.v>2.1</lib.v></properties>
          <dependencyManagement><dependencies>
            <dependency><groupId>m</groupId><artifactId>managed</artifactId><version>9.9</version></dependency>
          </dependencies></dependencyManagement>
          <dependencies>
            <dependency><groupId>a</groupId><artifactId>lib</artifactId><version>${lib.v}</version></dependency>
            <dependency><groupId>m</groupId><artifactId>managed</artifactId></dependency>
            <dependency><groupId>u</groupId><artifactId>unres</artifactId><version>${nope}</version></dependency>
            <dependency><groupId>r</groupId><artifactId>range</artifactId><version>[1.0,2.0)</version><scope>test</scope></dependency>
          </dependencies></project>"#;
        let p = parse_pom(pom.as_bytes(), &ctx()).finish("pom.xml");
        let v: Vec<_> = p
            .packages
            .iter()
            .map(|x| (x.name.as_str(), x.version.as_str(), x.tags.join(",")))
            .collect();
        assert_eq!(v[0], ("a:lib", "2.1", String::new()));
        assert_eq!(v[1], ("m:managed", "9.9", String::new()));
        assert_eq!(v[2], ("u:unres", "${nope}", "unpinned".to_owned()));
        assert_eq!(v[3], ("r:range", "[1.0,2.0)", "dev,unpinned".to_owned()));
    }
}
