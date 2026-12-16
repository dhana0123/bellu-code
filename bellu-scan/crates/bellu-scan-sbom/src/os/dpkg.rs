//! dpkg: `var/lib/dpkg/status` and the one-package files of
//! `var/lib/dpkg/status.d/` (distroless images).
use std::collections::HashMap;

use bellu_scan_finding::Relationship;

use super::{MAX_PACKAGES, distro_for, link, provide, warn_skipped};
use crate::model::{Builder, ParseCtx, RawPkg};
use crate::util::text_of;

const ECO: &str = "deb";

/// The fields of one stanza that the SBOM uses. Continuation lines (a line
/// starting with a space or tab) belong to the field before them.
#[derive(Default)]
struct Stanza {
    package: String,
    version: String,
    arch: String,
    source: String,
    status: String,
    depends: String,
    provides: String,
}

fn stanzas(text: &str) -> Vec<Stanza> {
    let mut out = Vec::new();
    let mut cur = Stanza::default();
    let mut field: Option<&'static str> = None;
    let mut any = false;
    for line in text.lines() {
        if line.trim().is_empty() {
            if any {
                out.push(std::mem::take(&mut cur));
            }
            any = false;
            field = None;
            continue;
        }
        if line.starts_with([' ', '\t']) {
            if let Some(f) = field {
                let slot = match f {
                    "depends" => &mut cur.depends,
                    "provides" => &mut cur.provides,
                    _ => continue,
                };
                slot.push(' ');
                slot.push_str(line.trim());
            }
            continue;
        }
        let Some((k, v)) = line.split_once(':') else {
            field = None;
            continue;
        };
        any = true;
        let v = v.trim().to_owned();
        field = match k.to_ascii_lowercase().as_str() {
            "package" => {
                cur.package = v;
                Some("package")
            }
            "version" => {
                cur.version = v;
                Some("version")
            }
            "architecture" => {
                cur.arch = v;
                Some("arch")
            }
            "source" => {
                cur.source = v;
                Some("source")
            }
            "status" => {
                cur.status = v;
                Some("status")
            }
            "depends" | "pre-depends" => {
                cur.depends.push(' ');
                cur.depends.push_str(&v);
                cur.depends.push(',');
                Some("depends")
            }
            "provides" => {
                cur.provides = v;
                Some("provides")
            }
            _ => None,
        };
    }
    if any {
        out.push(cur);
    }
    out
}

/// A package name before any version constraint or architecture qualifier.
fn dep_name(s: &str) -> &str {
    let s = s.trim();
    let end = s
        .find(|c: char| c.is_whitespace() || matches!(c, '(' | ':' | '<' | '>' | '='))
        .unwrap_or(s.len());
    &s[..end]
}

fn groups(depends: &str) -> Vec<Vec<String>> {
    depends
        .split(',')
        .map(|g| {
            g.split('|')
                .map(|a| dep_name(a).to_owned())
                .filter(|n| !n.is_empty())
                .collect::<Vec<_>>()
        })
        .filter(|g| !g.is_empty())
        .collect()
}

/// Package names are `[a-z0-9][a-z0-9+.-]+`; anything else is not a dpkg
/// database entry.
fn valid_name(n: &str) -> bool {
    n.len() >= 2
        && n.starts_with(|c: char| c.is_ascii_alphanumeric())
        && n.chars()
            .all(|c| c.is_ascii_alphanumeric() || matches!(c, '+' | '.' | '-'))
}

pub fn parse_status(content: &[u8], ctx: &ParseCtx<'_>) -> Builder {
    let mut b = Builder::new();
    let distro = distro_for(ctx, &mut b);
    let text = text_of(content);
    let mut provides: HashMap<String, String> = HashMap::new();
    let mut wants: Vec<(String, Vec<Vec<String>>)> = Vec::new();
    let mut skipped = 0usize;
    for s in stanzas(&text).into_iter().take(MAX_PACKAGES) {
        // `deinstall ok config-files` and `install ok not-installed` leave no
        // software behind.
        let state = s.status.split_whitespace().last().unwrap_or("installed");
        if matches!(state, "config-files" | "not-installed") {
            continue;
        }
        if !valid_name(&s.package) || s.version.is_empty() {
            skipped += 1;
            continue;
        }
        let mut p = RawPkg::new(ECO, &s.package, &s.version, Relationship::Unknown)
            .qualifier("arch", &s.arch)
            .qualifier("upstream", &s.source);
        if let Some(d) = &distro {
            p = p.qualifier("distro", d);
        }
        // The same name and version for two architectures are two packages.
        p.id = format!("{}:{}@{}", s.package, s.arch, s.version);
        let id = p.id.clone();
        b.add(p);
        provide(&mut provides, &s.package, &id);
        for g in groups(&s.provides) {
            for n in g {
                provide(&mut provides, &n, &id);
            }
        }
        let g = groups(&s.depends);
        if !g.is_empty() {
            wants.push((id, g));
        }
    }
    warn_skipped(&mut b, "dpkg", skipped);
    link(&mut b, &provides, &wants);
    b
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn stanza_fields_and_continuations() {
        let t = "Package: libc6\nStatus: install ok installed\nVersion: 2.36-9\nDepends: libgcc-s1,\n libcrypt1 (>= 1:4.4.10)\nDescription: GNU C\n long text\n\nPackage: x\nVersion: 1\n";
        let s = stanzas(t);
        assert_eq!(s.len(), 2);
        assert_eq!(s[0].package, "libc6");
        assert!(s[0].depends.contains("libcrypt1"));
        assert_eq!(s[1].version, "1");
    }

    #[test]
    fn dependency_names() {
        assert_eq!(dep_name(" libc6 (>= 2.34)"), "libc6");
        assert_eq!(dep_name("python3:any"), "python3");
        assert_eq!(
            groups("a (>= 1) | b, c"),
            vec![vec!["a".to_owned(), "b".to_owned()], vec!["c".to_owned()]]
        );
    }
}
