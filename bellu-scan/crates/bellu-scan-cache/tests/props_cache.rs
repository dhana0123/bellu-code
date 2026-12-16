// Feature: bellu-scan, Property 24: Cache equivalence and invalidation
//
// **Validates: Requirements 7.11, 7.12, 7.13, 7.16, 14.15** (Requirement 7;
// the Advisory_Cache part also covers Requirement 14.12 to 14.14).
//
// There is no scan orchestrator yet, so a "scan" is modelled as a pure
// function from (file path, content digest, key fields) to a FileResult, and
// the cache is driven the way the orchestrator will drive it: `get`, and on
// a miss compute and `put`. Each run reopens the cache, as a new process
// would.

use std::collections::{BTreeMap, HashMap};
use std::fs;
use std::path::{Path, PathBuf};
use std::sync::Arc;
use std::sync::atomic::{AtomicU64, Ordering};
use std::time::{Duration, UNIX_EPOCH};

use bellu_scan_cache::{
    Cache, CacheOptions, Clock, FileKey, FileResult, ManualClock, WARN_CACHE_CORRUPT,
};
use bellu_scan_finding::{
    CodeDetails, Details, Engine, Finding, FingerprintSource, LineRange, NewFinding, RelPath,
    Severity, Warning, sha256_hex,
};
use proptest::prelude::*;
use proptest::sample::Index;
use serde_json::{Value, json};

// ---------------------------------------------------------------- helpers

static N: AtomicU64 = AtomicU64::new(0);

/// A temp directory removed on drop.
struct TempDir(PathBuf);

