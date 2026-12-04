//! Symbol-level reachability for Go and Rust advisories (Req 16.8-16.10, 31.6).
//!
//! The question is whether code of the project can reach a function or method
//! an advisory names as vulnerable. The answer is `true`, `false` or
//! `unknown`:
//!
//! - The analysis only reads source files and parses them with tree-sitter.
//!   It never runs project code, `go`, `cargo`, `build.rs`, a build script or
//!   any other program, and it does not follow symbolic links.
//! - `true`: a path from `main` / `init` (or from the public API of a
//!   library) mentions the symbol.
//! - `false`: no such path exists and the source of every dependency is in
//!   the tree (`vendor/`), so nothing hides a call.
//! - `unknown`: no symbol data in the advisory, an ecosystem without support,
//!   dependency source that is not available, a source file that could not be
//!   read or parsed, or the time budget ran out.
//!
//! The graph is built from names, not types; see `go` and `rust` for what that
//! over-approximates.
mod go;
mod lex;
mod rust;
use crate::osv::Advisory;
use crate::record::Record;
use crate::version::{base_ecosystem, normalize_name};
use std::path::{Path, PathBuf};
use std::time::{Duration, Instant};
/// The default time budget of the whole analysis (Req 16.10).
pub const DEFAULT_BUDGET: Duration = Duration::from_secs(60);
/// Largest source file read.
const MAX_FILE_BYTES: u64 = 2 * 1024 * 1024;
/// Largest total of source bytes parsed.
pub(crate) const MAX_TOTAL_BYTES: usize = 256 * 1024 * 1024;
/// Most files of one language listed.
const MAX_FILES: usize = 40_000;
/// Most symbols read from one advisory.
const MAX_SYMBOLS: usize = 2_000;
const SKIP_DIRS: &[&str] = &[
    ".git",
    "node_modules",
    "target",
    "testdata",
    "tests",
    "benches",
    "examples",
];
/// The answer for one advisory.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Verdict {
    Yes,
    No,
    Unknown,
}
/// The time budget ran out.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct Timeout;
/// A Go package of an advisory and its vulnerable symbols.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct GoImport {
    pub path: String,
    pub symbols: Vec<String>,
}
/// The vulnerable symbols an advisory lists for a package.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Symbols {
    /// `ecosystem_specific.imports[]` of a Go advisory.
    Go(Vec<GoImport>),
    /// Canonical paths (`crate::Type::method`) of a Rust advisory.
    Rust(Vec<String>),
}
/// The symbols `advisory` lists for the package `name` of OSV ecosystem
/// `ecosystem`, or `None` when it lists none, for any other ecosystem, or
/// when one affected package is listed without symbols (then the whole
/// package is vulnerable, which this analysis does not model).
pub fn symbols_of(ecosystem: &str, name: &str, advisory: &Advisory) -> Option<Symbols> {
    let base = base_ecosystem(ecosystem).to_ascii_lowercase();
    if base != "go" && base != "crates.io" {
        return None;
    }
    let want = normalize_name(ecosystem, name);
    let mut go = Vec::new();
    let mut rust = Vec::new();
    for a in &advisory.affected {
        let Some(p) = &a.package else { continue };
        if !base_ecosystem(&p.ecosystem).eq_ignore_ascii_case(&base)
            || normalize_name(&p.ecosystem, &p.name) != want
        {
            continue;
        }
        let Some(es) = &a.ecosystem_specific else {
            continue;
        };
        if base == "go" {
            for imp in es
                .get("imports")
                .and_then(|v| v.as_array())
                .into_iter()
                .flatten()
            {
                let path = imp.get("path").and_then(|v| v.as_str()).unwrap_or("");
                let symbols: Vec<String> = imp
                    .get("symbols")
                    .and_then(|v| v.as_array())
                    .into_iter()
                    .flatten()
                    .filter_map(|s| s.as_str().map(str::to_owned))
                    .collect();
                if path.is_empty() || symbols.is_empty() {
                    return None;
                }
                go.push(GoImport {
                    path: path.to_owned(),
                    symbols,
                });
            }
        } else {
            let listed = es
                .get("affected_functions")
                .into_iter()
                .chain(es.pointer("/affects/functions"))
                .filter_map(|v| v.as_array());
            for list in listed {
                rust.extend(list.iter().filter_map(|s| s.as_str().map(str::to_owned)));
            }
        }
    }
    let n = go.iter().map(|i| i.symbols.len()).sum::<usize>() + rust.len();
    if n == 0 || n > MAX_SYMBOLS {
        return None;
    }
    Some(if base == "go" {
        Symbols::Go(go)
    } else {
        Symbols::Rust(rust)
    })
}
/// The symbols of every record of a group that matched the package. A record
/// without symbol data makes its answer `unknown`, so it is kept as `None`.
pub fn group_symbols(ecosystem: &str, name: &str, records: &[&Record]) -> Vec<Option<Symbols>> {
    records
        .iter()
        .map(|r| symbols_of(ecosystem, name, &r.osv))
        .collect()
}
/// Combines the answers of the records of one alias group: reachable when any
/// record is, not reachable when all are, `unknown` otherwise.
pub fn combine(answers: &[Verdict]) -> Verdict {
    if answers.contains(&Verdict::Yes) {
        Verdict::Yes
    } else if !answers.is_empty() && answers.iter().all(|a| *a == Verdict::No) {
        Verdict::No
    } else {
        Verdict::Unknown
    }
}
/// A source file found under the target.
pub(crate) struct SrcFile {
    pub abs: PathBuf,
    /// Relative to the target root.
    pub rel: PathBuf,
    /// Below a `vendor` directory.
    pub vendored: bool,
}
/// Source files and manifests under the target, read once.
pub(crate) struct Sources {
    pub go_files: Vec<SrcFile>,
    pub rs_files: Vec<SrcFile>,
    /// (directory relative to the root, module path)
    go_mods: Vec<(PathBuf, String)>,
    /// (directory relative to the root, crate name)
    crates: Vec<(PathBuf, String)>,
    pub go_vendor_complete: bool,
    pub rust_vendor_complete: bool,
    /// The walk stopped early (file count limit or the budget).
    pub truncated: bool,
}
fn module_of(go_mod: &str) -> Option<String> {
    go_mod.lines().find_map(|l| {
        let l = l.trim();
        let m = l.strip_prefix("module")?;
        if !m.starts_with(char::is_whitespace) {
            return None;
        }
        Some(m.trim().trim_matches(['"', '`']).to_owned()).filter(|m| !m.is_empty())
    })
}
fn crate_name_of(cargo_toml: &str) -> Option<String> {
    let mut in_package = false;
    for l in cargo_toml.lines() {
        let l = l.trim();
        if l.starts_with('[') {
            in_package = l == "[package]";
        } else if in_package && let Some(rest) = l.strip_prefix("name") {
            let v = rest.trim_start().strip_prefix('=')?.trim();
            return Some(v.trim_matches(['"', '\'']).to_owned()).filter(|n| !n.is_empty());
        }
    }
    None
}
fn read_small(p: &Path) -> Option<String> {
    let meta = std::fs::metadata(p).ok()?;
    if meta.len() > MAX_FILE_BYTES {
        return None;
    }
    std::fs::read_to_string(p).ok()
}
impl Sources {
    fn collect(root: &Path, deadline: Instant) -> Result<Sources, Timeout> {
        let mut s = Sources {
            go_files: Vec::new(),
            rs_files: Vec::new(),
            go_mods: Vec::new(),
            crates: Vec::new(),
            go_vendor_complete: false,
            rust_vendor_complete: false,
            truncated: false,
        };
        let mut stack = vec![PathBuf::new()];
        while let Some(rel) = stack.pop() {
            if Instant::now() > deadline {
                return Err(Timeout);
            }
            let Ok(rd) = std::fs::read_dir(root.join(&rel)) else {
                s.truncated = true;
                continue;
            };
            let mut entries: Vec<_> = rd.filter_map(Result::ok).collect();
            entries.sort_by_key(std::fs::DirEntry::file_name);
            let vendored = rel.components().any(|c| c.as_os_str() == "vendor");
            for e in entries {
                // `file_type` does not follow symbolic links, which are skipped.
                let Ok(ft) = e.file_type() else { continue };
                let name = e.file_name().to_string_lossy().into_owned();
                let child = rel.join(&name);
                if ft.is_dir() {
                    if !SKIP_DIRS.contains(&name.as_str()) {
                        stack.push(child);
                    }
                    continue;
                }
                if !ft.is_file() {
                    continue;
                }
                let abs = e.path();
                match name.as_str() {
                    "go.mod" if !vendored => {
                        if let Some(m) = read_small(&abs).as_deref().and_then(module_of) {
                            s.go_mods.push((rel.clone(), m));
                        }
                    }
                    "modules.txt" if rel.file_name().is_some_and(|n| n == "vendor") => {
                        s.go_vendor_complete = true;
                    }
                    "Cargo.toml" => {
                        if let Some(n) = read_small(&abs).as_deref().and_then(crate_name_of) {
                            if vendored {
                                s.rust_vendor_complete = true;
                            }
                            s.crates.push((rel.clone(), n));
                        }
                    }
                    n if n.ends_with(".go") && !n.ends_with("_test.go") => {
                        if s.go_files.len() >= MAX_FILES || meta_too_big(&e) {
                            s.truncated = true;
                        } else {
                            s.go_files.push(SrcFile {
                                abs,
                                rel: child,
                                vendored,
                            });
                        }
                    }
                    n if n.ends_with(".rs") && n != "build.rs" => {
                        if s.rs_files.len() >= MAX_FILES || meta_too_big(&e) {
                            s.truncated = true;
                        } else {
                            s.rs_files.push(SrcFile {
                                abs,
                                rel: child,
                                vendored,
                            });
                        }
                    }
                    _ => {}
                }
            }
        }
        // A vendored crate only counts for `closed` when it is a directory of
        // `vendor/`; the Go marker is `vendor/modules.txt`.
        Ok(s)
    }
    /// The import path of the package a Go file belongs to.
    pub(crate) fn go_import_path(&self, f: &SrcFile) -> String {
        let dir = f.rel.parent().unwrap_or(Path::new(""));
        let comps = |p: &Path| -> Vec<String> {
            p.components()
                .map(|c| c.as_os_str().to_string_lossy().into_owned())
                .collect()
        };
        let parts = comps(dir);
        if f.vendored
            && let Some(i) = parts.iter().position(|c| c == "vendor")
        {
            return parts[i + 1..].join("/");
        }
        let best = self
            .go_mods
            .iter()
            .filter(|(d, _)| dir.starts_with(d))
            .max_by_key(|(d, _)| d.components().count());
        match best {
            Some((d, module)) => {
                let rest = comps(dir.strip_prefix(d).unwrap_or(dir));
                std::iter::once(module.clone())
                    .chain(rest)
                    .collect::<Vec<_>>()
                    .join("/")
            }
            None => parts.join("/"),
        }
    }
    /// The crate a Rust file belongs to: the nearest `Cargo.toml` above it.
    pub(crate) fn crate_of(&self, f: &SrcFile) -> Option<String> {
        let dir = f.rel.parent().unwrap_or(Path::new(""));
        self.crates
            .iter()
            .filter(|(d, _)| dir.starts_with(d))
            .max_by_key(|(d, _)| d.components().count())
            .map(|(_, n)| n.clone())
    }
}
fn meta_too_big(e: &std::fs::DirEntry) -> bool {
    e.metadata().map_or(true, |m| m.len() > MAX_FILE_BYTES)
}
/// Builds the call graphs on first use and answers queries within a budget.
pub struct Analyzer {
    root: PathBuf,
    deadline: Instant,
    timed_out: bool,
    sources: Option<Sources>,
    go: Option<Option<go::GoProject>>,
    rust: Option<Option<rust::RustProject>>,
}
impl Analyzer {
    /// An analyzer for the source tree at `root` that gives up `budget` from now.
    pub fn new(root: PathBuf, budget: Duration) -> Self {
        Analyzer {
            root,
            deadline: Instant::now() + budget,
            timed_out: false,
            sources: None,
            go: None,
            rust: None,
        }
    }
    /// Whether the budget ran out. Every later answer is `unknown`.
    pub fn timed_out(&self) -> bool {
        self.timed_out
    }
    /// The answer for one advisory's symbols.
    pub fn verdict(&mut self, symbols: &Symbols) -> Verdict {
        match self.try_verdict(symbols) {
            Ok(v) => v,
            Err(Timeout) => {
                self.timed_out = true;
                Verdict::Unknown
            }
        }
    }
    fn try_verdict(&mut self, symbols: &Symbols) -> Result<Verdict, Timeout> {
        if self.timed_out || Instant::now() >= self.deadline {
            return Err(Timeout);
        }
        if self.sources.is_none() {
            self.sources = Some(Sources::collect(&self.root, self.deadline)?);
        }
        let Some(src) = self.sources.as_ref() else {
            return Ok(Verdict::Unknown);
        };
        match symbols {
            Symbols::Go(imports) => {
                if self.go.is_none() {
                    self.go = Some(go::GoProject::build(src, self.deadline)?);
                }
                match self.go.as_mut().and_then(Option::as_mut) {
                    Some(p) => p.verdict(imports, self.deadline),
                    None => Ok(Verdict::Unknown),
                }
            }
            Symbols::Rust(functions) => {
                if self.rust.is_none() {
                    self.rust = Some(rust::RustProject::build(src, self.deadline)?);
                }
                match self.rust.as_mut().and_then(Option::as_mut) {
                    Some(p) => p.verdict(functions, self.deadline),
                    None => Ok(Verdict::Unknown),
                }
            }
        }
    }
}
