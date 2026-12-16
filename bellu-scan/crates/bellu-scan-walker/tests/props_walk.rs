//! Property test for the Walker limits and classification.
//!
//! Feature: bellu-scan, Property 23: Walker limits and classification
//! **Validates: Requirements 7.3, 7.4, 7.5, 7.6, 7.8, 11.10**
//!
//! Each case writes a small random tree into its own temp directory, walks
//! it with 1 and 4 threads, and compares the result with an independent
//! model of the rules in `~/scanner-ref/notes/walker.md`.

use std::collections::{BTreeMap, BTreeSet};
use std::fs;
use std::num::NonZeroUsize;
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicUsize, Ordering};

use bellu_scan_walker::{
    BINARY_SNIFF_LEN, NOISE_DIRS, SkipReason, WARN_FILE_LIMIT_REACHED, WalkOptions, WalkOutput,
    walk_sorted,
};
use proptest::prelude::*;

/// Directory names: plain, glob-targeted, and every noise dir.
const DIRS: &[&str] = &[
    "a",
    "b",
    "src",
    "gen",
    "node_modules",
    "vendor",
    "target",
    "dist",
    "build",
    ".git",
];
const EXTS: &[&str] = &["txt", "log", "rs"];
/// Ignore_File globs, each modelled by `glob_ignores`.
const GLOBS: &[&str] = &["*.log", "/f0.txt", "src/", "**/gen/**", "a/*.rs", "b/**"];
/// `include_dirs` entries: names and Target-relative paths.
const INCLUDES: &[&str] = &[
    "node_modules",
    "vendor",
    "target",
    "dist",
    "build",
    ".git",
    "a/vendor",
    "src/build",
    "vendor/dist",
];
/// Size limits: tiny ones, and one just above 8 KiB to reach the NUL
/// sniff boundary.
const LIMITS: &[u64] = &[16, 64, 9000];

#[derive(Debug, Clone)]
struct GenFile {
    dirs: Vec<usize>,
    name: usize,
    ext: usize,
    size_kind: usize,
    nul_kind: usize,
}

#[derive(Debug, Clone)]
struct Case {
    files: Vec<GenFile>,
    limit: usize,
    globs: Vec<usize>,
    includes: Vec<usize>,
    /// Added to or subtracted from the walkable count to get `max_files`.
    max_files_delta: i64,
}

fn case() -> impl Strategy<Value = Case> {
    let file = (
        prop::collection::vec(0..DIRS.len(), 0..=3),
        0..4usize,
        0..EXTS.len(),
        0..6usize,
        0..6usize,
    )
        .prop_map(|(dirs, name, ext, size_kind, nul_kind)| GenFile {
            dirs,
            name,
            ext,
            size_kind,
            nul_kind,
        });
    (
        prop::collection::vec(file, 0..=30),
        0..LIMITS.len(),
        prop::collection::vec(0..GLOBS.len(), 0..=3),
        prop::collection::vec(0..INCLUDES.len(), 0..=3),
        -3i64..=3,
    )
        .prop_map(|(files, limit, globs, includes, max_files_delta)| Case {
            files,
            limit,
            globs,
            includes,
            max_files_delta,
        })
}

/// A file as written to disk: path and content.
struct Planned {
    rel: String,
    content: Vec<u8>,
}

fn plan(case: &Case) -> Vec<Planned> {
    let limit = LIMITS[case.limit] as usize;
    let mut seen = BTreeSet::new();
    let mut out = Vec::new();
    for f in &case.files {
        let mut parts: Vec<&str> = f.dirs.iter().map(|&d| DIRS[d]).collect();
        let name = format!("f{}.{}", f.name, EXTS[f.ext]);
        parts.push(&name);
        let rel = parts.join("/");
        if !seen.insert(rel.clone()) {
            continue;
        }
        // Sizes around the limit, plus empty and small files.
        let size = match f.size_kind {
            0 => 0,
            1 => 5,
            2 => limit - 1,
            3 => limit,
            4 => limit + 1,
            _ => 2 * limit,
        };
        let mut content: Vec<u8> = (0..size)
            .map(|i| if i % 40 == 39 { b'\n' } else { b'x' })
            .collect();
        // NUL at the start, the end, or either side of the 8 KiB boundary.
        let nul = match f.nul_kind {
            0 | 1 => None,
            2 => Some(0),
            3 => size.checked_sub(1),
            4 => Some(BINARY_SNIFF_LEN - 1),
            _ => Some(BINARY_SNIFF_LEN),
        };
        if let Some(i) = nul
            && i < size
        {
            content[i] = 0;
        }
        out.push(Planned { rel, content });
    }
    out
}

/// Model of one Ignore_File glob against a file path.
fn glob_ignores(glob: &str, rel: &str) -> bool {
    let (dirs, file) = match rel.rsplit_once('/') {
        Some((d, f)) => (d.split('/').collect::<Vec<_>>(), f),
        None => (Vec::new(), rel),
    };
    match glob {
        "*.log" => file.ends_with(".log"),
        "/f0.txt" => rel == "f0.txt",
        "src/" => dirs.contains(&"src"),
        "**/gen/**" => dirs.contains(&"gen"),
        "a/*.rs" => dirs == ["a"] && file.ends_with(".rs"),
        "b/**" => dirs.first() == Some(&"b"),
        other => unreachable!("unmodelled glob {other}"),
    }
}

