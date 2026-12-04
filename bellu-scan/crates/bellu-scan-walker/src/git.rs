//! GitSelection of files by git state: `--diff <ref>` and `--staged`
//! (Requirement 6.11 to 6.16).
//!
//! git runs as a subprocess without a shell, with a cleared environment and
//! fixed `-c` overrides, so that repository or user configuration (hooks,
//! fsmonitor, external diff drivers, pagers, aliases) cannot run code or
//! change the output. Every path argument follows `--`; a ref is checked for
//! option look-alikes and resolved to a commit id before it reaches a diff.
//!
//! Design notes: `~/scanner-ref/notes/walker.md` section "Git selection".

use std::collections::{BTreeMap, BTreeSet};
use std::fmt;
use std::io;
use std::path::{Path, PathBuf};
use std::process::{Command, Stdio};

/// Which files a scan covers, as asked on the command line.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum GitMode {
    /// Files added, modified or renamed between the ref and the working tree
    /// (`--diff <ref>`); new files that git does not track yet count as added.
    Diff(String),
    /// Files in the git index, read from the index (`--staged`).
    Staged,
}

/// Why a git selection could not be made. Every case exits with code 2.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum GitError {
    /// The Target is not inside a git working tree.
    NotARepo { path: PathBuf, message: String },
    /// The `--diff` ref is not a commit of the repository.
    UnknownRef(String),
    /// The `--diff` ref is not acceptable (empty, option-like, control char).
    InvalidRef { value: String, reason: &'static str },
    /// git could not be run or failed in another way.
    Git(String),
}

impl fmt::Display for GitError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            GitError::NotARepo { path, message } => write!(
                f,
                "--diff and --staged need a git repository; {} is not inside one ({message})",
                path.display()
            ),
            GitError::UnknownRef(r) => write!(f, "unknown git ref `{r}` for --diff"),
            GitError::InvalidRef { value, reason } => {
                write!(f, "invalid --diff ref `{}`: {reason}", value.escape_debug())
            }
            GitError::Git(m) => write!(f, "git failed: {m}"),
        }
    }
}

impl std::error::Error for GitError {}

/// The files a git-based scan covers. Paths are relative to the Target
/// directory (to its parent when the Target is a single file) and use `/`.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct GitSelection {
    paths: BTreeSet<String>,
    /// Ancestor directories of `paths`, to prune the walk.
    dirs: BTreeSet<String>,
    /// Staged mode: path to blob id, content comes from the index.
    blobs: Option<BTreeMap<String, String>>,
    /// Directory git runs in.
    git_dir: PathBuf,
}

impl GitSelection {
    /// Builds a selection from plain paths (no git involved); for tests and
    /// callers that already know the file list.
    pub fn from_paths(paths: impl IntoIterator<Item = String>) -> Self {
        Self::build(paths.into_iter().collect(), None, PathBuf::new())
    }

    fn build(
        paths: BTreeSet<String>,
        blobs: Option<BTreeMap<String, String>>,
        git_dir: PathBuf,
    ) -> Self {
        let mut dirs = BTreeSet::new();
        for p in &paths {
            let mut end = 0;
            while let Some(i) = p[end..].find('/') {
                end += i;
                dirs.insert(p[..end].to_owned());
                end += 1;
            }
        }
        GitSelection {
            paths,
            dirs,
            blobs,
            git_dir,
        }
    }

    /// Resolves `mode` for the Target. The Target may be a directory below
    /// the repository root or a single file.
    pub fn resolve(target: &Path, mode: &GitMode) -> Result<GitSelection, GitError> {
        let abs = std::fs::canonicalize(target)
            .map_err(|e| GitError::Git(format!("cannot resolve {}: {e}", target.display())))?;
        let dir = if abs.is_dir() {
            abs.clone()
        } else {
            abs.parent().map(Path::to_path_buf).unwrap_or(abs.clone())
        };
        let inside = run(&dir, &["rev-parse", "--is-inside-work-tree"]);
        match inside {
            Ok(out) if out.trim_ascii() == b"true" => {}
            Ok(_) => {
                return Err(GitError::NotARepo {
                    path: target.to_path_buf(),
                    message: "not inside a working tree".to_owned(),
                });
            }
            Err(RunError::Spawn(e)) => return Err(GitError::Git(e)),
            Err(RunError::Failed(m)) => {
                return Err(GitError::NotARepo {
                    path: target.to_path_buf(),
                    message: m,
                });
            }
        }
        let (mut paths, mut blobs) = match mode {
            GitMode::Diff(r) => (diff_paths(&dir, r)?, None),
            GitMode::Staged => {
                let blobs = staged_blobs(&dir)?;
                (blobs.keys().cloned().collect(), Some(blobs))
            }
        };
        if abs.is_file()
            && let Some(name) = abs.file_name().and_then(|n| n.to_str())
        {
            paths.retain(|p| p == name);
            if let Some(b) = blobs.as_mut() {
                b.retain(|p, _| p == name);
            }
        }
        add_companions(&dir, &mut paths, blobs.as_mut())?;
        Ok(Self::build(paths, blobs, dir))
    }

