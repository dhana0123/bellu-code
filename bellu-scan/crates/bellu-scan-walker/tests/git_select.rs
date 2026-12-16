//! `--diff` and `--staged` selection on real git repositories
//! (Requirements 6.11 to 6.16).
use std::fs;
use std::path::{Path, PathBuf};
use std::process::Command;
use std::sync::atomic::{AtomicUsize, Ordering};

use bellu_scan_walker::{GitError, GitMode, GitSelection, WalkOptions, walk_sorted};

struct Repo(PathBuf);

impl Repo {
    fn new(name: &str) -> Repo {
        static N: AtomicUsize = AtomicUsize::new(0);
        let dir = std::env::temp_dir().join(format!(
            "bellu-git-{name}-{}-{}",
            std::process::id(),
            N.fetch_add(1, Ordering::Relaxed)
        ));
        let _ = fs::remove_dir_all(&dir);
        fs::create_dir_all(&dir).unwrap();
        let repo = Repo(dir);
        repo.git(&["init", "-q", "-b", "main"]);
        repo
    }

    fn git(&self, args: &[&str]) {
        let out = Command::new("git")
            .args([
                "-c",
                "user.name=t",
                "-c",
                "user.email=t@example.com",
                "-c",
                "commit.gpgsign=false",
            ])
            .args(args)
            .current_dir(&self.0)
            .output()
            .unwrap();
        assert!(
            out.status.success(),
            "git {args:?}: {}",
            String::from_utf8_lossy(&out.stderr)
        );
    }

    fn write(&self, rel: &str, text: &str) {
        let p = self.0.join(rel);
        fs::create_dir_all(p.parent().unwrap()).unwrap();
        fs::write(p, text).unwrap();
    }

    fn commit_all(&self, msg: &str) {
        self.git(&["add", "-A"]);
        self.git(&["commit", "-q", "-m", msg]);
    }
}

impl Drop for Repo {
    fn drop(&mut self) {
        let _ = fs::remove_dir_all(&self.0);
    }
}

fn walked(target: &Path, mode: &GitMode) -> Vec<(String, String)> {
    let select = GitSelection::resolve(target, mode).unwrap();
    let opts = WalkOptions {
        select: Some(select),
        ..WalkOptions::default()
    };
    walk_sorted(target, &opts)
        .unwrap()
        .files
        .into_iter()
        .map(|f| {
            (
                f.meta.path.as_str().to_owned(),
                String::from_utf8_lossy(&f.content).into_owned(),
            )
        })
        .collect()
}

fn names(v: &[(String, String)]) -> Vec<&str> {
    v.iter().map(|(p, _)| p.as_str()).collect()
}

#[test]
fn diff_selects_added_modified_renamed_and_untracked_only() {
    let r = Repo::new("diff");
    r.write("keep.txt", "same\n");
    r.write("mod.txt", "one\n");
    r.write("gone.txt", "bye\n");
    r.write(
        "old_name.txt",
        "a rather long body so that the rename is detected\n",
    );
    r.commit_all("base");
    r.write("mod.txt", "two\n");
    fs::remove_file(r.0.join("gone.txt")).unwrap();
    fs::rename(r.0.join("old_name.txt"), r.0.join("new_name.txt")).unwrap();
    r.write("added.txt", "new\n");
    r.git(&["add", "added.txt", "new_name.txt"]);
    r.write("untracked.txt", "u\n");
    let got = walked(&r.0, &GitMode::Diff("HEAD".into()));
    assert_eq!(
        names(&got),
        ["added.txt", "mod.txt", "new_name.txt", "untracked.txt"]
    );
    assert_eq!(got[1].1, "two\n", "working tree content");
}

#[test]
fn diff_against_an_older_commit_includes_committed_changes() {
    let r = Repo::new("diff-old");
    r.write("a.txt", "1\n");
    r.commit_all("one");
    r.write("b.txt", "2\n");
    r.commit_all("two");
    assert_eq!(
        names(&walked(&r.0, &GitMode::Diff("HEAD~1".into()))),
        ["b.txt"]
    );
    assert!(walked(&r.0, &GitMode::Diff("HEAD".into())).is_empty());
}

#[test]
fn diff_of_a_subdirectory_target_uses_target_relative_paths() {
    let r = Repo::new("diff-sub");
    r.write("app/a.txt", "1\n");
    r.write("other/b.txt", "1\n");
    r.commit_all("base");
    r.write("app/a.txt", "2\n");
    r.write("other/b.txt", "2\n");
    let got = walked(&r.0.join("app"), &GitMode::Diff("HEAD".into()));
    assert_eq!(names(&got), ["a.txt"]);
}

#[test]
fn staged_reads_the_index_not_the_working_tree() {
    let r = Repo::new("staged");
    r.write("a.txt", "base\n");
    r.write("b.txt", "base\n");
    r.commit_all("base");
    r.write("a.txt", "staged\n");
    r.git(&["add", "a.txt"]);
    r.write("a.txt", "worktree only\n");
    r.write("b.txt", "unstaged\n");
    r.write("c.txt", "untracked\n");
    let got = walked(&r.0, &GitMode::Staged);
    assert_eq!(got, [("a.txt".to_owned(), "staged\n".to_owned())]);
}

