//! pacman: `var/lib/pacman/local/<name>-<version>-<release>/desc`. The file
//! holds `%KEY%` sections, each followed by its lines up to a blank line.
use bellu_scan_finding::Relationship;

use super::distro_for;
use crate::model::{Builder, ParseCtx, RawPkg};
use crate::util::text_of;

const ECO: &str = "alpm";

pub fn parse_desc(content: &[u8], ctx: &ParseCtx<'_>) -> Builder {
    let mut b = Builder::new();
    let distro = distro_for(ctx, &mut b);
    let text = text_of(content);
    let (mut name, mut version, mut base, mut arch) =
        (String::new(), String::new(), String::new(), String::new());
    let mut licenses: Vec<String> = Vec::new();
    let mut key = "";
    for line in text.lines() {
        let line = line.trim();
        if line.is_empty() {
            key = "";
        } else if line.len() > 2 && line.starts_with('%') && line.ends_with('%') {
            key = &line[1..line.len() - 1];
        } else {
            match key {
                "NAME" if name.is_empty() => name = line.to_owned(),
                "VERSION" if version.is_empty() => version = line.to_owned(),
                "BASE" if base.is_empty() => base = line.to_owned(),
                "ARCH" if arch.is_empty() => arch = line.to_owned(),
                "LICENSE" => licenses.push(line.to_owned()),
                _ => {}
            }
        }
    }
    if name.is_empty() || version.is_empty() {
        b.fail("pacman desc has no %NAME% or %VERSION%");
        return b;
    }
    let mut p = RawPkg::new(ECO, &name, &version, Relationship::Unknown)
        .qualifier("arch", &arch)
        // The split package's source (`pkgbase`) is the name advisories use.
        .qualifier("upstream", if base == name { "" } else { &base })
        .licenses(licenses);
    if let Some(d) = &distro {
        p = p.qualifier("distro", d);
    }
    b.add(p);
    b
}