    /// The selected files, sorted.
    pub fn paths(&self) -> impl Iterator<Item = &str> {
        self.paths.iter().map(String::as_str)
    }

    /// True when `rel` is selected.
    pub fn contains(&self, rel: &str) -> bool {
        self.paths.contains(rel)
    }

    /// True when a selected file lies below the directory `rel`.
    pub fn has_dir(&self, rel: &str) -> bool {
        self.dirs.contains(rel)
    }

    /// True when file content comes from the git index.
    pub fn is_staged(&self) -> bool {
        self.blobs.is_some()
    }

    /// The index blob of `rel` in a staged selection.
    pub(crate) fn blob(&self, rel: &str) -> Option<&str> {
        self.blobs.as_ref()?.get(rel).map(String::as_str)
    }

    pub(crate) fn blob_size(&self, oid: &str) -> io::Result<u64> {
        let out = self.cat(&["-s", oid])?;
        String::from_utf8_lossy(&out)
            .trim()
            .parse()
            .map_err(|_| io::Error::other("bad blob size"))
    }

    pub(crate) fn blob_content(&self, oid: &str) -> io::Result<Vec<u8>> {
        self.cat(&["blob", oid])
    }

    fn cat(&self, args: &[&str]) -> io::Result<Vec<u8>> {
        if !args.last().is_some_and(|o| is_oid(o)) {
            return Err(io::Error::other("bad object id"));
        }
        run(&self.git_dir, &[&["cat-file"], args].concat()).map_err(|e| match e {
            RunError::Spawn(m) | RunError::Failed(m) => io::Error::other(m),
        })
    }
}

fn is_oid(s: &str) -> bool {
    matches!(s.len(), 40 | 64) && s.bytes().all(|b| b.is_ascii_hexdigit())
}

enum RunError {
    Spawn(String),
    Failed(String),
}

/// The git command line shared by every call: no pager, no lock files, paths
/// taken literally, and config that could run code switched off.
fn command(dir: &Path) -> Command {
    let mut c = Command::new("git");
    c.env_clear();
    if let Some(path) = std::env::var_os("PATH") {
        c.env("PATH", path);
    }
    c.env("GIT_CONFIG_NOSYSTEM", "1")
        .env("GIT_CONFIG_GLOBAL", "/dev/null")
        .env("GIT_TERMINAL_PROMPT", "0")
        .env("GIT_OPTIONAL_LOCKS", "0")
        .env("GIT_PAGER", "cat")
        .env("LC_ALL", "C");
    c.args([
        "--no-pager",
        "--literal-pathspecs",
        "-c",
        "core.fsmonitor=false",
        "-c",
        "core.hooksPath=/dev/null",
        "-c",
        "core.pager=cat",
        "-c",
        "core.quotePath=false",
        "-c",
        "core.untrackedCache=false",
        "-c",
        "diff.renames=true",
        "-c",
        "protocol.ext.allow=never",
    ]);
    c.current_dir(dir)
        .stdin(Stdio::null())
        .stderr(Stdio::piped());
    c
}

fn run(dir: &Path, args: &[&str]) -> Result<Vec<u8>, RunError> {
    let out = command(dir)
        .args(args)
        .output()
        .map_err(|e| RunError::Spawn(format!("cannot run git: {e}")))?;
    if out.status.success() {
        return Ok(out.stdout);
    }
    let stderr = String::from_utf8_lossy(&out.stderr);
    let first = stderr.lines().next().unwrap_or("").trim();
    Err(RunError::Failed(if first.is_empty() {
        format!("git exited with {}", out.status)
    } else {
        first.to_owned()
    }))
}

fn git_err(e: RunError) -> GitError {
    match e {
        RunError::Spawn(m) | RunError::Failed(m) => GitError::Git(m),
    }
}

/// Rejects text that git could read as an option or that is not a ref name.
fn validate_ref(r: &str) -> Result<(), GitError> {
    let bad = |reason| {
        Err(GitError::InvalidRef {
            value: r.to_owned(),
            reason,
        })
    };
    if r.is_empty() {
        return bad("the ref is empty");
    }
    if r.starts_with('-') {
        return bad("a ref must not start with `-`");
    }
    if r.chars().any(|c| c.is_control() || c.is_whitespace()) {
        return bad("a ref must not contain whitespace or control characters");
    }
    Ok(())
}

