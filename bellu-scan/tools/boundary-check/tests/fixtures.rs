//! Runs the boundary check on the committed fixtures and on bellu-scan itself.

use std::fs;
use std::path::{Path, PathBuf};

use bellu_scan_boundary_check::check;

fn fixture(name: &str) -> PathBuf {
    let dir = Path::new(env!("CARGO_MANIFEST_DIR"));
    dir.join("testdata").join(name)
}

#[test]
fn pass_fixture_has_no_violations() {
    let report = check(&fixture("pass")).unwrap();
    assert!(report.violations.is_empty(), "{:#?}", report.violations);
    // Root, a and b manifests; the corpus under testdata/ is skipped.
    assert_eq!(report.manifests, 3);
    assert_eq!(report.rust_files, 3);
}

#[test]
fn fail_fixture_names_every_file_and_line() {
    let report = check(&fixture("fail")).unwrap();
    let got: Vec<(&str, usize)> = report
        .violations
        .iter()
        .map(|v| (v.file.as_str(), v.line))
        .collect();
    let want = [
        (".cargo/config.toml", 2),
        ("Cargo.toml", 3),
        ("crates/a/Cargo.toml", 3),
        ("crates/a/Cargo.toml", 6),
        ("crates/a/Cargo.toml", 7),
        ("crates/a/build.rs", 2),
        ("crates/a/build.rs", 3),
        ("crates/a/build.rs", 4),
        ("crates/a/src/lib.rs", 2),
        ("crates/a/src/lib.rs", 3),
        ("crates/a/src/lib.rs", 4),
        ("crates/a/src/lib.rs", 6),
        ("crates/a/src/lib.rs", 9),
    ];
    assert_eq!(got, want);

    let rendered = report.violations[8].to_string();
    let prefix = "crates/a/src/lib.rs:2: include_str! path resolves outside the root";
    assert!(rendered.starts_with(prefix), "{rendered}");
    assert!(rendered.contains("secret.txt"), "{rendered}");
}

#[cfg(unix)]
#[test]
fn symlink_leaving_the_root_is_reported() {
    use std::os::unix::fs::symlink;

    let name = format!("boundary-check-symlink-{}", std::process::id());
    let dir = std::env::temp_dir().join(name);
    let _ = fs::remove_dir_all(&dir);
    let root = dir.join("root");
    fs::create_dir_all(&root).unwrap();
    let outside = dir.join("outside.txt");
    let inside = root.join("inside.txt");
    fs::write(&outside, "x").unwrap();
    fs::write(&inside, "x").unwrap();
    symlink(&outside, root.join("link.txt")).unwrap();
    symlink(&inside, root.join("ok.txt")).unwrap();

    let report = check(&root).unwrap();
    fs::remove_dir_all(&dir).unwrap();
    assert_eq!(report.violations.len(), 1, "{:#?}", report.violations);
    assert_eq!(report.violations[0].file, "link.txt");
}

#[test]
fn bellu_scan_workspace_stays_inside_its_folder() {
    let root = Path::new(env!("CARGO_MANIFEST_DIR"))
        .parent()
        .and_then(Path::parent)
        .unwrap();
    assert!(root.join("rust-toolchain.toml").is_file());
    let report = check(root).unwrap();
    for v in &report.violations {
        eprintln!("{v}");
    }
    assert!(report.violations.is_empty());
}