/// True when a noise ancestor that is not included hides the file.
fn noise_hidden(rel: &str, includes: &[&str]) -> bool {
    let parts: Vec<&str> = rel.split('/').collect();
    (0..parts.len() - 1).any(|i| {
        let name = parts[i];
        let path = parts[..=i].join("/");
        NOISE_DIRS.contains(&name) && !includes.iter().any(|&inc| inc == name || inc == path)
    })
}

/// Expected outcome of one walkable file.
#[derive(Debug, Clone, PartialEq, Eq)]
enum Expect {
    /// Emitted with this size and binary flag.
    File {
        size: u64,
        binary: bool,
    },
    TooLarge,
}

fn model(case: &Case, planned: &[Planned]) -> BTreeMap<String, Expect> {
    let limit = LIMITS[case.limit];
    let globs: Vec<&str> = case.globs.iter().map(|&g| GLOBS[g]).collect();
    let includes: Vec<&str> = case.includes.iter().map(|&i| INCLUDES[i]).collect();
    planned
        .iter()
        .filter(|p| !noise_hidden(&p.rel, &includes))
        .filter(|p| !globs.iter().any(|g| glob_ignores(g, &p.rel)))
        .map(|p| {
            let size = p.content.len() as u64;
            let e = if size > limit {
                Expect::TooLarge
            } else {
                let sniff = &p.content[..p.content.len().min(BINARY_SNIFF_LEN)];
                Expect::File {
                    size,
                    binary: sniff.contains(&0),
                }
            };
            (p.rel.clone(), e)
        })
        .collect()
}

/// The walk result as path → outcome, plus the warning codes.
fn observed(out: &WalkOutput) -> (BTreeMap<String, Expect>, Vec<&'static str>) {
    let mut m = BTreeMap::new();
    for f in &out.files {
        assert_eq!(f.meta.size, f.content.len() as u64);
        let prev = m.insert(
            f.meta.path.as_str().to_owned(),
            Expect::File {
                size: f.meta.size,
                binary: f.meta.binary,
            },
        );
        assert!(
            prev.is_none(),
            "file emitted twice: {}",
            f.meta.path.as_str()
        );
    }
    for s in &out.skipped {
        assert_eq!(s.reason, SkipReason::TooLarge, "unexpected skip {s:?}");
        let prev = m.insert(s.file.as_str().to_owned(), Expect::TooLarge);
        assert!(prev.is_none(), "path reported twice: {}", s.file.as_str());
    }
    let codes = out.warnings.iter().map(|w| w.code).collect();
    (m, codes)
}

struct TempDir(PathBuf);

impl TempDir {
    fn new() -> Self {
        static N: AtomicUsize = AtomicUsize::new(0);
        let dir = std::env::temp_dir().join(format!(
            "bellu-scan-walker-prop-{}-{}",
            std::process::id(),
            N.fetch_add(1, Ordering::Relaxed)
        ));
        let _ = fs::remove_dir_all(&dir);
        fs::create_dir_all(&dir).unwrap();
        TempDir(dir)
    }

    fn path(&self) -> &Path {
        &self.0
    }
}

impl Drop for TempDir {
    fn drop(&mut self) {
        let _ = fs::remove_dir_all(&self.0);
    }
}

fn check(case: &Case) -> Result<(), TestCaseError> {
    let tmp = TempDir::new();
    let planned = plan(case);
    for p in &planned {
        let abs = tmp.path().join(&p.rel);
        fs::create_dir_all(abs.parent().unwrap()).unwrap();
        fs::write(&abs, &p.content).unwrap();
    }
    let expected = model(case, &planned);
    let walkable = expected.len();
    let max_files = usize::try_from(walkable as i64 + case.max_files_delta).unwrap_or(0);
    let exceeded = walkable > max_files;

    let mut runs = Vec::new();
    for threads in [1, 4] {
        let opts = WalkOptions {
            threads: NonZeroUsize::new(threads),
            max_file_size: LIMITS[case.limit],
            max_files,
            max_depth: None,
            include_globs: Vec::new(),
            include_dirs: case.includes.iter().map(|&i| INCLUDES[i].into()).collect(),
            ignore_globs: case.globs.iter().map(|&g| GLOBS[g].into()).collect(),
            select: None,
            root_filesystem: false,
            skip_tests: false,
        };
        let out = walk_sorted(tmp.path(), &opts).unwrap();
        let (got, codes) = observed(&out);

        prop_assert_eq!(
            out.summary.file_limit_reached,
            exceeded,
            "threads {}",
            threads
        );
        let limit_warnings = codes
            .iter()
            .filter(|&&c| c == WARN_FILE_LIMIT_REACHED)
            .count();
        prop_assert_eq!(limit_warnings, usize::from(exceeded), "threads {}", threads);
        prop_assert_eq!(codes.len(), limit_warnings, "other warnings: {:?}", codes);

        if exceeded {
            // Exactly `max_files` files were walked, each with its model outcome.
            prop_assert_eq!(got.len(), max_files, "threads {}", threads);
            for (path, e) in &got {
                prop_assert_eq!(Some(e), expected.get(path), "path {}", path);
            }
        } else {
            prop_assert_eq!(&got, &expected, "threads {}", threads);
        }
        runs.push((got, codes));
    }
    if !exceeded {
        // With the limit exceeded, which files survive depends on scheduling.
        prop_assert_eq!(&runs[0], &runs[1]);
    }
    Ok(())
}

proptest! {
    #![proptest_config(ProptestConfig { cases: 96, ..ProptestConfig::default() })]

    // Feature: bellu-scan, Property 23: Walker limits and classification
    #[test]
    fn walker_limits_and_classification(case in case()) {
        check(&case)?;
    }
}
