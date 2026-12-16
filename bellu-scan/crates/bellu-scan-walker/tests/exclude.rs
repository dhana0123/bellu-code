//! `Exclusions` must give the same answers as the Walker. Each case builds a
//! small tree, walks it with `walk_sorted`, and checks that `skip_file` is
//! true exactly for the files the walk did not emit, and that `skip_dir`
//! agrees on the dirs.
use std::collections::BTreeSet;
use std::fs;
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicUsize, Ordering};
use std::time::{SystemTime, UNIX_EPOCH};

use bellu_scan_walker::{Exclusions, WalkOptions, walk_sorted};

struct TempDir(PathBuf);

impl TempDir {
    fn new(tag: &str) -> Self {
        static N: AtomicUsize = AtomicUsize::new(0);
        let nanos = SystemTime::now()
            .duration_since(UNIX_EPOCH)
            .map_or(0, |d| d.as_nanos());
        let dir = std::env::temp_dir().join(format!(
            "bellu-scan-exclude-{tag}-{}-{nanos}-{}",
            std::process::id(),
            N.fetch_add(1, Ordering::Relaxed)
        ));
        fs::create_dir_all(&dir).unwrap();
        TempDir(dir)
    }

    fn path(&self) -> &Path {
        &self.0
    }

    fn write(&self, rel: &str, content: &str) {
        let p = self.0.join(rel);
        fs::create_dir_all(p.parent().unwrap()).unwrap();
        fs::write(&p, content).unwrap();
    }
}

impl Drop for TempDir {
    fn drop(&mut self) {
        let _ = fs::remove_dir_all(&self.0);
    }
}

/// Writes `files`, then checks `Exclusions` against `walk_sorted` for every
/// file and every dir on the way. Returns the kept files.
fn check(tag: &str, files: &[(&str, &str)], opts: &WalkOptions) -> BTreeSet<String> {
    let dir = TempDir::new(tag);
    for (rel, content) in files {
        dir.write(rel, content);
    }
    let out = walk_sorted(dir.path(), opts).unwrap();
    let kept: BTreeSet<String> = out
        .files
        .iter()
        .map(|f| f.meta.path.as_str().to_owned())
        .collect();
    let excl = Exclusions::new(dir.path(), opts).unwrap();
    assert!(!excl.skip_dir(""), "{tag}: the root is never skipped");

    let mut dirs = BTreeSet::new();
    for (rel, _) in files {
        let mut end = 0;
        let parts: Vec<&str> = rel.split('/').collect();
        for p in &parts[..parts.len() - 1] {
            end += p.len();
            dirs.insert(rel[..end].to_owned());
            end += 1;
        }
        assert_eq!(
            excl.skip_file(rel),
            !kept.contains(*rel),
            "{tag}: skip_file({rel}) disagrees with the walk; kept = {kept:?}"
        );
    }
    // A dir is walked when any file below it is kept; a dir whose files are
    // all dropped must at least not hide a kept file.
    for d in &dirs {
        let has_kept = kept.iter().any(|k| k.starts_with(&format!("{d}/")));
        if has_kept {
            assert!(!excl.skip_dir(d), "{tag}: skip_dir({d}) but files under it are kept");
        }
    }
    kept
}

fn set(items: &[&str]) -> BTreeSet<String> {
    items.iter().map(|s| (*s).to_owned()).collect()
}

#[test]
fn noise_dirs_match_walk() {
    let files = [
        ("src/main.rs", "fn main() {}"),
        ("node_modules/pkg/index.js", "x"),
        ("web/node_modules/a.js", "x"),
        ("vendor/lib.go", "x"),
        ("target/debug/out.rs", "x"),
        ("Vendor/lib.go", "x"), // case-sensitive: kept
    ];
    let kept = check("noise", &files, &WalkOptions::default());
    assert_eq!(kept, set(&["Vendor/lib.go", "src/main.rs"]));
    let excl_dir = TempDir::new("noise-dirs");
    for (rel, c) in &files {
        excl_dir.write(rel, c);
    }
    let excl = Exclusions::new(excl_dir.path(), &WalkOptions::default()).unwrap();
    assert!(excl.skip_dir("node_modules"));
    assert!(excl.skip_dir("web/node_modules"));
    assert!(excl.skip_dir("node_modules/pkg"));
    assert!(!excl.skip_dir("Vendor"));
}

#[test]
fn test_dirs_and_files_follow_skip_tests() {
    let files = [
        ("src/lib.rs", "x"),
        ("src/lib_test.go", "x"),
        ("app/user.test.ts", "x"),
        ("tests/it.rs", "x"),
        ("pkg/testdata/in.json", "x"),
        ("py/test_api.py", "x"),
    ];
    let on = WalkOptions {
        skip_tests: true,
        ..WalkOptions::default()
    };
    assert_eq!(check("tests-on", &files, &on), set(&["src/lib.rs"]));
    let off = WalkOptions::default();
    assert_eq!(check("tests-off", &files, &off).len(), files.len());
}

