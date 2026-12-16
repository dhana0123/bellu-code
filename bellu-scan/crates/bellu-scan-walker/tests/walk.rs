//! Walker fixtures, built at runtime in temporary directories. The cases
//! follow the edge cases recorded in `~/scanner-ref/notes/walker.md`.

use std::fs;
use std::num::NonZeroUsize;
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicUsize, Ordering};
use std::time::{SystemTime, UNIX_EPOCH};

use bellu_scan_walker::{
    BINARY_SNIFF_LEN, SkipReason, WARN_FILE_LIMIT_REACHED, WalkError, WalkOptions, WalkOutput,
    walk_sorted,
};

struct TempDir(PathBuf);

impl TempDir {
    fn new(tag: &str) -> Self {
        static N: AtomicUsize = AtomicUsize::new(0);
        let nanos = SystemTime::now()
            .duration_since(UNIX_EPOCH)
            .map_or(0, |d| d.as_nanos());
        let dir = std::env::temp_dir().join(format!(
            "bellu-scan-walker-{tag}-{}-{nanos}-{}",
            std::process::id(),
            N.fetch_add(1, Ordering::Relaxed)
        ));
        fs::create_dir_all(&dir).unwrap();
        TempDir(dir)
    }

    fn path(&self) -> &Path {
        &self.0
    }

    fn write(&self, rel: &str, content: &[u8]) -> PathBuf {
        let p = self.0.join(rel);
        fs::create_dir_all(p.parent().unwrap()).unwrap();
        fs::write(&p, content).unwrap();
        p
    }
}

impl Drop for TempDir {
    fn drop(&mut self) {
        let _ = fs::remove_dir_all(&self.0);
    }
}

fn paths(out: &WalkOutput) -> Vec<&str> {
    out.files.iter().map(|f| f.meta.path.as_str()).collect()
}

fn skipped(out: &WalkOutput) -> Vec<(&str, SkipReason)> {
    out.skipped
        .iter()
        .map(|s| (s.file.as_str(), s.reason))
        .collect()
}

fn run(dir: &TempDir, opts: &WalkOptions) -> WalkOutput {
    walk_sorted(dir.path(), opts).unwrap()
}

#[test]
fn nested_gitignore_negation_ignore_file_and_globs() {
    let t = TempDir::new("ignores");
    t.write(".gitignore", b"*.log\n!keep.log\n");
    t.write("a.log", b"x");
    t.write("keep.log", b"x");
    t.write("local.txt", b"x");
    t.write("sub/.gitignore", b"local.txt\n");
    t.write("sub/local.txt", b"x");
    t.write("sub/x.txt", b"x");
    t.write(".ignore", b"ign/\n");
    t.write("ign/f.txt", b"x");
    t.write("pkg/testdata/case.json", b"x");
    t.write("key.secret", b"x");
    let opts = WalkOptions {
        ignore_globs: vec!["**/testdata/**".into(), "*.secret".into()],
        ..WalkOptions::default()
    };
    let out = run(&t, &opts);
    assert_eq!(
        paths(&out),
        [
            ".gitignore",
            ".ignore",
            "keep.log",
            "local.txt",
            "sub/.gitignore",
            "sub/x.txt"
        ]
    );
    assert!(out.skipped.is_empty());
    assert!(out.warnings.is_empty());
}

#[test]
fn gitignore_outside_target_is_not_read() {
    let parent = TempDir::new("parent");
    parent.write(".gitignore", b"inner/\n");
    parent.write("inner/a.txt", b"x");
    let out = walk_sorted(&parent.path().join("inner"), &WalkOptions::default()).unwrap();
    assert_eq!(paths(&out), ["a.txt"]);
}

