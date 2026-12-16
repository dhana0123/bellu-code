//! Clean-room provenance checks for `bellu-scan/` (Requirements 37 and 43.9).
//!
//! - [`check_names`]: a reference tool name (word match, any case) in a
//!   source, rule, manifest or script file is a violation, except under the
//!   allow-listed paths (see [`is_name_allowed`]).
//! - [`check_copied`]: normalized-line comparison with the reference corpus.
//!   A source file is flagged when it has a window of [`WINDOW`] consecutive
//!   non-blank lines (with enough characters) that also appears in a
//!   reference file, or a run of `min_line_run` consecutive lines that each
//!   have [`MIN_LINE_CHARS`] or more characters and each appear in the corpus.
//!   Comment, import and package lines are ignored.
use std::collections::HashMap;
use std::fmt;
use std::fs;
use std::hash::{DefaultHasher, Hash, Hasher};
use std::io;
use std::path::{Path, PathBuf};

/// Reference tool names that must not appear in source or rules. Compared
/// case-insensitively on word boundaries.
pub const FORBIDDEN_NAMES: &[&str] = &[
    "gitleaks",
    "trufflehog",
    "semgrep",
    "trivy",
    "kics",
    "checkov",
    "syft",
    "grype",
    "osv-scanner",
    "osv-scalibr",
    "scalibr",
    "foxguard",
    "0security",
];
/// Consecutive lines in one shingle.
pub const WINDOW: usize = 8;
/// Minimum total characters in a shingle (keeps `}` / `)` stacks out).
pub const MIN_WINDOW_CHARS: usize = 120;
/// Minimum characters for a line to count in a duplicated line run.
pub const MIN_LINE_CHARS: usize = 25;
/// Folders never scanned.
const SKIP_DIRS: &[&str] = &["target", ".git", "node_modules"];
/// Extensions scanned by the name check.
const NAME_EXTS: &[&str] = &[
    "rs",
    "toml",
    "py",
    "rego",
    "yaml",
    "yml",
    "tf",
    "sh",
    "json",
    "txt",
    "dockerfile",
    "js",
    "ts",
    "go",
    "java",
    "lock",
];
/// Extensions compared by the copied-code check.
const CODE_EXTS: &[&str] = &[
    "rs", "go", "py", "rego", "yaml", "yml", "toml", "js", "ts", "java", "sh", "tf",
];
const MAX_FILE: u64 = 2 * 1024 * 1024;

/// A forbidden name found at a location.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct NameViolation {
    pub file: PathBuf,
    pub line: usize,
    pub name: String,
}
impl fmt::Display for NameViolation {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(
            f,
            "{}:{}: forbidden reference name \"{}\"",
            self.file.display(),
            self.line,
            self.name
        )
    }
}
/// Result of [`check_names`].
#[derive(Debug, Default)]
pub struct NameReport {
    pub files: usize,
    pub violations: Vec<NameViolation>,
}
/// Tuning for [`check_copied`].
#[derive(Debug, Clone)]
pub struct CopyOptions {
    /// Consecutive duplicated long lines that count as a copy.
    pub min_line_run: usize,
}
impl Default for CopyOptions {
    fn default() -> Self {
        Self { min_line_run: 5 }
    }
}
/// A suspected copied region.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct CopyFinding {
    pub file: PathBuf,
    pub line: usize,
    pub kind: &'static str,
    pub length: usize,
    pub reference: PathBuf,
}
impl fmt::Display for CopyFinding {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(
            f,
            "{}:{}: {} of {} line(s) also in reference file {}",
            self.file.display(),
            self.line,
            self.kind,
            self.length,
            self.reference.display()
        )
    }
}
/// Result of [`check_copied`].
#[derive(Debug, Default)]
pub struct CopyReport {
    pub files: usize,
    pub reference_files: usize,
    pub findings: Vec<CopyFinding>,
}

/// Reference corpus location: `BELLU_SCAN_REFERENCE`, else `~/scanner-ref`.
pub fn default_reference() -> Option<PathBuf> {
    if let Some(v) = std::env::var_os("BELLU_SCAN_REFERENCE") {
        return Some(PathBuf::from(v));
    }
    std::env::var_os("HOME").map(|h| PathBuf::from(h).join("scanner-ref"))
}

/// Paths (relative to the root, `/` separated) where a reference name is
/// legitimate: provenance and prose docs, Markdown, benchmarks, test
/// folders and test modules, fixtures, and this tool itself.
pub fn is_name_allowed(rel: &str) -> bool {
    let rel = rel.replace('\\', "/");
    let lower = rel.to_ascii_lowercase();
    if lower.ends_with(".md") || lower.starts_with("docs/") || lower.starts_with("bench/") {
        return true;
    }
    if lower.starts_with("tools/bench/")
        || lower.starts_with("tools/provenance-check/")
        || lower.starts_with("testdata/")
    {
        return true;
    }
    let mut parts = lower.split('/').peekable();
    while let Some(p) = parts.next() {
        let is_last = parts.peek().is_none();
        if !is_last && (p == "tests" || p == "testdata" || p == "fixtures") {
            return true;
        }
        if is_last && (p == "tests.rs" || p.ends_with("_test.rs")) {
            return true;
        }
    }
    false
}

