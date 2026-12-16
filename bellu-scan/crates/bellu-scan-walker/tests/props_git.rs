//! Property 63: `--diff` and `--staged` selection, checked against a model
//! of the repository on real temporary git repositories.
use std::collections::{BTreeMap, BTreeSet};
use std::fs;
use std::path::{Path, PathBuf};
use std::process::Command;
use std::sync::atomic::{AtomicUsize, Ordering};

use bellu_scan_walker::{
    GitError, GitMode, GitSelection, WalkOptions, companion_lockfiles, walk_sorted,
};
use proptest::prelude::*;

/// Paths the cases pick from: plain files, manifests with their lockfiles in
/// the same directory, a file in a subdirectory and an ignored file.
const POOL: [&str; 9] = [
    "a.txt",
    "c/d.txt",
    "web/package.json",
    "web/package-lock.json",
    "Cargo.toml",
    "Cargo.lock",
    "src/b.rs",
    "x.log",
    "notes.md",
];
const IGNORED: &str = "x.log";

struct Repo(PathBuf);
impl Repo {
    fn new() -> Repo {
        static N: AtomicUsize = AtomicUsize::new(0);
        let dir = std::env::temp_dir().join(format!(
            "bellu-p63-{}-{}",
            std::process::id(),
            N.fetch_add(1, Ordering::Relaxed)
        ));
        let _ = fs::remove_dir_all(&dir);
        fs::create_dir_all(&dir).unwrap();
        let r = Repo(dir);
        r.git(&["init", "-q", "-b", "main"]);
        r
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
}
impl Drop for Repo {
    fn drop(&mut self) {
        let _ = fs::remove_dir_all(&self.0);
    }
}

fn walked(target: &Path, mode: &GitMode) -> BTreeMap<String, String> {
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

/// Selected paths plus the lockfiles of the selected manifests that `exists`.
fn with_companions(sel: BTreeSet<String>, exists: impl Fn(&str) -> bool) -> BTreeSet<String> {
    let extra: Vec<String> = sel
        .iter()
        .flat_map(|p| companion_lockfiles(p))
        .filter(|l| exists(l))
        .collect();
    sel.into_iter().chain(extra).collect()
}

proptest! {
    #![proptest_config(ProptestConfig::with_cases(12))]

    // Feature: bellu-scan, Property 63: Diff and staged selection
    /// **Validates: Requirements 6.11, 6.12, 6.13, 6.14, 6.15, 6.16**
    #[test]
    fn prop63_diff_and_staged_selection(
        in_base in proptest::collection::vec(any::<bool>(), POOL.len()),
        ops in proptest::collection::vec(0u8..6, POOL.len()),
        hostile in any::<bool>(),
    ) {
        let r = Repo::new();
        let mut n = 0usize;
        let mut fresh = || { n += 1; format!("content {n}\n") };
        r.write(".gitignore", &format!("{IGNORED}\n"));
        let mut head: BTreeMap<String, String> = BTreeMap::new();
        head.insert(".gitignore".into(), format!("{IGNORED}\n"));
        for (p, base) in POOL.iter().zip(&in_base) {
            if *base && *p != IGNORED {
                let c = fresh();
                r.write(p, &c);
                head.insert((*p).to_owned(), c);
            }
        }
        r.git(&["add", "-A"]);
        r.git(&["commit", "-q", "-m", "base", "--allow-empty"]);
        let mut index = head.clone();
        let mut wt = head.clone();
        for (p, op) in POOL.iter().zip(&ops) {
            let p = *p;
            if p == IGNORED {
                if op % 2 == 1 {
                    let c = fresh();
                    r.write(p, &c);
                    wt.insert(p.to_owned(), c);
                }
                continue;
            }
            if head.contains_key(p) {
                match op {
                    1 => { let c = fresh(); r.write(p, &c); wt.insert(p.to_owned(), c); }
                    2 => {
                        let c = fresh(); r.write(p, &c); r.git(&["add", "--", p]);
                        wt.insert(p.to_owned(), c.clone()); index.insert(p.to_owned(), c);
                    }
                    3 => {
                        let c = fresh(); r.write(p, &c); r.git(&["add", "--", p]);
                        index.insert(p.to_owned(), c);
                        let c2 = fresh(); r.write(p, &c2); wt.insert(p.to_owned(), c2);
                    }
                    4 => { fs::remove_file(r.0.join(p)).unwrap(); wt.remove(p); }
                    5 => {
                        r.git(&["rm", "-q", "--", p]);
                        wt.remove(p); index.remove(p);
                    }
                    _ => {}
                }
            } else {
                match op {
                    1 => { let c = fresh(); r.write(p, &c); wt.insert(p.to_owned(), c); }
                    2 => {
                        let c = fresh(); r.write(p, &c); r.git(&["add", "--", p]);
                        wt.insert(p.to_owned(), c.clone()); index.insert(p.to_owned(), c);
                    }
                    3 => {
                        let c = fresh(); r.write(p, &c); r.git(&["add", "--", p]);
                        index.insert(p.to_owned(), c);
                        let c2 = fresh(); r.write(p, &c2); wt.insert(p.to_owned(), c2);
                    }
                    _ => {}
                }
            }
        }
        if hostile {
            // Set last: the helper's own git calls would run it too.
            let evil = PathBuf::from(format!("{}.evil", r.0.display()));
            fs::create_dir_all(&evil).unwrap();
            let marker = evil.join("PWNED");
            let script = evil.join("evil.sh");
            fs::write(&script, format!("#!/bin/sh\ntouch {}\nexit 0\n", marker.display())).unwrap();
            #[cfg(unix)]
            {
                use std::os::unix::fs::PermissionsExt;
                fs::set_permissions(&script, fs::Permissions::from_mode(0o755)).unwrap();
            }
            let s = script.display().to_string();
            r.git(&["config", "core.fsmonitor", &s]);
            r.git(&["config", "diff.external", &s]);
            r.git(&["config", "core.pager", &s]);
            r.git(&["config", "core.hooksPath", &evil.display().to_string()]);
            let marker2 = marker.clone();
            let _guard = scopeguard(move || { let _ = fs::remove_dir_all(marker2.parent().unwrap()); });
            check(&r, &head, &index, &wt)?;
            prop_assert!(!marker.exists(), "git ran a configured program");
        } else {
            check(&r, &head, &index, &wt)?;
        }
    }
}

struct Guard<F: FnMut()>(F);
impl<F: FnMut()> Drop for Guard<F> {
    fn drop(&mut self) {
        (self.0)();
    }
}
fn scopeguard<F: FnMut()>(f: F) -> Guard<F> {
    Guard(f)
}

fn check(
    r: &Repo,
    head: &BTreeMap<String, String>,
    index: &BTreeMap<String, String>,
    wt: &BTreeMap<String, String>,
) -> Result<(), TestCaseError> {
    // --diff HEAD: files new or different in the working tree, untracked
    // files that are not ignored, working-tree content, plus companions.
    let changed: BTreeSet<String> = wt
        .iter()
        .filter(|(p, c)| p.as_str() != IGNORED && head.get(*p) != Some(*c))
        .map(|(p, _)| p.clone())
        .collect();
    let want = with_companions(changed, |l| wt.contains_key(l) && l != IGNORED);
    let got = walked(&r.0, &GitMode::Diff("HEAD".into()));
    let want_map: BTreeMap<String, String> =
        want.iter().map(|p| (p.clone(), wt[p].clone())).collect();
    prop_assert_eq!(&got, &want_map);
    // The result is the full walk restricted to the selection.
    let full = walk_sorted(&r.0, &WalkOptions::default()).unwrap();
    let restricted: BTreeSet<String> = full
        .files
        .iter()
        .map(|f| f.meta.path.as_str().to_owned())
        .filter(|p| want.contains(p))
        .collect();
    prop_assert_eq!(got.keys().cloned().collect::<BTreeSet<_>>(), restricted);

    // --staged: index entries that differ from HEAD, with index content,
    // plus the indexed lockfiles of the selected manifests.
    let staged: BTreeSet<String> = index
        .iter()
        .filter(|(p, c)| head.get(*p) != Some(*c))
        .map(|(p, _)| p.clone())
        .collect();
    let want = with_companions(staged, |l| index.contains_key(l));
    let got = walked(&r.0, &GitMode::Staged);
    let want_map: BTreeMap<String, String> = want
        .iter()
        .filter(|p| wt.contains_key(*p))
        .map(|p| (p.clone(), index[p].clone()))
        .collect();
    prop_assert_eq!(&got, &want_map);

    // Errors: option-like and unknown refs.
    let err = GitSelection::resolve(&r.0, &GitMode::Diff("--output=x".into())).unwrap_err();
    let invalid = matches!(err, GitError::InvalidRef { .. });
    prop_assert!(invalid, "{}", err);
    let err = GitSelection::resolve(&r.0, &GitMode::Diff("no-such-ref".into())).unwrap_err();
    prop_assert_eq!(err, GitError::UnknownRef("no-such-ref".into()));
    Ok(())
}

// Feature: bellu-scan, Property 63: Diff and staged selection (outside a work tree)
/// **Validates: Requirements 6.15**
#[test]
fn prop63_target_outside_a_work_tree_is_an_error() {
    let dir = std::env::temp_dir().join(format!("bellu-p63-nogit-{}", std::process::id()));
    fs::create_dir_all(&dir).unwrap();
    for mode in [GitMode::Staged, GitMode::Diff("HEAD".into())] {
        let err = GitSelection::resolve(&dir, &mode).unwrap_err();
        assert!(matches!(err, GitError::NotARepo { .. }), "{err}");
    }
    fs::remove_dir_all(&dir).unwrap();
}