#[test]
fn include_dirs_by_name_and_by_path() {
    let files = [
        ("vendor/a.go", "x"),
        ("sub/vendor/b.go", "x"),
        ("web/dist/app.js", "x"),
        ("api/dist/app.js", "x"),
        ("pkg/tests/ok.rs", "x"),
        ("pkg/tests/ok_test.go", "x"),
        ("tests/other.rs", "x"),
    ];
    let opts = WalkOptions {
        skip_tests: true,
        include_dirs: vec!["vendor".into(), "./web/dist/".into(), "pkg/tests".into()],
        ..WalkOptions::default()
    };
    // A name re-includes the dir at any depth; a path only that one dir.
    // Test files inside an included dir are still skipped.
    assert_eq!(
        check("include", &files, &opts),
        set(&[
            "pkg/tests/ok.rs",
            "sub/vendor/b.go",
            "vendor/a.go",
            "web/dist/app.js"
        ])
    );
}

#[test]
fn globs_win_over_include_dirs() {
    let files = [
        ("vendor/a.go", "x"),
        ("vendor/keep/b.go", "x"),
        ("src/gen/out.rs", "x"),
        ("src/main.rs", "x"),
        ("docs/readme.md", "x"),
        ("app/x.secret", "x"),
        ("notes.txt", "x"),
    ];
    let opts = WalkOptions {
        include_dirs: vec!["vendor".into()],
        ignore_globs: vec!["vendor/keep/".into(), "src/gen/**".into(), "*.secret".into()],
        include_globs: vec!["*.rs".into(), "*.go".into(), "docs/".into()],
        ..WalkOptions::default()
    };
    assert_eq!(
        check("globs", &files, &opts),
        set(&["docs/readme.md", "src/main.rs", "vendor/a.go"])
    );
}

#[test]
fn nested_gitignore_with_negation() {
    let files = [
        (".gitignore", "*.log\nbuild/\n"),
        ("a.log", "x"),
        ("app/main.rs", "x"),
        ("app/debug.log", "x"),
        ("app/.gitignore", "!keep.log\n"),
        ("app/keep.log", "x"),
        ("app/deep/keep.log", "x"),
        ("app/deep/other.log", "x"),
        ("build/out.rs", "x"),
        // A file under an ignored dir stays out even if whitelisted below.
        ("build/.gitignore", "!out2.rs\n"),
        ("build/out2.rs", "x"),
        ("lib/.ignore", "!x.log\n"),
        ("lib/x.log", "x"),
        ("lib/y.log", "x"),
    ];
    let kept = check("gitignore", &files, &WalkOptions::default());
    for k in ["app/keep.log", "app/deep/keep.log", "lib/x.log", "app/main.rs"] {
        assert!(kept.contains(k), "{k} should be kept: {kept:?}");
    }
    for k in ["a.log", "app/debug.log", "app/deep/other.log", "build/out.rs", "lib/y.log"] {
        assert!(!kept.contains(k), "{k} should be skipped: {kept:?}");
    }
}

#[test]
fn dot_ignore_wins_over_gitignore_in_same_dir() {
    let files = [
        (".gitignore", "a.txt\n"),
        (".ignore", "!a.txt\nb.txt\n"),
        ("a.txt", "x"),
        ("b.txt", "x"),
        ("c.txt", "x"),
    ];
    let kept = check("dotignore", &files, &WalkOptions::default());
    assert!(kept.contains("a.txt") && kept.contains("c.txt"));
    assert!(!kept.contains("b.txt"));
}

#[test]
fn size_limit_matches_walk() {
    let big = "x".repeat(64);
    let files = [("small.txt", "x"), ("big.txt", big.as_str())];
    let opts = WalkOptions {
        max_file_size: 16,
        ..WalkOptions::default()
    };
    assert_eq!(check("size", &files, &opts), set(&["small.txt"]));
}

#[test]
fn root_filesystem_only_skips_dot_git() {
    let files = [
        (".gitignore", "*.log\n"),
        ("a.log", "x"),
        ("node_modules/a.js", "x"),
        ("tests/t.rs", "x"),
        (".git/config", "x"),
    ];
    let opts = WalkOptions {
        root_filesystem: true,
        skip_tests: true,
        ..WalkOptions::default()
    };
    assert_eq!(
        check("rootfs", &files, &opts),
        set(&[".gitignore", "a.log", "node_modules/a.js", "tests/t.rs"])
    );
}
