//! Embeds the built-in Rule_Pack (`bellu-scan/rules/`) into the crate.
//!
//! Writes `$OUT_DIR/builtin_rules.rs` with `FILES` (path relative to
//! `rules/`, text through `include_str!`) and `VERSION`. Only files inside
//! `bellu-scan/rules/` are read (Requirement 42).

use std::env;
use std::fmt::Write as _;
use std::fs;
use std::path::{Path, PathBuf};

fn main() {
    let manifest = PathBuf::from(env::var("CARGO_MANIFEST_DIR").expect("set by cargo"));
    let rules = manifest.join("../../rules");
    println!("cargo:rerun-if-changed=../../rules");

    let version_path = rules.join("VERSION");
    let version = fs::read_to_string(&version_path).expect("rules/VERSION must exist");
    assert!(
        is_calendar_semver(version.trim()),
        "rules/VERSION must be a calendar semver such as 2025.1.0, found {:?}",
        version.trim()
    );

    let mut files = Vec::new();
    collect(&rules, &rules, &mut files);
    files.sort();

    let mut out = String::from("pub(super) static FILES: &[(&str, &str)] = &[\n");
    for rel in &files {
        let abs = rules.join(rel);
        let abs = abs.to_str().expect("rule paths are UTF-8");
        writeln!(out, "    ({rel:?}, include_str!({abs:?})),").unwrap();
    }
    out.push_str("];\n");
    let version_abs = version_path.to_str().expect("UTF-8 path");
    writeln!(
        out,
        "pub(super) const VERSION: &str = include_str!({version_abs:?});"
    )
    .unwrap();

    let dest = PathBuf::from(env::var("OUT_DIR").expect("set by cargo")).join("builtin_rules.rs");
    fs::write(dest, out).expect("write builtin_rules.rs");
}

/// Collects `/`-separated paths relative to `root` of every non-hidden file
/// with a rule or fixture extension.
fn collect(root: &Path, dir: &Path, out: &mut Vec<String>) {
    for entry in fs::read_dir(dir).expect("read rules folder") {
        let entry = entry.expect("read rules entry");
        let name = entry.file_name().to_string_lossy().into_owned();
        if name.starts_with('.') {
            continue;
        }
        let path = entry.path();
        let ty = entry.file_type().expect("file type");
        if ty.is_dir() {
            collect(root, &path, out);
        } else if ty.is_file() && is_rule_file(&name) {
            let rel = path.strip_prefix(root).expect("under root");
            let rel: Vec<String> = rel
                .components()
                .map(|c| c.as_os_str().to_string_lossy().into_owned())
                .collect();
            out.push(rel.join("/"));
        }
    }
}

fn is_rule_file(name: &str) -> bool {
    [".yml", ".yaml", ".rego", ".json", ".tf", ".dockerfile"]
        .iter()
        .any(|ext| name.ends_with(ext))
        || name.contains(".fail.")
        || name.contains(".pass.")
}

/// `YYYY.MINOR.PATCH` with a four-digit year and no leading zeros.
fn is_calendar_semver(v: &str) -> bool {
    let parts: Vec<&str> = v.split('.').collect();
    let num = |s: &str| {
        !s.is_empty() && s.bytes().all(|b| b.is_ascii_digit()) && (s == "0" || !s.starts_with('0'))
    };
    parts.len() == 3 && parts[0].len() == 4 && parts.iter().all(|p| num(p))
}