/// Resolves `r` to a commit id. The id, not the text, goes to later calls.
fn resolve_commit(dir: &Path, r: &str) -> Result<String, GitError> {
    validate_ref(r)?;
    let spec = format!("{r}^{{commit}}");
    match run(
        dir,
        &[
            "rev-parse",
            "--verify",
            "--quiet",
            "--end-of-options",
            &spec,
        ],
    ) {
        Ok(out) => {
            let oid = String::from_utf8_lossy(&out).trim().to_owned();
            if is_oid(&oid) {
                Ok(oid)
            } else {
                Err(GitError::UnknownRef(r.to_owned()))
            }
        }
        Err(RunError::Failed(_)) => Err(GitError::UnknownRef(r.to_owned())),
        Err(e) => Err(git_err(e)),
    }
}

/// One entry of `git diff --raw -z`.
struct RawEntry {
    mode: String,
    oid: String,
    path: String,
}

/// Parses `git diff --raw -z` output into the new side of each entry.
/// Entries with a path that is not UTF-8 are left out.
fn parse_raw(out: &[u8]) -> Vec<RawEntry> {
    let mut tokens = out.split(|b| *b == 0).filter(|t| !t.is_empty());
    let mut entries = Vec::new();
    while let Some(meta) = tokens.next() {
        let Ok(meta) = std::str::from_utf8(meta) else {
            continue;
        };
        let Some(meta) = meta.strip_prefix(':') else {
            continue;
        };
        let fields: Vec<&str> = meta.split(' ').collect();
        let [_, new_mode, _, new_oid, status] = fields[..] else {
            continue;
        };
        let paths = if matches!(status.as_bytes().first(), Some(b'R' | b'C')) {
            2
        } else {
            1
        };
        let mut last = None;
        for _ in 0..paths {
            last = tokens.next();
        }
        if let Some(Ok(path)) = last.map(std::str::from_utf8) {
            entries.push(RawEntry {
                mode: new_mode.to_owned(),
                oid: new_oid.to_owned(),
                path: path.to_owned(),
            });
        }
    }
    entries
}

fn diff_paths(dir: &Path, r: &str) -> Result<BTreeSet<String>, GitError> {
    let oid = resolve_commit(dir, r)?;
    let out = run(
        dir,
        &[
            "diff",
            "--raw",
            "-z",
            "-M",
            "--diff-filter=AMR",
            "--no-ext-diff",
            "--no-textconv",
            "--no-color",
            "--no-abbrev",
            "--relative",
            &oid,
            "--",
        ],
    )
    .map_err(git_err)?;
    let mut paths: BTreeSet<String> = parse_raw(&out)
        .into_iter()
        .filter(|e| e.mode != "160000")
        .map(|e| e.path)
        .collect();
    let untracked = run(
        dir,
        &["ls-files", "-z", "--others", "--exclude-standard", "--"],
    )
    .map_err(git_err)?;
    paths.extend(
        untracked
            .split(|b| *b == 0)
            .filter(|p| !p.is_empty())
            .filter_map(|p| std::str::from_utf8(p).ok())
            .map(str::to_owned),
    );
    Ok(paths)
}

fn staged_blobs(dir: &Path) -> Result<BTreeMap<String, String>, GitError> {
    let out = run(
        dir,
        &[
            "diff",
            "--cached",
            "--raw",
            "-z",
            "-M",
            "--diff-filter=AMR",
            "--no-ext-diff",
            "--no-textconv",
            "--no-color",
            "--no-abbrev",
            "--relative",
            "--",
        ],
    )
    .map_err(git_err)?;
    Ok(parse_raw(&out)
        .into_iter()
        .filter(|e| matches!(e.mode.as_str(), "100644" | "100755") && is_oid(&e.oid))
        .map(|e| (e.path, e.oid))
        .collect())
}

/// Lockfiles that a changed manifest pulls in, by manifest file name
/// (Requirement 6.16: the sbom and vuln Engines read whole lockfiles; a
/// manifest edit changes what its lockfile resolves).
const COMPANIONS: &[(&str, &[&str])] = &[
    (
        "package.json",
        &[
            "package-lock.json",
            "npm-shrinkwrap.json",
            "pnpm-lock.yaml",
            "yarn.lock",
            "bun.lock",
        ],
    ),
    ("pyproject.toml", &["poetry.lock", "uv.lock"]),
    ("Pipfile", &["Pipfile.lock"]),
    ("go.mod", &["go.sum"]),
    ("Cargo.toml", &["Cargo.lock"]),
    ("composer.json", &["composer.lock"]),
    ("Gemfile", &["Gemfile.lock"]),
    ("pubspec.yaml", &["pubspec.lock"]),
    ("mix.exs", &["mix.lock"]),
    ("Podfile", &["Podfile.lock"]),
    ("Package.swift", &["Package.resolved"]),
    ("stack.yaml", &["stack.yaml.lock"]),
    ("build.gradle", &["gradle.lockfile"]),
    ("build.gradle.kts", &["gradle.lockfile"]),
    ("conanfile.txt", &["conan.lock"]),
    ("conanfile.py", &["conan.lock"]),
];

