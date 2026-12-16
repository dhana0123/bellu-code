//! File-result cache (Req 7.10 to 7.13, 7.16).

use std::collections::BTreeMap;
use std::path::{Path, PathBuf};

use bellu_scan_finding::{Engine, Finding, RelPath, Warning, sha256_hex};
use serde::{Deserialize, Serialize};

use crate::{Cache, fsutil};

/// Everything a cached result depends on besides the file path. A cached
/// entry is reused only when every field is equal (Req 7.11, 7.12).
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct FileKey<'a> {
    /// Content digest of the file (as produced by the walker).
    pub file_digest: &'a str,
    pub engine: Engine,
    /// `Engine::version()` of the engine implementation.
    pub engine_version: &'a str,
    /// Version of the Rule_Pack in use.
    pub rule_pack_version: &'a str,
    /// Hash of the selected rule ids and user rule file digests.
    pub rules_hash: &'a str,
}

/// One engine's output for one file, before any post-processing.
#[derive(Debug, Clone, PartialEq, Default)]
pub struct FileResult {
    pub findings: Vec<Finding>,
    pub warnings: Vec<Warning>,
}

#[derive(Serialize)]
struct EntryOut<'a> {
    file_digest: &'a str,
    engine: Engine,
    engine_version: &'a str,
    rule_pack_version: &'a str,
    rules_hash: &'a str,
    findings: &'a [Finding],
    warnings: &'a [Warning],
}

#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
struct EntryIn {
    file_digest: String,
    engine: Engine,
    engine_version: String,
    rule_pack_version: String,
    rules_hash: String,
    findings: Vec<Finding>,
    warnings: Vec<Warning>,
}

impl EntryIn {
    fn matches(&self, k: &FileKey<'_>) -> bool {
        self.file_digest == k.file_digest
            && self.engine == k.engine
            && self.engine_version == k.engine_version
            && self.rule_pack_version == k.rule_pack_version
            && self.rules_hash == k.rules_hash
    }
}

#[derive(Serialize)]
struct CrossOut<'a> {
    file_digest: &'a str,
    engine: Engine,
    engine_version: &'a str,
    rule_pack_version: &'a str,
    rules_hash: &'a str,
    payload: &'a serde_json::value::RawValue,
}

#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
struct CrossIn {
    file_digest: String,
    engine: Engine,
    engine_version: String,
    rule_pack_version: String,
    rules_hash: String,
    payload: Box<serde_json::value::RawValue>,
}

impl CrossIn {
    fn matches(&self, k: &FileKey<'_>) -> bool {
        self.file_digest == k.file_digest
            && self.engine == k.engine
            && self.engine_version == k.engine_version
            && self.rule_pack_version == k.rule_pack_version
            && self.rules_hash == k.rules_hash
    }
}

/// The file-result cache of one Target; get it from [`Cache::files`].
#[derive(Debug, Clone)]
pub struct FileCache<'c> {
    cache: &'c Cache,
    /// `<dir>/v1/files/<sha256(target_root)>`; `None` when disabled.
    dir: Option<PathBuf>,
}

impl<'c> FileCache<'c> {
    pub(crate) fn new(cache: &'c Cache, target_root: &Path) -> Self {
        let dir = cache.root().map(|r| {
            r.join("files")
                .join(sha256_hex(target_root.as_os_str().as_encoded_bytes()))
        });
        FileCache { cache, dir }
    }

    fn entry_path(&self, rel_path: &RelPath, engine: Engine) -> Option<PathBuf> {
        let dir = self.dir.as_ref()?;
        let h = sha256_hex(rel_path.as_str().as_bytes());
        Some(
            dir.join(fsutil::shard(&h))
                .join(format!("{h}.{}.json", engine.as_str())),
        )
    }