fn ext_of(p: &Path) -> String {
    p.extension()
        .map(|e| e.to_string_lossy().to_ascii_lowercase())
        .unwrap_or_default()
}

fn walk(dir: &Path, out: &mut Vec<PathBuf>, skip: &dyn Fn(&Path) -> bool) -> io::Result<()> {
    let mut entries: Vec<_> = fs::read_dir(dir)?.collect::<Result<_, _>>()?;
    entries.sort_by_key(|e| e.file_name());
    for e in entries {
        let path = e.path();
        let ty = e.file_type()?;
        let name = e.file_name().to_string_lossy().into_owned();
        if ty.is_dir() {
            if !SKIP_DIRS.contains(&name.as_str()) && !skip(&path) {
                walk(&path, out, skip)?;
            }
        } else if ty.is_file() {
            out.push(path);
        }
    }
    Ok(())
}

fn rel_of(root: &Path, p: &Path) -> String {
    p.strip_prefix(root)
        .unwrap_or(p)
        .to_string_lossy()
        .replace('\\', "/")
}

fn is_word_byte(b: u8) -> bool {
    b.is_ascii_alphanumeric() || b == b'_'
}

/// Forbidden names in `line` (word-boundary, case-insensitive).
pub fn names_in_line(line: &str) -> Vec<&'static str> {
    let lower = line.to_ascii_lowercase();
    let bytes = lower.as_bytes();
    let mut found = Vec::new();
    for &name in FORBIDDEN_NAMES {
        let mut from = 0;
        while let Some(i) = lower[from..].find(name) {
            let start = from + i;
            let end = start + name.len();
            let before = start == 0 || !is_word_byte(bytes[start - 1]);
            let after = end >= bytes.len() || !is_word_byte(bytes[end]);
            if before && after {
                found.push(name);
                break;
            }
            from = start + 1;
        }
    }
    found
}

/// Scan `root` for forbidden names outside the allow-listed paths.
pub fn check_names(root: &Path) -> io::Result<NameReport> {
    let mut files = Vec::new();
    walk(root, &mut files, &|_| false)?;
    let mut report = NameReport::default();
    for f in files {
        let rel = rel_of(root, &f);
        let name = f
            .file_name()
            .map(|n| n.to_string_lossy().to_ascii_lowercase())
            .unwrap_or_default();
        let scanned = NAME_EXTS.contains(&ext_of(&f).as_str()) || name == "dockerfile";
        if !scanned || is_name_allowed(&rel) {
            continue;
        }
        let Ok(text) = fs::read_to_string(&f) else {
            continue;
        };
        report.files += 1;
        for (i, line) in text.lines().enumerate() {
            for n in names_in_line(line) {
                report.violations.push(NameViolation {
                    file: PathBuf::from(&rel),
                    line: i + 1,
                    name: n.into(),
                });
            }
        }
    }
    Ok(report)
}

fn hash_of<T: Hash + ?Sized>(v: &T) -> u64 {
    let mut h = DefaultHasher::new();
    v.hash(&mut h);
    h.finish()
}

fn normalize(line: &str) -> String {
    line.split_whitespace().collect::<Vec<_>>().join(" ")
}

fn ignorable(n: &str) -> bool {
    const PREFIXES: &[&str] = &[
        "//",
        "#",
        "/*",
        "*",
        "use ",
        "import ",
        "from ",
        "package ",
        "mod ",
        "pub use ",
        "pub mod ",
        "extern crate",
        "#[",
        "--",
    ];
    n.is_empty() || PREFIXES.iter().any(|p| n.starts_with(p))
}

/// Normalized significant lines of a file, with their 1-based line numbers.
fn significant(text: &str) -> Vec<(usize, String)> {
    text.lines()
        .enumerate()
        .map(|(i, l)| (i + 1, normalize(l)))
        .filter(|(_, n)| !ignorable(n))
        .collect()
}

fn windows(lines: &[(usize, String)]) -> impl Iterator<Item = (usize, u64)> + '_ {
    lines.windows(WINDOW).filter_map(|w| {
        let chars: usize = w.iter().map(|(_, l)| l.len()).sum();
        if chars < MIN_WINDOW_CHARS {
            return None;
        }
        let mut h = DefaultHasher::new();
        for (_, l) in w {
            l.hash(&mut h);
        }
        Some((w[0].0, h.finish()))
    })
}