/// The paths of the lockfiles that go with the manifest at `path`, in the
/// same directory. Empty for any other file.
pub fn companion_lockfiles(path: &str) -> Vec<String> {
    let (dir, base) = path.rsplit_once('/').map_or(("", path), |(d, b)| (d, b));
    let join = |name: &str| {
        if dir.is_empty() {
            name.to_owned()
        } else {
            format!("{dir}/{name}")
        }
    };
    let mut out: Vec<String> = COMPANIONS
        .iter()
        .filter(|(m, _)| *m == base)
        .flat_map(|(_, locks)| locks.iter().map(|l| join(l)))
        .collect();
    if base.ends_with(".csproj") || base.ends_with(".fsproj") || base.ends_with(".vbproj") {
        out.push(join("packages.lock.json"));
    }
    out
}

/// Adds the lockfiles of every selected manifest. In staged mode only
/// lockfiles that are in the index are added, with their index content;
/// otherwise a candidate that does not exist is dropped by the walk.
fn add_companions(
    dir: &Path,
    paths: &mut BTreeSet<String>,
    blobs: Option<&mut BTreeMap<String, String>>,
) -> Result<(), GitError> {
    let wanted: BTreeSet<String> = paths
        .iter()
        .flat_map(|p| companion_lockfiles(p))
        .filter(|p| !paths.contains(p))
        .collect();
    if wanted.is_empty() {
        return Ok(());
    }
    let Some(blobs) = blobs else {
        paths.extend(wanted);
        return Ok(());
    };
    let out = run(dir, &["ls-files", "-s", "-z", "--"]).map_err(git_err)?;
    for rec in out.split(|b| *b == 0).filter(|r| !r.is_empty()) {
        let Ok(rec) = std::str::from_utf8(rec) else {
            continue;
        };
        let Some((meta, path)) = rec.split_once('\t') else {
            continue;
        };
        let fields: Vec<&str> = meta.split(' ').collect();
        let [mode, oid, "0"] = fields[..] else {
            continue;
        };
        if wanted.contains(path) && matches!(mode, "100644" | "100755") && is_oid(oid) {
            paths.insert(path.to_owned());
            blobs.insert(path.to_owned(), oid.to_owned());
        }
    }
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn raw_output_yields_new_side_of_adds_and_renames() {
        let raw = b":000000 100644 0000000 aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa A\0new.rs\0\
:100644 100644 bbbbbbb cccccccccccccccccccccccccccccccccccccccc R090\0old.rs\0moved.rs\0";
        let got = parse_raw(raw);
        assert_eq!(got.len(), 2);
        assert_eq!(got[0].path, "new.rs");
        assert_eq!(got[1].path, "moved.rs");
        assert_eq!(got[1].mode, "100644");
    }

    #[test]
    fn refs_that_look_like_options_are_rejected() {
        for bad in ["", "--output=/tmp/x", "-p", "a b", "a\nb", "a\0b"] {
            assert!(
                matches!(validate_ref(bad), Err(GitError::InvalidRef { .. })),
                "{bad:?}"
            );
        }
        for good in ["HEAD", "HEAD~2", "origin/main", "v1.2.3", "@{upstream}"] {
            assert!(validate_ref(good).is_ok(), "{good}");
        }
    }

    #[test]
    fn manifests_pull_in_the_lockfiles_of_their_directory() {
        assert_eq!(
            companion_lockfiles("web/package.json")[0],
            "web/package-lock.json"
        );
        assert_eq!(companion_lockfiles("Cargo.toml"), ["Cargo.lock"]);
        assert_eq!(
            companion_lockfiles("app/App.csproj"),
            ["app/packages.lock.json"]
        );
        assert!(companion_lockfiles("src/main.rs").is_empty());
        assert!(companion_lockfiles("Cargo.lock").is_empty());
    }

    #[test]
    fn selection_knows_its_directories() {
        let s = GitSelection::from_paths(["a/b/c.txt".to_owned(), "d.txt".to_owned()]);
        assert!(s.has_dir("a") && s.has_dir("a/b"));
        assert!(!s.has_dir("a/b/c.txt") && !s.has_dir("x"));
        assert!(s.contains("d.txt"));
    }
}