    /// The cached result for `rel_path` if an entry exists and all key
    /// fields match. A corrupt entry (bad checksum, JSON or schema) is removed, counted for the
    /// `cache_corrupt` warning, and reported as a miss (Req 7.13).
    pub fn get(&self, rel_path: &RelPath, key: &FileKey<'_>) -> Option<FileResult> {
        let path = self.entry_path(rel_path, key.engine)?;
        // A read error other than "not found" (for example a permission
        // problem) is a plain miss; the next put reports an unusable dir.
        let bytes = fsutil::read_optional(&path).ok()??;
        let decoded =
            fsutil::unseal(&bytes).and_then(|b| serde_json::from_slice::<EntryIn>(b).ok());
        match decoded {
            Some(e) if e.matches(key) => Some(FileResult {
                findings: e.findings,
                warnings: e.warnings,
            }),
            Some(_) => None,
            None => {
                self.cache.diag().corrupt_file();
                fsutil::remove_quietly(&path);
                None
            }
        }
    }

    /// Stores `result` for `rel_path` under `key`, replacing any earlier
    /// entry for the same file and engine. Failures disable further writes
    /// and add a `cache_unavailable` warning (Req 7.14).
    pub fn put(&self, rel_path: &RelPath, key: &FileKey<'_>, result: &FileResult) {
        let diag = self.cache.diag();
        let Some(path) = self.entry_path(rel_path, key.engine) else {
            return;
        };
        if !diag.writes_enabled() {
            return;
        }
        let entry = EntryOut {
            file_digest: key.file_digest,
            engine: key.engine,
            engine_version: key.engine_version,
            rule_pack_version: key.rule_pack_version,
            rules_hash: key.rules_hash,
            findings: &result.findings,
            warnings: &result.warnings,
        };
        let bytes = match serde_json::to_vec(&entry) {
            Ok(b) => fsutil::seal(&b),
            Err(_) => return,
        };
        if let Err(e) = fsutil::write_atomic(&path, &bytes) {
            let dir = self.dir.as_deref().unwrap_or(&path);
            diag.unavailable(dir, &e);
        }
    }

    fn cross_path(&self, rel_path: &RelPath, engine: Engine) -> Option<PathBuf> {
        let dir = self.dir.as_ref()?;
        let h = sha256_hex(rel_path.as_str().as_bytes());
        Some(
            dir.join(fsutil::shard(&h))
                .join(format!("{h}.{}.cross.json", engine.as_str())),
        )
    }

    /// The cross-file payload stored for `rel_path` by
    /// [`FileCache::put_cross`] (a JSON document the caller serialized),
    /// when an entry exists and every key field matches. Missing,
    /// undecodable or mismatched entries are a miss; an undecodable entry is
    /// also removed and counted like a corrupt file result. The entry kind is
    /// separate from [`FileCache::get`] entries (Req 4.1, 4.3).
    pub fn get_cross(&self, rel_path: &RelPath, key: &FileKey<'_>) -> Option<String> {
        let path = self.cross_path(rel_path, key.engine)?;
        let bytes = fsutil::read_optional(&path).ok()??;
        let decoded =
            fsutil::unseal(&bytes).and_then(|b| serde_json::from_slice::<CrossIn>(b).ok());
        match decoded {
            Some(e) if e.matches(key) => Some(e.payload.get().to_owned()),
            Some(_) => None,
            None => {
                self.cache.diag().corrupt_file();
                fsutil::remove_quietly(&path);
                None
            }
        }
    }

    /// Stores `payload` (a JSON document; anything else is not stored) for
    /// `rel_path` under `key`, replacing any earlier cross entry of the same
    /// file and engine. Write errors are ignored: the scan result does not
    /// depend on the cache (Req 4.3).
    pub fn put_cross(&self, rel_path: &RelPath, key: &FileKey<'_>, payload: &str) {
        let Some(path) = self.cross_path(rel_path, key.engine) else {
            return;
        };
        if !self.cache.diag().writes_enabled() {
            return;
        }
        let Ok(payload) = serde_json::from_str::<&serde_json::value::RawValue>(payload) else {
            return;
        };
        let entry = CrossOut {
            file_digest: key.file_digest,
            engine: key.engine,
            engine_version: key.engine_version,
            rule_pack_version: key.rule_pack_version,
            rules_hash: key.rules_hash,
            payload,
        };
        let Ok(body) = serde_json::to_vec(&entry) else {
            return;
        };
        // Best effort: no warning and no write disabling, unlike `put`.
        let _ = fsutil::write_atomic(&path, &fsutil::seal(&body));
    }

