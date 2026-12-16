//! Shared directory walk for IaC discovery (Helm, Kustomize, Terraform,
//! Bicep). It applies the Walker's skip rules through
//! [`bellu_scan_walker::Exclusions`], so discovery never enters a dir or
//! reports a file that the Walker would skip (Requirement 1.1, 1.9).

use std::path::{Component, Path, PathBuf};

use bellu_scan_walker::Exclusions;

/// Bounds of one discovery walk. Only kept dirs and files count.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) struct TreeLimits {
    /// Deepest dir visited; the walk root is depth 0.
    pub max_depth: usize,
    /// At most this many kept dirs are passed to `on_dir`.
    pub max_dirs: usize,
    /// At most this many kept files are passed to `on_dir` in total.
    pub max_files: usize,
}

/// What the walk does after `on_dir` returns.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum Flow {
    /// Walk the dir's kept subdirs.
    Descend,
    /// Do not walk below this dir (a Helm chart dir), but go on elsewhere.
    Prune,
    /// End the whole walk.
    Stop,
}

/// Depth-first walk of `root` in sorted name order. Calls
/// `on_dir(dir, files)` for each kept dir with its kept regular files.
///
/// The root itself is never skipped (Requirement 1.2). Below it, dirs that
/// start with `.` or are named `.terraform` are skipped as before, plus every
/// dir and file `excl` skips. Skipped dirs and files are not visited and do
/// not count toward `limits`. Symbolic links are not followed, and entries
/// whose names are not valid UTF-8 are skipped, as in the Walker.
pub(crate) fn walk_tree(
    root: &Path,
    excl: &Exclusions,
    limits: TreeLimits,
    on_dir: &mut dyn FnMut(&Path, &[PathBuf]) -> Flow,
) {
    let mut state = State {
        root,
        excl,
        limits,
        dirs: 0,
        files: 0,
    };
    let _ = state.visit(root, 0, on_dir);
}

struct State<'a> {
    root: &'a Path,
    excl: &'a Exclusions,
    limits: TreeLimits,
    dirs: usize,
    files: usize,
}

/// Returned by `visit` when the walk must end.
struct Halt;

impl State<'_> {
    fn visit(
        &mut self,
        dir: &Path,
        depth: usize,
        on_dir: &mut dyn FnMut(&Path, &[PathBuf]) -> Flow,
    ) -> Result<(), Halt> {
        if self.dirs >= self.limits.max_dirs || self.files >= self.limits.max_files {
            return Err(Halt);
        }
        self.dirs += 1;
        let mut entries: Vec<(String, PathBuf, bool)> = Vec::new();
        if let Ok(rd) = std::fs::read_dir(dir) {
            for e in rd.filter_map(Result::ok) {
                let Ok(name) = e.file_name().into_string() else {
                    continue;
                };
                let Ok(ty) = e.file_type() else { continue };
                if ty.is_dir() || ty.is_file() {
                    entries.push((name, e.path(), ty.is_dir()));
                }
            }
        }
        entries.sort_by(|a, b| a.0.cmp(&b.0));
        let mut files = Vec::new();
        let mut subdirs = Vec::new();
        for (name, path, is_dir) in entries {
            let Some(rel) = rel_path(self.root, &path) else {
                continue;
            };
            if is_dir {
                if !name.starts_with('.') && name != ".terraform" && !self.excl.skip_dir(&rel) {
                    subdirs.push(path);
                }
            } else if !self.excl.skip_file(&rel) {
                files.push(path);
            }
        }
        let room = self.limits.max_files - self.files;
        files.truncate(room);
        self.files += files.len();
        match on_dir(dir, &files) {
            Flow::Stop => return Err(Halt),
            Flow::Prune => return Ok(()),
            Flow::Descend => {}
        }
        if depth >= self.limits.max_depth {
            return Ok(());
        }
        for d in subdirs {
            self.visit(&d, depth + 1, on_dir)?;
        }
        Ok(())
    }
}