#[test]
fn staged_works_before_the_first_commit() {
    let r = Repo::new("staged-unborn");
    r.write("a.txt", "x\n");
    r.git(&["add", "a.txt"]);
    assert_eq!(names(&walked(&r.0, &GitMode::Staged)), ["a.txt"]);
}

#[test]
fn staged_content_is_checked_against_the_size_limit() {
    let r = Repo::new("staged-size");
    r.write("big.txt", &"x".repeat(100));
    r.git(&["add", "big.txt"]);
    let select = GitSelection::resolve(&r.0, &GitMode::Staged).unwrap();
    let opts = WalkOptions {
        select: Some(select),
        max_file_size: 10,
        ..WalkOptions::default()
    };
    let out = walk_sorted(&r.0, &opts).unwrap();
    assert!(out.files.is_empty());
    assert_eq!(out.skipped.len(), 1);
}

#[test]
fn changed_manifest_pulls_in_its_whole_lockfile() {
    let r = Repo::new("lock");
    r.write("web/package.json", "{\"a\":1}\n");
    r.write("web/package-lock.json", "{\"lock\":1}\n");
    r.write("web/src/x.js", "1\n");
    r.write("api/Cargo.lock", "# lock\n");
    r.commit_all("base");
    r.write("web/package.json", "{\"a\":2}\n");
    let got = walked(&r.0, &GitMode::Diff("HEAD".into()));
    assert_eq!(names(&got), ["web/package-lock.json", "web/package.json"]);
    r.git(&["add", "web/package.json"]);
    let staged = walked(&r.0, &GitMode::Staged);
    assert_eq!(
        names(&staged),
        ["web/package-lock.json", "web/package.json"]
    );
    // The lockfile comes from the index.
    r.write("web/package-lock.json", "{\"lock\":\"unstaged\"}\n");
    let staged = walked(&r.0, &GitMode::Staged);
    assert_eq!(staged[0].1, "{\"lock\":1}\n");
}

#[test]
fn changed_lockfile_alone_is_scanned_whole_and_nothing_else() {
    let r = Repo::new("lock-only");
    r.write("Cargo.toml", "[package]\n");
    r.write("Cargo.lock", "# one\n");
    r.commit_all("base");
    r.write("Cargo.lock", "# two\n");
    assert_eq!(
        walked(&r.0, &GitMode::Diff("HEAD".into())),
        [("Cargo.lock".to_owned(), "# two\n".to_owned())]
    );
}

#[test]
fn not_a_repository_is_an_error() {
    let dir = std::env::temp_dir().join(format!("bellu-nogit-{}", std::process::id()));
    fs::create_dir_all(&dir).unwrap();
    for mode in [GitMode::Staged, GitMode::Diff("HEAD".into())] {
        let err = GitSelection::resolve(&dir, &mode).unwrap_err();
        assert!(matches!(err, GitError::NotARepo { .. }), "{err}");
        assert!(err.to_string().contains("git repository"));
    }
    fs::remove_dir_all(&dir).unwrap();
}

#[test]
fn unknown_ref_names_the_ref() {
    let r = Repo::new("badref");
    r.write("a.txt", "1\n");
    r.commit_all("one");
    let err = GitSelection::resolve(&r.0, &GitMode::Diff("no-such-ref".into())).unwrap_err();
    assert_eq!(err, GitError::UnknownRef("no-such-ref".into()));
    assert!(err.to_string().contains("no-such-ref"));
}

#[test]
fn option_like_refs_never_reach_git() {
    let r = Repo::new("optref");
    r.write("a.txt", "1\n");
    r.commit_all("one");
    let out = r.0.join("injected.txt");
    for bad in [
        format!("--output={}", out.display()),
        "-p".to_owned(),
        String::new(),
    ] {
        let err = GitSelection::resolve(&r.0, &GitMode::Diff(bad)).unwrap_err();
        assert!(matches!(err, GitError::InvalidRef { .. }), "{err}");
    }
    assert!(!out.exists());
}

#[test]
fn repository_config_cannot_run_code() {
    let r = Repo::new("hostile");
    r.write("a.txt", "1\n");
    r.commit_all("one");
    r.write("a.txt", "2\n");
    r.git(&["add", "a.txt"]);
    let marker = r.0.join("PWNED");
    let script = r.0.join("evil.sh");
    fs::write(
        &script,
        format!("#!/bin/sh\ntouch {}\nexit 0\n", marker.display()),
    )
    .unwrap();
    #[cfg(unix)]
    {
        use std::os::unix::fs::PermissionsExt;
        fs::set_permissions(&script, fs::Permissions::from_mode(0o755)).unwrap();
    }
    let s = script.display().to_string();
    r.git(&["config", "core.fsmonitor", &s]);
    r.git(&["config", "diff.external", &s]);
    r.git(&["config", "core.pager", &s]);
    r.git(&["config", "alias.diff", &format!("!{s}")]);
    r.git(&["config", "core.hooksPath", &r.0.display().to_string()]);
    // Set the config last: the helper's own git calls would run it too.
    let got = walked(&r.0, &GitMode::Diff("HEAD".into()));
    assert_eq!(names(&got), ["a.txt", "evil.sh"]);
    assert_eq!(names(&walked(&r.0, &GitMode::Staged)), ["a.txt"]);
    assert!(!marker.exists(), "git ran a configured program");
}
