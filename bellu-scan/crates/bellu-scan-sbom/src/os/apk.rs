//! apk: `lib/apk/db/installed`. Stanzas are separated by a blank line and
//! each line is `<letter>:<value>`: `P` name, `V` version, `A` architecture,
//! `o` origin (the source package), `L` license, `D` depends, `p` provides.
use std::collections::HashMap;

use bellu_scan_finding::Relationship;

use super::{MAX_PACKAGES, distro_for, link, provide, warn_skipped};
use crate::model::{Builder, ParseCtx, RawPkg};
use crate::util::text_of;

const ECO: &str = "apk";

#[derive(Default)]
struct Entry {
    name: String,
    version: String,
    arch: String,
    origin: String,
    license: String,
    depends: Vec<String>,
    provides: Vec<String>,
}

/// `so:libc.musl-x86_64.so.1`, `busybox>=1.35`, `!conflict` into the name a
/// provider is looked up by. A conflict is not a dependency.
fn dep_name(d: &str) -> Option<&str> {
    if d.starts_with('!') {
        return None;
    }
    let end = d.find(['=', '<', '>', '~']).unwrap_or(d.len());
    let n = &d[..end];
    (!n.is_empty()).then_some(n)
}

pub fn parse_installed(content: &[u8], ctx: &ParseCtx<'_>) -> Builder {
    let mut b = Builder::new();
    let distro = distro_for(ctx, &mut b);
    let text = text_of(content);
    let mut entries: Vec<Entry> = Vec::new();
    let mut cur = Entry::default();
    let mut any = false;
    for line in text.lines().chain(std::iter::once("")) {
        let line = line.trim_end();
        if line.is_empty() {
            if any {
                entries.push(std::mem::take(&mut cur));
                if entries.len() >= MAX_PACKAGES {
                    break;
                }
            }
            any = false;
            continue;
        }
        let Some((k, v)) = line.split_once(':') else {
            continue;
        };
        any = true;
        let v = v.trim();
        match k {
            "P" => cur.name = v.to_owned(),
            "V" => cur.version = v.to_owned(),
            "A" => cur.arch = v.to_owned(),
            "o" => cur.origin = v.to_owned(),
            "L" => cur.license = v.to_owned(),
            "D" => cur.depends = v.split_whitespace().map(str::to_owned).collect(),
            "p" => cur.provides = v.split_whitespace().map(str::to_owned).collect(),
            _ => {}
        }
    }
    let mut provides: HashMap<String, String> = HashMap::new();
    let mut wants: Vec<(String, Vec<Vec<String>>)> = Vec::new();
    let mut skipped = 0usize;
    for e in entries {
        if e.name.is_empty() || e.version.is_empty() {
            skipped += 1;
            continue;
        }
        let mut p = RawPkg::new(ECO, &e.name, &e.version, Relationship::Unknown)
            .qualifier("arch", &e.arch)
            .qualifier("upstream", &e.origin);
        if let Some(d) = &distro {
            p = p.qualifier("distro", d);
        }
        if !e.license.is_empty() {
            p = p.licenses(vec![e.license.clone()]);
        }
        let id = p.id.clone();
        b.add(p);
        provide(&mut provides, &e.name, &id);
        for pr in &e.provides {
            if let Some(n) = dep_name(pr) {
                provide(&mut provides, n, &id);
            }
        }
        let groups: Vec<Vec<String>> = e
            .depends
            .iter()
            .filter_map(|d| dep_name(d))
            .map(|n| vec![n.to_owned()])
            .collect();
        if !groups.is_empty() {
            wants.push((id, groups));
        }
    }
    warn_skipped(&mut b, "apk", skipped);
    link(&mut b, &provides, &wants);
    b
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn dependency_names() {
        assert_eq!(
            dep_name("so:libc.musl-x86_64.so.1"),
            Some("so:libc.musl-x86_64.so.1")
        );
        assert_eq!(dep_name("busybox>=1.35"), Some("busybox"));
        assert_eq!(dep_name("!conflict"), None);
        assert_eq!(dep_name("cmd:sh=1.36-r0"), Some("cmd:sh"));
    }
}