/// What IaC discovery finds below a scan root, as absolute paths under the
/// canonical root, each list sorted.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct Discovered {
    /// Helm chart dirs (dirs with a kept `Chart.yaml`, not below another).
    pub charts: Vec<PathBuf>,
    /// Dirs with a kept kustomization file.
    pub kustomize: Vec<PathBuf>,
    /// Dirs with at least one kept `*.tf` file.
    pub terraform_dirs: Vec<PathBuf>,
    /// Kept `*.bicep` files.
    pub bicep_files: Vec<PathBuf>,
}

/// Runs the Helm, Kustomize, Terraform and Bicep discovery walks the engine
/// uses, with their real limits. An unreadable `root` yields nothing.
pub fn discover(root: &Path, excl: &Exclusions) -> Discovered {
    let Ok(root) = root.canonicalize() else {
        return Discovered::default();
    };
    let (charts, kustomize) = crate::render::discover(&root, excl);
    let mut terraform_dirs: Vec<PathBuf> = crate::engine::terraform_files(&root, excl)
        .iter()
        .filter_map(|f| f.parent().map(Path::to_path_buf))
        .collect();
    terraform_dirs.sort();
    terraform_dirs.dedup();
    let mut bicep_files = crate::bicep::discover(&root, excl);
    bicep_files.sort();
    Discovered {
        charts,
        kustomize,
        terraform_dirs,
        bicep_files,
    }
}

/// True when the Target-relative path `rel` (a file or a dir) is one the
/// Walker skips. The root (`""`) is never excluded.
pub(crate) fn is_excluded(excl: &Exclusions, rel: &str) -> bool {
    let rel = rel.trim_matches('/');
    if rel.is_empty() {
        return false;
    }
    if excl.root().join(rel).is_dir() {
        excl.skip_dir(rel)
    } else {
        excl.skip_file(rel)
    }
}
/// `p` relative to `root` with `/` separators; `None` outside `root`.
fn rel_path(root: &Path, p: &Path) -> Option<String> {
    let r = p.strip_prefix(root).ok()?;
    let mut parts = Vec::new();
    for c in r.components() {
        match c {
            Component::Normal(s) => parts.push(s.to_str()?),
            _ => return None,
        }
    }
    Some(parts.join("/"))
}

#[cfg(test)]
mod tests {
    use super::*;
    use bellu_scan_walker::WalkOptions;
    use std::fs;
    use std::sync::atomic::{AtomicU64, Ordering};

    /// Temp dir removed on drop.
    struct TempDir(PathBuf);
    impl TempDir {
        fn path(&self) -> &Path {
            &self.0
        }
    }
    impl Drop for TempDir {
        fn drop(&mut self) {
            let _ = fs::remove_dir_all(&self.0);
        }
    }
    fn tempdir() -> TempDir {
        static N: AtomicU64 = AtomicU64::new(0);
        let n = N.fetch_add(1, Ordering::Relaxed);
        let p = std::env::temp_dir().join(format!("bellu-iac-discover-{}-{n}", std::process::id()));
        let _ = fs::remove_dir_all(&p);
        fs::create_dir_all(&p).unwrap();
        TempDir(p)
    }

    const BIG: TreeLimits = TreeLimits {
        max_depth: 16,
        max_dirs: 1000,
        max_files: 1000,
    };

    fn tree(files: &[&str]) -> TempDir {
        let t = tempdir();
        for f in files {
            let p = t.path().join(f);
            fs::create_dir_all(p.parent().unwrap()).unwrap();
            fs::write(p, "x").unwrap();
        }
        t
    }

    /// `(dir, files)` pairs as root-relative strings, in visit order.
    fn run(root: &Path, opts: &WalkOptions, limits: TreeLimits) -> Vec<(String, Vec<String>)> {
        let excl = Exclusions::new(root, opts).unwrap();
        let mut out = Vec::new();
        walk_tree(root, &excl, limits, &mut |d, fs| {
            let names = fs
                .iter()
                .map(|f| rel_path(root, f).unwrap())
                .collect::<Vec<_>>();
            out.push((rel_path(root, d).unwrap(), names));
            Flow::Descend
        });
        out
    }