impl TempDir {
    fn new(tag: &str) -> Self {
        let n = N.fetch_add(1, Ordering::Relaxed);
        let p = std::env::temp_dir().join(format!(
            "bellu-scan-cache-props-{tag}-{}-{n}",
            std::process::id()
        ));
        let _ = fs::remove_dir_all(&p);
        fs::create_dir_all(&p).unwrap();
        TempDir(p)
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

const T0: u64 = 1_700_000_000_000;
const ROOT: &str = "/repo";
const PATHS: [&str; 4] = ["a.py", "src/b.py", "lib/c/d.py", "e.py"];

fn clock() -> Arc<ManualClock> {
    Arc::new(ManualClock::new(UNIX_EPOCH + Duration::from_millis(T0)))
}

fn open(dir: &Path, clock: &Arc<ManualClock>, ttl: Duration, max: u64) -> Cache {
    let clock: Arc<dyn Clock> = clock.clone();
    Cache::open(CacheOptions {
        advisory_ttl: ttl,
        advisory_max_bytes: max,
        clock,
        ..CacheOptions::new(dir)
    })
}

fn files_under(dir: &Path) -> Vec<PathBuf> {
    let mut out = Vec::new();
    let mut stack = vec![dir.to_path_buf()];
    while let Some(d) = stack.pop() {
        for e in fs::read_dir(&d).into_iter().flatten().flatten() {
            let p = e.path();
            if p.is_dir() {
                stack.push(p);
            } else {
                out.push(p);
            }
        }
    }
    out
}

// ------------------------------------------------- file-result cache model

/// The key fields that are not per file.
#[derive(Debug, Clone, PartialEq, Eq)]
struct Versions {
    engine_version: String,
    rule_pack_version: String,
    rules_hash: String,
}

/// Everything a cached result was stored under.
type StoredKey = (String, Versions);

/// The modelled engine: deterministic in all its inputs.
fn scan(path: &str, digest: &str, v: &Versions) -> FileResult {
    let h = sha256_hex(
        format!(
            "{path}|{digest}|{}|{}|{}",
            v.engine_version, v.rule_pack_version, v.rules_hash
        )
        .as_bytes(),
    );
    let b = h.as_bytes();
    let n = usize::from(b[0] % 3);
    let findings = (0..n)
        .map(|i| {
            let snippet = format!("md5({}-{i})", &h[..8]);
            Finding::new(NewFinding {
                rule_id: format!("code.test.{}", b[1] % 4),
                title: format!("title {}", &h[8..12]),
                description: "d".into(),
                severity: Severity::Medium,
                file: RelPath::parse(path).unwrap(),
                lines: LineRange::line(1 + u32::from(b[2 + i]) % 50).unwrap(),
                evidence: snippet.clone(),
                fingerprint: FingerprintSource::Snippet(&snippet),
                tags: vec!["CWE-327".into()],
                engines: vec![Engine::Code],
                resolution: None,
                details: Details::Code(CodeDetails {
                    language: "python".into(),
                    cwe: "CWE-327".into(),
                    trace: vec![],
                    context: None,
                    fix: None,
                }),
            })
            .unwrap()
        })
        .collect();
    let warnings = if b[5].is_multiple_of(2) {
        vec![
            Warning::new("parse_error", format!("partial parse {}", &h[12..16]))
                .with_file(RelPath::parse(path).unwrap()),
        ]
    } else {
        vec![]
    };
    FileResult { findings, warnings }
}

#[derive(Debug, Clone)]
enum Corruption {
    /// XOR one byte with a non-zero mask.
    Flip(Index, u8),
    /// Keep only a strict prefix.
    Truncate(Index),
}

#[derive(Debug, Clone)]
enum Mutation {
    BumpEngineVersion,
    BumpRulePack,
    BumpRulesHash,
    EditFile(Index, u8),
    Corrupt(Index, Corruption),
}

fn mutation() -> impl Strategy<Value = Mutation> {
    let corruption = prop_oneof![
        (any::<Index>(), 1u8..=255).prop_map(|(i, m)| Corruption::Flip(i, m)),
        any::<Index>().prop_map(Corruption::Truncate),
    ];
    prop_oneof![
        1 => Just(Mutation::BumpEngineVersion),
        1 => Just(Mutation::BumpRulePack),
        1 => Just(Mutation::BumpRulesHash),
        2 => (any::<Index>(), any::<u8>()).prop_map(|(i, d)| Mutation::EditFile(i, d)),
        4 => (any::<Index>(), corruption).prop_map(|(i, c)| Mutation::Corrupt(i, c)),
    ]
}

fn entry_file(dir: &Path, rel: &str) -> PathBuf {
    let root = sha256_hex(ROOT.as_bytes());
    let h = sha256_hex(rel.as_bytes());
    dir.join("v1/files")
        .join(root)
        .join(&h[..2])
        .join(format!("{h}.code.json"))
}

fn key<'a>(digest: &'a str, v: &'a Versions) -> FileKey<'a> {
    FileKey {
        file_digest: digest,
        engine: Engine::Code,
        engine_version: &v.engine_version,
        rule_pack_version: &v.rule_pack_version,
        rules_hash: &v.rules_hash,
    }
}

/// One scan of all files through `cache`; returns results and which files
/// were served from the cache.
fn cached_scan(
    cache: &Cache,
    files: &BTreeMap<String, String>,
    v: &Versions,
) -> (BTreeMap<String, FileResult>, BTreeMap<String, bool>) {
    let fc = cache.files(Path::new(ROOT));
    let mut results = BTreeMap::new();
    let mut hits = BTreeMap::new();
    for (path, digest) in files {
        let rel = RelPath::parse(path).unwrap();
        let k = key(digest, v);
        let (r, hit) = match fc.get(&rel, &k) {
            Some(r) => (r, true),
            None => {
                let r = scan(path, digest, v);
                fc.put(&rel, &k, &r);
                (r, false)
            }
        };
        results.insert(path.clone(), r);
        hits.insert(path.clone(), hit);
    }
    (results, hits)
}

fn has_corrupt_warning(w: &[Warning]) -> bool {
    w.iter().any(|w| w.code == WARN_CACHE_CORRUPT)
}

proptest! {
    #![proptest_config(ProptestConfig { cases: 96, ..ProptestConfig::default() })]

    /// Warm-cache results equal no-cache results across random version
    /// changes, file edits and corruption of entry files between runs.
    #[test]
    fn file_cache_equivalence_and_invalidation(
        n_files in 1usize..=PATHS.len(),
        digests in prop::collection::vec(any::<u8>(), PATHS.len()),
        between in prop::collection::vec(prop::collection::vec(mutation(), 0..4), 1..5),
    ) {
        let t = TempDir::new("files");
        let c = clock();
        let mut files: BTreeMap<String, String> = PATHS[..n_files]
            .iter()
            .zip(&digests)
            .map(|(p, d)| ((*p).to_owned(), format!("sha256:{d:02x}")))
            .collect();
        let names: Vec<String> = files.keys().cloned().collect();
        let mut counters = [1u32; 3];
        let versions = |c: &[u32; 3]| Versions {
            engine_version: format!("{}", c[0]),
            rule_pack_version: format!("2026.{}", c[1]),
            rules_hash: format!("r{}", c[2]),
        };
        // Model: the key each file's entry was last written under, and
        // whether its file was corrupted since.
        let mut stored: HashMap<String, StoredKey> = HashMap::new();
        let mut corrupted: HashMap<String, bool> = HashMap::new();

        // Run 0 has a cold cache; every later run is preceded by mutations.
        let runs = std::iter::once(Vec::new()).chain(between);
        for (run, muts) in runs.enumerate() {
            let mut version_changed = false;
            for m in &muts {
                match m {
                    Mutation::BumpEngineVersion => { counters[0] += 1; version_changed = true; }
                    Mutation::BumpRulePack => { counters[1] += 1; version_changed = true; }
                    Mutation::BumpRulesHash => { counters[2] += 1; version_changed = true; }
                    Mutation::EditFile(i, d) => {
                        let name = i.get(&names);
                        files.insert(name.clone(), format!("sha256:{d:02x}-{run}"));
                    }
                    Mutation::Corrupt(i, how) => {
                        let name = i.get(&names);
                        let path = entry_file(t.path(), name);
                        let mut bytes = fs::read(&path).unwrap();
                        prop_assert!(!bytes.is_empty());
                        match how {
                            Corruption::Flip(at, mask) => {
                                let at = at.index(bytes.len());
                                bytes[at] ^= mask;
                            }
                            Corruption::Truncate(len) => {
                                bytes.truncate(len.index(bytes.len()));
                            }
                        }
                        fs::write(&path, &bytes).unwrap();
                        corrupted.insert(name.clone(), true);
                    }
                }
            }
            let v = versions(&counters);
            let reference: BTreeMap<String, FileResult> = files
                .iter()
                .map(|(p, d)| (p.clone(), scan(p, d, &v)))
                .collect();

            // --no-cache: never a hit, same results, no warnings.
            let disabled = Cache::disabled();
            let (r0, h0) = cached_scan(&disabled, &files, &v);
            prop_assert_eq!(&r0, &reference);
            prop_assert!(h0.values().all(|h| !h));
            prop_assert!(disabled.take_warnings().is_empty());

            // Real cache, reopened like a new process.
            let cache = open(t.path(), &c, Duration::from_secs(60), u64::MAX);
            let (r1, h1) = cached_scan(&cache, &files, &v);
            prop_assert_eq!(&r1, &reference, "run {} results differ from --no-cache", run);
            for (path, digest) in &files {
                let current: StoredKey = (digest.clone(), v.clone());
                let reusable = stored.get(path) == Some(&current)
                    && !corrupted.get(path).copied().unwrap_or(false);
                prop_assert_eq!(
                    h1[path], reusable,
                    "run {} file {}: hit={} but reusable={}", run, path, h1[path], reusable
                );
            }
            if version_changed {
                prop_assert!(h1.values().all(|h| !h), "an entry was reused after a version change");
            }
            let read_corrupt = files.keys().any(|p| corrupted.get(p).copied().unwrap_or(false));
            cache.flush();
            let w = cache.take_warnings();
            prop_assert_eq!(
                has_corrupt_warning(&w), read_corrupt,
                "run {}: warnings {:?}, corrupt entry read: {}", run, w, read_corrupt
            );
            prop_assert!(w.iter().all(|w| w.code == WARN_CACHE_CORRUPT), "{:?}", w);

            // A second scan right after is fully warm and equal.
            let (r2, h2) = cached_scan(&cache, &files, &v);
            prop_assert_eq!(&r2, &reference);
            prop_assert!(h2.values().all(|h| *h), "warm rescan missed");
            prop_assert!(cache.take_warnings().is_empty());

            for (path, digest) in &files {
                stored.insert(path.clone(), (digest.clone(), v.clone()));
                corrupted.insert(path.clone(), false);
            }
        }
    }
}

// ---------------------------------------------------- Advisory_Cache model

const TTL_MS: u64 = 1_000;
const PURLS: [&str; 5] = [
    "pkg:npm/a@1.0.0",
    "pkg:npm/b@2.0.0",
    "pkg:pypi/c@3.0.0",
    "pkg:cargo/d@0.1.0",
    "pkg:golang/example.com/e@v1.0.0",
];

#[derive(Debug, Clone)]
enum AdvOp {
    Put(Index, u8),
    Get(Index),
    Advance(u64),
    Reopen,
}

fn adv_op() -> impl Strategy<Value = AdvOp> {
    prop_oneof![
        3 => (any::<Index>(), 0u8..3).prop_map(|(i, n)| AdvOp::Put(i, n)),
        3 => any::<Index>().prop_map(AdvOp::Get),
        2 => prop_oneof![0u64..TTL_MS, TTL_MS - 2..TTL_MS + 2, TTL_MS..3 * TTL_MS]
            .prop_map(AdvOp::Advance),
        1 => Just(AdvOp::Reopen),
    ]
}

fn advisories(purl: &str, n: u8, version: u32) -> Vec<Value> {
    (0..n)
        .map(|i| json!({ "id": format!("GHSA-{i}-{version}"), "purl": purl }))
        .collect()
}

/// Bytes of all advisory entry files on disk (the index excluded).
fn disk_bytes(dir: &Path) -> u64 {
    files_under(&dir.join("v1/advisories"))
        .iter()
        .filter(|p| p.file_name().is_some_and(|n| n != "index.json"))
        .filter(|p| p.extension().is_some_and(|e| e == "json"))
        .map(|p| fs::metadata(p).unwrap().len())
        .sum()
}

proptest! {
    #![proptest_config(ProptestConfig { cases: 96, ..ProptestConfig::default() })]

    /// Every fresh entry returned equals what was last put; expired entries
    /// are never returned; without a binding bound fresh entries always hit;
    /// the total size stays within the bound after each put.
    #[test]
    fn advisory_cache_ttl_and_size_bound(
        // Unbounded, or room for roughly 0 to 4 small entries.
        bound in prop_oneof![Just(u64::MAX), 0u64..700],
        ops in prop::collection::vec(adv_op(), 1..30),
    ) {
        let t = TempDir::new("adv");
        let c = clock();
        let ttl = Duration::from_millis(TTL_MS);
        let mut cache = open(t.path(), &c, ttl, bound);
        // purl → (fetched_at ms, source, advisories)
        let mut model: HashMap<&str, (u64, String, Vec<Value>)> = HashMap::new();
        let mut now = T0;
        let mut version = 0u32;
        for op in &ops {
            match op {
                AdvOp::Put(i, n) => {
                    let purl = *i.get(&PURLS);
                    version += 1;
                    let a = advisories(purl, *n, version);
                    let source = if version.is_multiple_of(2) { "bskg" } else { "osv" };
                    cache.advisories().put(purl, source, &a);
                    model.insert(purl, (now, source.to_owned(), a));
                    prop_assert!(cache.advisories().total_bytes() <= bound);
                    prop_assert!(disk_bytes(t.path()) <= bound, "disk over bound");
                }
                AdvOp::Get(i) => {
                    let purl = *i.get(&PURLS);
                    let got = cache.advisories().get::<Value>(purl);
                    let expected = model.get(purl);
                    if let Some(hit) = &got {
                        let (at, source, a) = expected.expect("hit for a purl never put");
                        prop_assert_eq!(&hit.advisories, a);
                        prop_assert_eq!(&hit.source, source);
                        prop_assert_eq!(hit.fetched_at, UNIX_EPOCH + Duration::from_millis(*at));
                        prop_assert!(now - at < TTL_MS, "expired entry returned");
                    }
                    if let Some((at, _, _)) = expected {
                        if now - at >= TTL_MS {
                            prop_assert!(got.is_none(), "expired entry returned");
                        } else if bound == u64::MAX {
                            prop_assert!(got.is_some(), "fresh entry missed without a bound");
                        }
                    }
                }
                AdvOp::Advance(ms) => {
                    now += ms;
                    c.advance(Duration::from_millis(*ms));
                }
                AdvOp::Reopen => {
                    cache.flush();
                    prop_assert!(cache.take_warnings().is_empty());
                    drop(cache);
                    cache = open(t.path(), &c, ttl, bound);
                    prop_assert!(cache.advisories().total_bytes() <= bound);
                }
            }
        }
        cache.flush();
        prop_assert!(cache.take_warnings().is_empty());
        prop_assert!(disk_bytes(t.path()) <= bound);
    }
}