fn collect_code(dir: &Path, skip: &dyn Fn(&Path) -> bool) -> io::Result<Vec<PathBuf>> {
    let mut all = Vec::new();
    walk(dir, &mut all, skip)?;
    all.retain(|p| {
        CODE_EXTS.contains(&ext_of(p).as_str())
            && fs::metadata(p)
                .map(|m| m.len() <= MAX_FILE)
                .unwrap_or(false)
    });
    Ok(all)
}

/// Path of the copied-code allow-list, relative to the root.
pub const ALLOW_COPIED_FILE: &str = "tools/provenance-check/allow-copied.txt";

/// Files exempt from the copied-code check, from [`ALLOW_COPIED_FILE`]: one
/// `path | reason` per line (`#` starts a comment). An entry without a reason
/// is ignored, so every exemption is justified in review.
pub fn load_allow(root: &Path) -> Vec<String> {
    let text = fs::read_to_string(root.join(ALLOW_COPIED_FILE)).unwrap_or_default();
    text.lines()
        .filter(|l| !l.trim_start().starts_with('#'))
        .filter_map(|l| {
            let (path, reason) = l.split_once('|')?;
            (!reason.trim().is_empty()).then(|| path.trim().to_string())
        })
        .collect()
}

/// Compare the sources and rules under `root` with the corpus at `reference`.
pub fn check_copied(root: &Path, reference: &Path, opts: &CopyOptions) -> io::Result<CopyReport> {
    let notes = reference.join("notes");
    let ref_files = collect_code(reference, &|p| p == notes)?;
    // Shingle hash -> reference file index; long-line hash -> reference file index.
    let mut shingles: HashMap<u64, u32> = HashMap::new();
    let mut lines: HashMap<u64, u32> = HashMap::new();
    let mut ref_names: Vec<PathBuf> = Vec::new();
    let mut used = 0;
    for f in &ref_files {
        let Ok(text) = fs::read_to_string(f) else {
            continue;
        };
        let idx = u32::try_from(ref_names.len()).unwrap_or(u32::MAX);
        ref_names.push(f.strip_prefix(reference).unwrap_or(f).to_path_buf());
        used += 1;
        let sig = significant(&text);
        for (_, h) in windows(&sig) {
            shingles.entry(h).or_insert(idx);
        }
        for (_, l) in &sig {
            if l.len() >= MIN_LINE_CHARS {
                lines.entry(hash_of(l)).or_insert(idx);
            }
        }
    }
    let mut report = CopyReport {
        reference_files: used,
        ..CopyReport::default()
    };
    let canon_ref = fs::canonicalize(reference).ok();
    let own = collect_code(root, &|p| {
        // Never compare the reference corpus with itself if it sits under root.
        fs::canonicalize(p)
            .ok()
            .is_some_and(|c| Some(c) == canon_ref)
    })?;
    let allow = load_allow(root);
    for f in own {
        if allow.contains(&rel_of(root, &f)) {
            continue;
        }
        let Ok(text) = fs::read_to_string(&f) else {
            continue;
        };
        report.files += 1;
        let rel = PathBuf::from(rel_of(root, &f));
        let sig = significant(&text);
        let name_of = |i: u32| ref_names.get(i as usize).cloned().unwrap_or_default();
        // 8-line shingles; windows that start close together form one finding.
        let mut cur: Option<(usize, u32, usize)> = None; // start, reference, last start
        let push = |s: usize, i: u32, last: usize, out: &mut Vec<CopyFinding>| {
            let length = last - s + WINDOW;
            out.push(CopyFinding {
                file: rel.clone(),
                line: s,
                kind: "shingle run",
                length,
                reference: name_of(i),
            });
        };
        for (line, h) in windows(&sig) {
            let Some(&idx) = shingles.get(&h) else {
                continue;
            };
            match cur {
                Some((s, i, last)) if line <= last + WINDOW => cur = Some((s, i, line)),
                Some((s, i, last)) => {
                    push(s, i, last, &mut report.findings);
                    cur = Some((line, idx, line));
                }
                None => cur = Some((line, idx, line)),
            }
        }
        if let Some((s, i, last)) = cur {
            push(s, i, last, &mut report.findings);
        }
        // Runs of long duplicated lines.
        let mut run: Vec<(usize, u32)> = Vec::new();
        let flush = |run: &mut Vec<(usize, u32)>, out: &mut Vec<CopyFinding>| {
            if run.len() >= opts.min_line_run {
                out.push(CopyFinding {
                    file: rel.clone(),
                    line: run[0].0,
                    kind: "long-line run",
                    length: run.len(),
                    reference: name_of(run[0].1),
                });
            }
            run.clear();
        };
        for (line, l) in &sig {
            match (l.len() >= MIN_LINE_CHARS)
                .then(|| lines.get(&hash_of(l)))
                .flatten()
            {
                Some(&idx) => run.push((*line, idx)),
                None => flush(&mut run, &mut report.findings),
            }
        }
        flush(&mut run, &mut report.findings);
    }
    Ok(report)
}