    fn dirs(v: &[(String, Vec<String>)]) -> Vec<&str> {
        v.iter().map(|(d, _)| d.as_str()).collect()
    }

    #[test]
    fn sorted_and_skips_noise_dot_and_terraform_dirs() {
        let t = tree(&[
            "b/main.tf",
            "a/x.yaml",
            "node_modules/c/Chart.yaml",
            ".hidden/x.tf",
            "a/.terraform/m.tf",
            "Vendor/v.tf",
        ]);
        let out = run(t.path(), &WalkOptions::default(), BIG);
        assert_eq!(dirs(&out), ["", "Vendor", "a", "b"]);
        assert_eq!(out[2].1, ["a/x.yaml"]);
    }

    #[test]
    fn root_with_test_dir_name_is_walked() {
        let t = tempdir();
        let root = t.path().join("tests");
        fs::create_dir_all(root.join("fixtures")).unwrap();
        fs::write(root.join("main.tf"), "x").unwrap();
        fs::write(root.join("main_test.tf"), "x").unwrap();
        fs::write(root.join("fixtures/f.tf"), "x").unwrap();
        let opts = WalkOptions {
            skip_tests: true,
            ..WalkOptions::default()
        };
        let out = run(&root, &opts, BIG);
        assert_eq!(dirs(&out), [""]);
        assert_eq!(out[0].1, ["main.tf"]);
    }

    #[test]
    fn globs_and_gitignore_apply() {
        let t = tree(&["keep/a.tf", "gen/b.tf", "ign/c.tf", "keep/skip.tf"]);
        fs::write(t.path().join(".gitignore"), "ign/\n").unwrap();
        let opts = WalkOptions {
            ignore_globs: vec!["gen/**".into(), "**/skip.tf".into()],
            ..WalkOptions::default()
        };
        let out = run(t.path(), &opts, BIG);
        assert_eq!(dirs(&out), ["", "keep"]);
        assert_eq!(out[1].1, ["keep/a.tf"]);
    }

    #[test]
    fn skipped_entries_do_not_count_toward_limits() {
        let t = tree(&[
            "node_modules/a/x.tf",
            "vendor/b/y.tf",
            "z/ok.tf",
            "z/ok_test.tf",
        ]);
        let opts = WalkOptions {
            skip_tests: true,
            ..WalkOptions::default()
        };
        let limits = TreeLimits {
            max_depth: 1,
            max_dirs: 2,
            max_files: 1,
        };
        let out = run(t.path(), &opts, limits);
        assert_eq!(dirs(&out), ["", "z"]);
        assert_eq!(out[1].1, ["z/ok.tf"]);
    }

    #[test]
    fn prune_and_stop() {
        let t = tree(&["a/Chart.yaml", "a/charts/s/Chart.yaml", "b/x", "c/y"]);
        let excl = Exclusions::new(t.path(), &WalkOptions::default()).unwrap();
        let mut seen = Vec::new();
        walk_tree(t.path(), &excl, BIG, &mut |d, _| {
            let r = rel_path(t.path(), d).unwrap();
            let flow = match r.as_str() {
                "a" => Flow::Prune,
                "b" => Flow::Stop,
                _ => Flow::Descend,
            };
            seen.push(r);
            flow
        });
        assert_eq!(seen, ["", "a", "b"]);
    }

    #[test]
    fn depth_limit() {
        let t = tree(&["a/b/c/x.tf"]);
        let limits = TreeLimits {
            max_depth: 1,
            ..BIG
        };
        let out = run(t.path(), &WalkOptions::default(), limits);
        assert_eq!(dirs(&out), ["", "a"]);
    }
}