    fn index_path(&self) -> Option<PathBuf> {
        self.dir.as_ref().map(|d| d.join("incremental.json"))
    }

    /// The file digests recorded by the last `--incremental` scan of this
    /// Target (Target-relative path to SHA-256), or `None` when there is no
    /// usable record. A damaged record is removed, counted for the
    /// `cache_corrupt` warning and read as missing, like a file entry.
    pub fn load_index(&self) -> Option<BTreeMap<String, String>> {
        let path = self.index_path()?;
        let bytes = fsutil::read_optional(&path).ok()??;
        let decoded = fsutil::unseal(&bytes)
            .and_then(|b| serde_json::from_slice::<IndexIn>(b).ok())
            .filter(|i| i.version == INDEX_VERSION);
        if decoded.is_none() {
            self.cache.diag().corrupt_file();
            fsutil::remove_quietly(&path);
        }
        decoded.map(|i| i.files)
    }

    /// Replaces the record of the last `--incremental` scan. Failures are
    /// reported like a failed [`FileCache::put`].
    pub fn store_index(&self, files: &BTreeMap<String, String>) {
        let diag = self.cache.diag();
        let Some(path) = self.index_path() else {
            return;
        };
        if !diag.writes_enabled() {
            return;
        }
        let Ok(body) = serde_json::to_vec(&IndexOut {
            version: INDEX_VERSION,
            files,
        }) else {
            return;
        };
        if let Err(e) = fsutil::write_atomic(&path, &fsutil::seal(&body)) {
            diag.unavailable(self.dir.as_deref().unwrap_or(&path), &e);
        }
    }
}

/// Layout version of the `--incremental` record.
const INDEX_VERSION: u32 = 1;

#[derive(Serialize)]
struct IndexOut<'a> {
    version: u32,
    files: &'a BTreeMap<String, String>,
}

#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
struct IndexIn {
    version: u32,
    files: BTreeMap<String, String>,
}

#[cfg(test)]
mod tests {
    use std::fs;
    use std::sync::Arc;
    use std::thread;

    use super::*;
    use crate::testutil::{TempDir, code_finding, secret_finding};
    use crate::{CacheOptions, WARN_CACHE_CORRUPT, WARN_CACHE_UNAVAILABLE};