#[test]
fn noise_dirs_are_pruned_unless_included() {
    let t = TempDir::new("noise");
    for f in [
        "node_modules/a/index.js",
        "vendor/b.go",
        "target/c.rs",
        "dist/d.js",
        "build/e.js",
        ".git/config",
        "web/build/f.js",
        ".github/workflows/ci.yml",
        "src/main.rs",
    ] {
        t.write(f, b"x");
    }
    let out = run(&t, &WalkOptions::default());
    assert_eq!(paths(&out), [".github/workflows/ci.yml", "src/main.rs"]);

    let opts = WalkOptions {
        include_dirs: vec!["vendor".into(), "web/build".into()],
        ..WalkOptions::default()
    };
    let out = run(&t, &opts);
    assert_eq!(
        paths(&out),
        [
            ".github/workflows/ci.yml",
            "src/main.rs",
            "vendor/b.go",
            "web/build/f.js"
        ]
    );
    let vendor = &out.files[2].meta;
    assert!(vendor.vendored && !vendor.generated);
    let built = &out.files[3].meta;
    assert!(built.generated && !built.vendored);
}

#[test]
fn size_limit_is_inclusive() {
    let t = TempDir::new("size");
    t.write("at.txt", &[b'a'; 100]);
    t.write("over.txt", &[b'a'; 101]);
    t.write("empty.txt", b"");
    let opts = WalkOptions {
        max_file_size: 100,
        ..WalkOptions::default()
    };
    let out = run(&t, &opts);
    assert_eq!(paths(&out), ["at.txt", "empty.txt"]);
    assert_eq!(out.files[1].meta.size, 0);
    assert!(!out.files[1].meta.binary && !out.files[1].meta.minified);
    assert_eq!(skipped(&out), [("over.txt", SkipReason::TooLarge)]);
    assert_eq!(out.summary.files, 2);
    assert_eq!(out.summary.skipped, 1);
    assert_eq!(out.summary.bytes, 100);
}

#[test]
fn binary_and_minified_classification() {
    let t = TempDir::new("classify");
    let mut inside = vec![b'a'; BINARY_SNIFF_LEN + 16];
    inside[BINARY_SNIFF_LEN - 1] = 0;
    t.write("nul_8191.bin", &inside);
    let mut outside = vec![b'a'; BINARY_SNIFF_LEN + 16];
    outside[BINARY_SNIFF_LEN] = 0;
    t.write("nul_8192.txt", &outside);
    t.write("app.min.js", &[b'x'; 2500]);
    let out = run(&t, &WalkOptions::default());
    assert_eq!(paths(&out), ["app.min.js", "nul_8191.bin", "nul_8192.txt"]);
    let [min, bin, txt] = &out.files[..] else {
        unreachable!()
    };
    assert!(min.meta.minified && min.meta.generated && !min.meta.binary);
    assert!(bin.meta.binary && !bin.meta.minified);
    assert!(!txt.meta.binary);
    assert_eq!(&*bin.content, &inside[..]);
}

#[test]
fn file_count_limit() {
    let t = TempDir::new("count");
    for i in 0..5 {
        t.write(&format!("f{i}.txt"), b"x");
    }
    let exact = WalkOptions {
        max_files: 5,
        ..WalkOptions::default()
    };
    let out = run(&t, &exact);
    assert_eq!(out.files.len(), 5);
    assert!(out.warnings.is_empty() && !out.summary.file_limit_reached);

    let over = WalkOptions {
        max_files: 3,
        ..WalkOptions::default()
    };
    let out = run(&t, &over);
    assert_eq!(out.files.len(), 3);
    assert!(out.summary.file_limit_reached);
    assert_eq!(out.warnings.len(), 1);
    assert_eq!(out.warnings[0].code, WARN_FILE_LIMIT_REACHED);
}

#[test]
fn thread_count_does_not_change_results() {
    let t = TempDir::new("threads");
    for i in 0..40 {
        t.write(&format!("d{}/f{i}.txt", i % 7), format!("{i}").as_bytes());
    }
    t.write("big.txt", &[b'a'; 64]);
    let one = WalkOptions {
        threads: NonZeroUsize::new(1),
        max_file_size: 32,
        ..WalkOptions::default()
    };
    let many = WalkOptions {
        threads: NonZeroUsize::new(8),
        ..one.clone()
    };
    let a = run(&t, &one);
    let b = run(&t, &many);
    assert_eq!(a.summary.threads, 1);
    assert_eq!(b.summary.threads, 8);
    assert_eq!(paths(&a), paths(&b));
    assert_eq!(a.skipped, b.skipped);
    assert_eq!(a.files.len(), 40);
}

#[test]
fn max_depth_limits_descent() {
    let t = TempDir::new("depth");
    t.write("a.txt", b"x");
    t.write("d1/b.txt", b"x");
    t.write("d1/d2/c.txt", b"x");
    let opts = WalkOptions {
        max_depth: Some(2),
        ..WalkOptions::default()
    };
    assert_eq!(paths(&run(&t, &opts)), ["a.txt", "d1/b.txt"]);
}

#[test]
fn single_file_target() {
    let t = TempDir::new("single");
    let f = t.write("only.txt", b"hello");
    let out = walk_sorted(&f, &WalkOptions::default()).unwrap();
    assert_eq!(paths(&out), ["only.txt"]);
}

#[test]
fn start_errors() {
    let t = TempDir::new("errors");
    let missing = t.path().join("missing");
    assert!(matches!(
        walk_sorted(&missing, &WalkOptions::default()),
        Err(WalkError::Target { .. })
    ));
    let bad = WalkOptions {
        ignore_globs: vec!["a/[b".into()],
        ..WalkOptions::default()
    };
    assert!(matches!(
        walk_sorted(t.path(), &bad),
        Err(WalkError::InvalidGlob { .. })
    ));
}

#[test]
fn include_globs_keep_only_matching_files_and_exclude_wins() {
    let t = TempDir::new("include");
    t.write("a.rs", b"x");
    t.write("src/b.rs", b"x");
    t.write("src/c.py", b"x");
    t.write("docs/d.md", b"x");
    t.write("src/gen/e.rs", b"x");
    let opts = WalkOptions {
        include_globs: vec!["*.rs".into(), "docs/".into()],
        ignore_globs: vec!["src/gen/".into()],
        ..WalkOptions::default()
    };
    assert_eq!(paths(&run(&t, &opts)), ["a.rs", "docs/d.md", "src/b.rs"]);
    let bad = WalkOptions {
        include_globs: vec!["a/[b".into()],
        ..WalkOptions::default()
    };
    assert!(matches!(
        walk_sorted(t.path(), &bad),
        Err(WalkError::InvalidGlob { .. })
    ));
}
#[cfg(unix)]
mod unix {
    use super::*;
    use std::os::unix::ffi::OsStrExt;
    use std::os::unix::fs::{PermissionsExt, symlink};

    use bellu_scan_walker::WARN_NON_UTF8_PATH;

    #[test]
    fn symlinks_stay_inside_target() {
        let outside = TempDir::new("outside");
        let secret = outside.write("secret.txt", b"outside");
        let t = TempDir::new("links");
        t.write("real/f.txt", b"inside");
        symlink(&secret, t.path().join("out_file")).unwrap();
        symlink(outside.path(), t.path().join("out_dir")).unwrap();
        symlink(t.path().join("real/f.txt"), t.path().join("in_file")).unwrap();
        symlink(t.path().join("real"), t.path().join("in_dir")).unwrap();
        // Directory loop and link-to-link loop.
        symlink(t.path().join("real"), t.path().join("real/self")).unwrap();
        symlink(t.path().join("loop_b"), t.path().join("loop_a")).unwrap();
        symlink(t.path().join("loop_a"), t.path().join("loop_b")).unwrap();
        symlink(t.path().join("nowhere"), t.path().join("dangling")).unwrap();

        let out = run(&t, &WalkOptions::default());
        assert_eq!(paths(&out), ["in_file", "real/f.txt"]);
        assert_eq!(&*out.files[0].content, b"inside");
        assert_eq!(
            skipped(&out),
            [
                ("dangling", SkipReason::Unreadable),
                ("loop_a", SkipReason::Unreadable),
                ("loop_b", SkipReason::Unreadable),
                ("out_dir", SkipReason::SymlinkOutsideTarget),
                ("out_file", SkipReason::SymlinkOutsideTarget),
            ]
        );
    }