    const KEY: FileKey<'static> = FileKey {
        file_digest: "d1",
        engine: Engine::Code,
        engine_version: "1",
        rule_pack_version: "2026.1",
        rules_hash: "r1",
    };

    fn rel(s: &str) -> RelPath {
        RelPath::parse(s).unwrap()
    }

    fn result() -> FileResult {
        FileResult {
            findings: vec![code_finding("src/a.py", 3, "md5(x)")],
            warnings: vec![Warning::new("parse_error", "x").with_file(rel("src/a.py"))],
        }
    }

    /// Every file below `dir`, temp files included.
    fn files_under(dir: &Path) -> Vec<PathBuf> {
        let mut out = Vec::new();
        let mut stack = vec![dir.to_path_buf()];
        while let Some(d) = stack.pop() {
            for e in fs::read_dir(&d).into_iter().flatten().flatten() {
                let p = e.path();
                if p.is_dir() {
                    stack.push(p)
                } else {
                    out.push(p)
                }
            }
        }
        out
    }

    #[test]
    fn hit_returns_exact_result_and_path_follows_layout() {
        let t = TempDir::new("files-hit");
        let cache = Cache::open(CacheOptions::new(t.path()));
        let fc = cache.files(Path::new("/repo"));
        assert_eq!(fc.get(&rel("src/a.py"), &KEY), None, "cold cache misses");
        fc.put(&rel("src/a.py"), &KEY, &result());
        assert_eq!(fc.get(&rel("src/a.py"), &KEY), Some(result()));

        let root_h = sha256_hex(b"/repo");
        let path_h = sha256_hex(b"src/a.py");
        let expected = t
            .path()
            .join("v1/files")
            .join(&root_h)
            .join(&path_h[..2])
            .join(format!("{path_h}.code.json"));
        assert!(expected.is_file(), "entry at {}", expected.display());
        // A different Target never sees the entry.
        assert_eq!(
            cache.files(Path::new("/other")).get(&rel("src/a.py"), &KEY),
            None
        );
        assert!(cache.take_warnings().is_empty());
    }

    #[test]
    fn incremental_index_round_trips_and_recovers_from_damage() {
        let t = TempDir::new("files-index");
        let cache = Cache::open(CacheOptions::new(t.path()));
        let fc = cache.files(Path::new("/repo"));
        assert_eq!(fc.load_index(), None, "no record before the first scan");
        let idx: BTreeMap<String, String> =
            [("a.py".to_owned(), "d1".to_owned())].into_iter().collect();
        fc.store_index(&idx);
        assert_eq!(fc.load_index(), Some(idx.clone()));
        assert_eq!(
            cache.files(Path::new("/other")).load_index(),
            None,
            "records are per Target"
        );
        let path = files_under(t.path())
            .into_iter()
            .find(|p| p.ends_with("incremental.json"))
            .unwrap();
        fs::write(&path, b"{ torn").unwrap();
        assert_eq!(fc.load_index(), None);
        assert!(!path.exists(), "damaged record is removed");
        let w = cache.take_warnings();
        assert_eq!(w.len(), 1);
        assert_eq!(w[0].code, WARN_CACHE_CORRUPT);
    }

    #[test]
    fn cross_entries_round_trip_and_are_separate_from_results() {
        let t = TempDir::new("files-cross");
        let cache = Cache::open(CacheOptions::new(t.path()));
        let fc = cache.files(Path::new("/repo"));
        let p = rel("a.py");
        assert_eq!(fc.get_cross(&p, &KEY), None, "missing");
        let payload = r#"{"defs":[],"note":"line\nbreak"}"#;
        fc.put_cross(&p, &KEY, payload);
        assert_eq!(fc.get_cross(&p, &KEY).as_deref(), Some(payload));
        assert_eq!(fc.get(&p, &KEY), None, "not a file result");
        fc.put(&p, &KEY, &result());
        assert_eq!(fc.get(&p, &KEY), Some(result()));
        assert_eq!(fc.get_cross(&p, &KEY).as_deref(), Some(payload));
        for k in [
            FileKey {
                file_digest: "d2",
                ..KEY
            },
            FileKey {
                engine_version: "2",
                ..KEY
            },
            FileKey {
                rule_pack_version: "2026.2",
                ..KEY
            },
            FileKey {
                rules_hash: "r2",
                ..KEY
            },
        ] {
            assert_eq!(fc.get_cross(&p, &k), None, "{k:?}");
        }
        assert!(cache.take_warnings().is_empty());
    }

    #[test]
    fn corrupt_cross_entry_is_a_miss_and_can_be_overwritten() {
        let t = TempDir::new("files-cross-corrupt");
        let cache = Cache::open(CacheOptions::new(t.path()));
        let fc = cache.files(Path::new("/repo"));
        let p = rel("a.py");
        fc.put_cross(&p, &KEY, "{\"x\":1}");
        let entry = files_under(t.path())
            .into_iter()
            .find(|f| f.to_string_lossy().ends_with(".cross.json"))
            .unwrap();
        for bad in [
            &b""[..],
            b"garbage",
            &fsutil::seal(br#"{"file_digest":"d1"}"#)[..],
        ] {
            fs::write(&entry, bad).unwrap();
            assert_eq!(fc.get_cross(&p, &KEY), None);
            fc.put_cross(&p, &KEY, "{\"x\":1}");
            assert_eq!(fc.get_cross(&p, &KEY).as_deref(), Some("{\"x\":1}"));
        }
    }

    #[test]
    fn disabled_cache_ignores_cross_entries() {
        let cache = Cache::disabled();
        let fc = cache.files(Path::new("/repo"));
        fc.put_cross(&rel("a.py"), &KEY, "1");
        assert_eq!(fc.get_cross(&rel("a.py"), &KEY), None);
    }

    #[test]
    fn any_key_change_invalidates() {
        let t = TempDir::new("files-key");
        let cache = Cache::open(CacheOptions::new(t.path()));
        let fc = cache.files(Path::new("/repo"));
        let p = rel("a.py");
        fc.put(&p, &KEY, &result());
        let changed = [
            FileKey {
                file_digest: "d2",
                ..KEY
            },
            FileKey {
                engine_version: "2",
                ..KEY
            },
            FileKey {
                rule_pack_version: "2026.2",
                ..KEY
            },
            FileKey {
                rules_hash: "r2",
                ..KEY
            },
            FileKey {
                engine: Engine::Crypto,
                ..KEY
            },
        ];
        for k in changed {
            assert_eq!(fc.get(&p, &k), None, "{k:?} must not reuse the entry");
        }
        // A new version overwrites the entry; the old version is gone too.
        let v2 = FileKey {
            engine_version: "2",
            ..KEY
        };
        fc.put(&p, &v2, &FileResult::default());
        assert_eq!(fc.get(&p, &v2), Some(FileResult::default()));
        assert_eq!(fc.get(&p, &KEY), None);
        assert!(
            cache.take_warnings().is_empty(),
            "a stale entry is not corrupt"
        );
    }

    #[test]
    fn engines_of_one_file_have_separate_entries() {
        let t = TempDir::new("files-engines");
        let cache = Cache::open(CacheOptions::new(t.path()));
        let fc = cache.files(Path::new("/repo"));
        let p = rel(".env");
        let secrets = FileKey {
            engine: Engine::Secrets,
            ..KEY
        };
        let sr = FileResult {
            findings: vec![secret_finding(".env", "AKIAIOSFODNN7EXAMPLE")],
            warnings: vec![],
        };
        fc.put(&p, &KEY, &FileResult::default());
        fc.put(&p, &secrets, &sr);
        assert_eq!(fc.get(&p, &KEY), Some(FileResult::default()));
        assert_eq!(fc.get(&p, &secrets), Some(sr));
    }

    #[test]
    fn cached_secret_findings_hold_no_full_value() {
        let t = TempDir::new("files-secret");
        let cache = Cache::open(CacheOptions::new(t.path()));
        let fc = cache.files(Path::new("/repo"));
        let secret = "ghp_abcdefghijklmnopqrstuvwxyz0123456789";
        let r = FileResult {
            findings: vec![secret_finding(".env", secret)],
            warnings: vec![],
        };
        fc.put(
            &rel(".env"),
            &FileKey {
                engine: Engine::Secrets,
                ..KEY
            },
            &r,
        );
        for f in files_under(t.path()) {
            let text = fs::read_to_string(&f).unwrap();
            assert!(!text.contains(secret), "full secret in {}", f.display());
        }
    }

    #[test]
    fn corrupt_entries_are_ignored_removed_warned_and_rewritten() {
        let t = TempDir::new("files-corrupt");
        let cache = Cache::open(CacheOptions::new(t.path()));
        let fc = cache.files(Path::new("/repo"));
        let p = rel("a.py");
        fc.put(&p, &KEY, &result());
        let entry = files_under(&t.path().join("v1/files")).pop().unwrap();
        let good = fs::read(&entry).unwrap();

        let body = std::str::from_utf8(fsutil::unseal(&good).unwrap()).unwrap();
        let tampered = body.replace("\"start_line\":3", "\"start_line\":0");
        assert_ne!(tampered, body, "fixture edits the finding");
        // Same edit without fixing the checksum, and with a valid checksum.
        let tampered_raw = String::from_utf8(good.clone())
            .unwrap()
            .replace("\"start_line\":3", "\"start_line\":1");
        let tampered_finding = fsutil::seal(tampered.as_bytes());
        let corruptions: Vec<Vec<u8>> = vec![
            Vec::new(),                               // truncated to zero by a crash
            good[..good.len() / 2].to_vec(),          // torn write
            b"\xff\xfe not json".to_vec(),            // garbage
            br#"{"file_digest":"d1"}"#.to_vec(),      // no envelope
            fsutil::seal(br#"{"file_digest":"d1"}"#), // schema mismatch: missing fields
            tampered_finding,                         // a Finding that breaks its invariants
            tampered_raw.into_bytes(),                // valid JSON, checksum mismatch
        ];
        for bad in &corruptions {
            fs::write(&entry, bad).unwrap();
            assert_eq!(fc.get(&p, &KEY), None);
            assert!(!entry.exists(), "corrupt entry removed");
            fc.put(&p, &KEY, &result());
            assert_eq!(fc.get(&p, &KEY), Some(result()), "rewritten entry is used");
        }
        let w = cache.take_warnings();
        assert_eq!(w.len(), 1, "one aggregated warning: {w:?}");
        assert_eq!(w[0].code, WARN_CACHE_CORRUPT);
        assert!(w[0].message.contains("7 file results"), "{}", w[0].message);
    }

    #[test]
    fn disabled_cache_never_touches_the_file_system() {
        let t = TempDir::new("files-disabled");
        // Fill a real cache first, so a read would hit if one happened.
        Cache::open(CacheOptions::new(t.path()))
            .files(Path::new("/repo"))
            .put(&rel("a.py"), &KEY, &result());
        let before = files_under(t.path());

        let cache = Cache::disabled();
        assert!(!cache.is_enabled());
        let fc = cache.files(Path::new("/repo"));
        fc.put(&rel("b.py"), &KEY, &result());
        assert_eq!(fc.get(&rel("a.py"), &KEY), None);
        assert_eq!(files_under(t.path()), before);
        assert!(cache.take_warnings().is_empty());
    }

    #[test]
    fn write_failure_after_open_warns_once_and_stops_writing() {
        let t = TempDir::new("files-unwritable");
        let cache = Cache::open(CacheOptions::new(t.path()));
        // Replace the files directory with a regular file: every put fails.
        let files_dir = t.path().join("v1/files");
        fs::remove_dir_all(&files_dir).unwrap();
        fs::write(&files_dir, b"x").unwrap();
        let fc = cache.files(Path::new("/repo"));
        fc.put(&rel("a.py"), &KEY, &result());
        fc.put(&rel("b.py"), &KEY, &result());
        assert_eq!(fc.get(&rel("a.py"), &KEY), None);
        let w = cache.take_warnings();
        assert_eq!(w.len(), 1, "{w:?}");
        assert_eq!(w[0].code, WARN_CACHE_UNAVAILABLE);
    }

    #[test]
    fn concurrent_writers_and_readers_see_whole_entries() {
        let t = TempDir::new("files-concurrent");
        // Two Cache values on one directory stand in for two processes.
        let caches = [
            Arc::new(Cache::open(CacheOptions::new(t.path()))),
            Arc::new(Cache::open(CacheOptions::new(t.path()))),
        ];
        let variants: Vec<FileResult> = (1..=4)
            .map(|n| FileResult {
                findings: (1..=n).map(|l| code_finding("a.py", l, "md5(x)")).collect(),
                warnings: vec![],
            })
            .collect();
        let variants = Arc::new(variants);
        let handles: Vec<_> = (0..8)
            .map(|i| {
                let cache = Arc::clone(&caches[i % 2]);
                let variants = Arc::clone(&variants);
                thread::spawn(move || {
                    let fc = cache.files(Path::new("/repo"));
                    let p = rel("a.py");
                    for round in 0..25 {
                        fc.put(&p, &KEY, &variants[(i + round) % variants.len()]);
                        if let Some(got) = fc.get(&p, &KEY) {
                            assert!(variants.contains(&got), "torn or mixed entry");
                        }
                        // Distinct files written in parallel as well.
                        let own = rel(&format!("t{i}.py"));
                        fc.put(&own, &KEY, &FileResult::default());
                        assert_eq!(fc.get(&own, &KEY), Some(FileResult::default()));
                    }
                })
            })
            .collect();
        for h in handles {
            h.join().unwrap();
        }
        let last = caches[0]
            .files(Path::new("/repo"))
            .get(&rel("a.py"), &KEY)
            .unwrap();
        assert!(variants.contains(&last));
        for c in &caches {
            assert!(c.take_warnings().is_empty());
        }
        let temps: Vec<_> = files_under(t.path())
            .into_iter()
            .filter(|p| p.extension().is_some_and(|e| e == "tmp"))
            .collect();
        assert!(temps.is_empty(), "temp files left: {temps:?}");
    }
}