    #[test]
    fn non_utf8_file_name_is_warned() {
        let t = TempDir::new("nonutf8");
        t.write("ok.txt", b"x");
        let name = std::ffi::OsStr::from_bytes(b"bad\xff.txt");
        fs::write(t.path().join(name), b"x").unwrap();
        let out = run(&t, &WalkOptions::default());
        assert_eq!(paths(&out), ["ok.txt"]);
        assert_eq!(out.warnings.len(), 1);
        assert_eq!(out.warnings[0].code, WARN_NON_UTF8_PATH);
    }

    #[test]
    fn unreadable_file_and_dir_are_recorded() {
        let t = TempDir::new("perm");
        let f = t.write("locked.txt", b"x");
        t.write("closed/inner.txt", b"x");
        t.write("open.txt", b"x");
        fs::set_permissions(&f, fs::Permissions::from_mode(0o000)).unwrap();
        let closed = t.path().join("closed");
        fs::set_permissions(&closed, fs::Permissions::from_mode(0o000)).unwrap();
        // Root ignores permission bits; the check only holds for other users.
        let can_read = fs::read(&f).is_ok();
        let out = run(&t, &WalkOptions::default());
        fs::set_permissions(&closed, fs::Permissions::from_mode(0o755)).unwrap();
        if can_read {
            return;
        }
        assert_eq!(paths(&out), ["open.txt"]);
        assert_eq!(
            skipped(&out),
            [
                ("closed", SkipReason::Unreadable),
                ("locked.txt", SkipReason::Unreadable)
            ]
        );
    }
}
#[test]
fn root_filesystem_mode_reads_no_ignore_files_and_walks_vendor_directories() {
    let t = TempDir::new("rootfs");
    t.write(".gitignore", b"secret.env\n");
    t.write("secret.env", b"x");
    t.write(".ignore", b"other.env\n");
    t.write("other.env", b"x");
    t.write("app/node_modules/m/index.js", b"x");
    t.write("app/build/out.js", b"x");
    t.write(".git/config", b"x");
    // The default walk honors the ignore files and skips the noise directories.
    let out = run(&t, &WalkOptions::default());
    assert!(
        !paths(&out).contains(&"secret.env")
            && !paths(&out).contains(&"app/node_modules/m/index.js")
    );
    let opts = WalkOptions {
        root_filesystem: true,
        ..WalkOptions::default()
    };
    let out = run(&t, &opts);
    let got = paths(&out);
    for want in [
        "secret.env",
        "other.env",
        "app/node_modules/m/index.js",
        "app/build/out.js",
    ] {
        assert!(got.contains(&want), "{want} missing from {got:?}");
    }
    assert!(!got.iter().any(|p| p.starts_with(".git/")), "{got:?}");
    let nm = out
        .files
        .iter()
        .find(|f| f.meta.path.as_str() == "app/node_modules/m/index.js")
        .unwrap();
    assert!(nm.meta.vendored);
}
#[test]
fn skip_tests_prunes_test_dirs_and_test_files_unless_included() {
    let t = TempDir::new("skip-tests");
    t.write("src/app.go", b"x");
    t.write("src/app_test.go", b"x");
    t.write("src/user.test.ts", b"x");
    t.write("src/latest.py", b"x");
    t.write("tests/case.py", b"x");
    t.write("pkg/testdata/key.pem", b"x");
    t.write("examples/demo.py", b"x");
    let all = run(&t, &WalkOptions::default());
    assert_eq!(paths(&all).len(), 7, "{:?}", paths(&all));
    let skip = WalkOptions {
        skip_tests: true,
        ..WalkOptions::default()
    };
    assert_eq!(paths(&run(&t, &skip)), ["src/app.go", "src/latest.py"]);
    // A directory named in include_dirs is walked again; test files in it are still skipped.
    let keep = WalkOptions {
        skip_tests: true,
        include_dirs: vec!["examples".into()],
        ..WalkOptions::default()
    };
    assert_eq!(paths(&run(&t, &keep)), ["examples/demo.py", "src/app.go", "src/latest.py"]);
    // A Target that is one test file is still scanned.
    let one = t.path().join("src/app_test.go");
    assert_eq!(paths(&walk_sorted(&one, &skip).unwrap()), ["app_test.go"]);
}
