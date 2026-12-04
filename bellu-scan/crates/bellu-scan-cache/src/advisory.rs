//! Advisory_Cache: per-purl advisory responses with a TTL and an LRU size
//! bound (Req 14.11 to 14.16).
//!
//! The in-memory index (key → size, last use) is the working copy; it is
//! merged with `index.json` on [`AdvisoryCache::flush`] under the file lock
//! `v1/lock`, so concurrent processes keep each other's entries and the
//! most recent use of each. Eviction deletes entry files at once, so this
//! process's view of the total stays within the bound after every `put`; the
//! merge on flush applies the bound to the union of all processes' entries.

use std::collections::{BTreeSet, HashMap, HashSet};
use std::fs::{self, File, OpenOptions};
use std::path::{Path, PathBuf};
use std::sync::{Arc, Mutex, MutexGuard};
use std::time::{Duration, SystemTime, UNIX_EPOCH};

use bellu_scan_finding::sha256_hex;
use serde::de::DeserializeOwned;
use serde::{Deserialize, Serialize};

use crate::{Clock, Diagnostics, fsutil, unix_ms};

const INDEX_FILE: &str = "index.json";

/// A fresh Advisory_Cache entry.
#[derive(Debug, Clone, PartialEq)]
pub struct CachedAdvisories<T> {
    /// The source that answered, for example `bskg` or `osv`.
    pub source: String,
    pub fetched_at: SystemTime,
    pub advisories: Vec<T>,
}

#[derive(Serialize)]
struct EntryOut<'a, T> {
    purl: &'a str,
    source: &'a str,
    /// Unix time in milliseconds.
    fetched_at: u64,
    advisories: &'a [T],
}

#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
struct EntryIn<T> {
    purl: String,
    source: String,
    fetched_at: u64,
    advisories: Vec<T>,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
struct IndexEntry {
    key: String,
    size: u64,
    /// Unix time in milliseconds of the last get or put.
    last_used: u64,
}

#[derive(Debug, Default, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
struct IndexFile {
    entries: Vec<IndexEntry>,
}

#[derive(Debug, Default)]
struct State {
    /// key → (size, last_used)
    entries: HashMap<String, (u64, u64)>,
    /// (last_used, key), oldest first.
    order: BTreeSet<(u64, String)>,
    total: u64,
    /// Keys this process removed since the last flush.
    removed: HashSet<String>,
    dirty: bool,
}

impl State {
    fn upsert(&mut self, key: &str, size: u64, last_used: u64) {
        self.remove(key);
        self.entries.insert(key.to_owned(), (size, last_used));
        self.order.insert((last_used, key.to_owned()));
        self.total += size;
    }
    fn remove(&mut self, key: &str) -> bool {
        match self.entries.remove(key) {
            Some((size, used)) => {
                self.order.remove(&(used, key.to_owned()));
                self.total -= size;
                true
            }
            None => false,
        }
    }
    /// Deletes least recently used entries until the total fits.
    fn evict(&mut self, dir: &Path, max: u64) {
        while self.total > max {
            let Some((_, key)) = self.order.first().cloned() else {
                break;
            };
            self.remove(&key);
            fsutil::remove_quietly(&entry_path(dir, &key));
            self.removed.insert(key);
            self.dirty = true;
        }
    }
}

#[derive(Debug)]
struct Inner {
    /// `<dir>/v1/advisories`
    dir: PathBuf,
    lock_path: PathBuf,
    ttl_ms: u64,
    max_bytes: u64,
    clock: Arc<dyn Clock>,
    diag: Arc<Diagnostics>,
    state: Mutex<State>,
}

/// The Advisory_Cache; get it from [`crate::Cache::advisories`].
#[derive(Debug)]
pub struct AdvisoryCache {
    inner: Option<Inner>,
}

fn entry_path(dir: &Path, key: &str) -> PathBuf {
    dir.join(fsutil::shard(key)).join(format!("{key}.json"))
}

fn is_key(s: &str) -> bool {
    s.len() == 64
        && s.bytes()
            .all(|b| b.is_ascii_digit() || (b'a'..=b'f').contains(&b))
}

impl AdvisoryCache {
    pub(crate) fn disabled() -> Self {
        AdvisoryCache { inner: None }
    }

    pub(crate) fn open(
        dir: PathBuf,
        lock_path: PathBuf,
        ttl: Duration,
        max_bytes: u64,
        clock: Arc<dyn Clock>,
        diag: Arc<Diagnostics>,
    ) -> Self {
        let inner = Inner {
            dir,
            lock_path,
            ttl_ms: u64::try_from(ttl.as_millis()).unwrap_or(u64::MAX),
            max_bytes,
            clock,
            diag,
            state: Mutex::default(),
        };
        let mut st = State::default();
        match inner.read_index() {
            Some(index) => {
                for e in index.entries {
                    st.upsert(&e.key, e.size, e.last_used);
                }
            }
            None => {
                inner.rebuild(&mut st);
                st.dirty = true;
            }
        }
        // The bound may have been lowered since the last run.
        st.evict(&inner.dir, inner.max_bytes);
        *inner.lock_state() = st;
        AdvisoryCache { inner: Some(inner) }
    }

    /// The entry for `purl` if it is younger than the TTL (Req 14.14).
    ///
    /// A hit marks the entry as most recently used. An entry that does not
    /// parse as `T`, or that belongs to another purl, is corrupt: it is
    /// removed, counted for the `cache_corrupt` warning and reported as a
    /// miss (Req 14.15); so is an entry whose checksum does not match. An entry dated in the future is treated as expired.
    pub fn get<T: DeserializeOwned>(&self, purl: &str) -> Option<CachedAdvisories<T>> {
        self.lookup(purl, false)
    }

    /// The entry for `purl` whatever its age; for the opt-in
    /// `vuln.serve_stale` only (the caller warns). Otherwise as [`Self::get`].
    pub fn get_stale<T: DeserializeOwned>(&self, purl: &str) -> Option<CachedAdvisories<T>> {
        self.lookup(purl, true)
    }

    fn lookup<T: DeserializeOwned>(
        &self,
        purl: &str,
        any_age: bool,
    ) -> Option<CachedAdvisories<T>> {
        let inner = self.inner.as_ref()?;
        let key = sha256_hex(purl.as_bytes());
        let path = entry_path(&inner.dir, &key);
        let Ok(Some(bytes)) = fsutil::read_optional(&path) else {
            let mut st = inner.lock_state();
            if st.remove(&key) {
                st.dirty = true;
            }
            return None;
        };
        let decoded =
            fsutil::unseal(&bytes).and_then(|b| serde_json::from_slice::<EntryIn<T>>(b).ok());
        let entry = match decoded {
            Some(e) if e.purl == purl => e,
            _ => {
                inner.diag.corrupt_advisory();
                fsutil::remove_quietly(&path);
                let mut st = inner.lock_state();
                st.remove(&key);
                st.removed.insert(key);
                st.dirty = true;
                return None;
            }
        };
        let now = unix_ms(inner.clock.now());
        let fresh = entry.fetched_at <= now && now - entry.fetched_at < inner.ttl_ms;
        if !fresh && !any_age {
            return None;
        }
        let size = bytes.len() as u64;
        {
            let mut st = inner.lock_state();
            st.upsert(&key, size, now);
            st.removed.remove(&key);
            st.dirty = true;
        }
        Some(CachedAdvisories {
            source: entry.source,
            fetched_at: UNIX_EPOCH + Duration::from_millis(entry.fetched_at),
            advisories: entry.advisories,
        })
    }

    /// Stores the advisories fetched now for `purl` from `source`, then
    /// evicts least recently used entries until the cache fits its bound
    /// (Req 14.13). A write failure disables further writes and adds a
    /// `cache_unavailable` warning.
    pub fn put<T: Serialize>(&self, purl: &str, source: &str, advisories: &[T]) {
        let Some(inner) = self.inner.as_ref() else {
            return;
        };
        if !inner.diag.writes_enabled() {
            return;
        }
        let now = unix_ms(inner.clock.now());
        let entry = EntryOut {
            purl,
            source,
            fetched_at: now,
            advisories,
        };
        let Ok(body) = serde_json::to_vec(&entry) else {
            return;
        };
        let bytes = fsutil::seal(&body);
        let key = sha256_hex(purl.as_bytes());
        if let Err(e) = fsutil::write_atomic(&entry_path(&inner.dir, &key), &bytes) {
            inner.diag.unavailable(&inner.dir, &e);
            return;
        }
        let mut st = inner.lock_state();
        st.upsert(&key, bytes.len() as u64, now);
        st.removed.remove(&key);
        st.dirty = true;
        st.evict(&inner.dir, inner.max_bytes);
    }

    /// Total size in bytes of the entries this process knows about.
    pub fn total_bytes(&self) -> u64 {
        self.inner.as_ref().map_or(0, |i| i.lock_state().total)
    }

    /// Merges the in-memory index into `index.json` under the file lock and
    /// applies the size bound to the merged set.
    pub(crate) fn flush(&self) {
        let Some(inner) = self.inner.as_ref() else {
            return;
        };
        let mut st = inner.lock_state();
        if !st.dirty || !inner.diag.writes_enabled() {
            return;
        }
        // Serialize index updates between processes. If locking is not
        // supported here, go on: the index is advisory and self-repairing.
        let lock = OpenOptions::new()
            .create(true)
            .truncate(false)
            .write(true)
            .open(&inner.lock_path);
        let _guard = lock.ok().filter(|f: &File| f.lock().is_ok());

        if let Some(disk) = inner.read_index() {
            for e in disk.entries {
                if st.removed.contains(&e.key) {
                    continue;
                }
                match st.entries.get(&e.key) {
                    Some(&(_, used)) if used >= e.last_used => {}
                    _ => st.upsert(&e.key, e.size, e.last_used),
                }
            }
        }
        // Entries another process evicted since we loaded the index.
        let gone: Vec<String> = st
            .entries
            .keys()
            .filter(|k| !entry_path(&inner.dir, k).is_file())
            .cloned()
            .collect();
        for k in gone {
            st.remove(&k);
        }
        st.evict(&inner.dir, inner.max_bytes);

        // Oldest first, as `order` is sorted.
        let entries: Vec<IndexEntry> = st
            .order
            .iter()
            .map(|(used, key)| IndexEntry {
                key: key.clone(),
                size: st.entries[key].0,
                last_used: *used,
            })
            .collect();
        let Ok(bytes) = serde_json::to_vec(&IndexFile { entries }) else {
            return;
        };
        match fsutil::write_atomic(&inner.dir.join(INDEX_FILE), &bytes) {
            Ok(()) => {
                st.removed.clear();
                st.dirty = false;
            }
            Err(e) => inner.diag.unavailable(&inner.dir, &e),
        }
    }
}

impl Drop for AdvisoryCache {
    fn drop(&mut self) {
        self.flush();
    }
}

impl Inner {
    fn lock_state(&self) -> MutexGuard<'_, State> {
        self.state.lock().unwrap_or_else(|e| e.into_inner())
    }

    /// The index on disk; `None` when it is missing or corrupt (corrupt is
    /// counted for the warning).
    fn read_index(&self) -> Option<IndexFile> {
        let bytes = fsutil::read_optional(&self.dir.join(INDEX_FILE)).ok()??;
        match serde_json::from_slice::<IndexFile>(&bytes) {
            Ok(i) if i.entries.iter().all(|e| is_key(&e.key)) => Some(i),
            _ => {
                self.diag.corrupt_advisory();
                None
            }
        }
    }

    /// Rebuilds the index from the entry files, using the modification time
    /// as the last use.
    fn rebuild(&self, st: &mut State) {
        let Ok(shards) = fs::read_dir(&self.dir) else {
            return;
        };
        for shard in shards.flatten() {
            let Ok(files) = fs::read_dir(shard.path()) else {
                continue;
            };
            for f in files.flatten() {
                let name = f.file_name();
                let Some(key) = name.to_str().and_then(|n| n.strip_suffix(".json")) else {
                    continue;
                };
                let Ok(meta) = f.metadata() else { continue };
                if !is_key(key) || !meta.is_file() {
                    continue;
                }
                let used = meta.modified().map(unix_ms).unwrap_or(0);
                st.upsert(key, meta.len(), used);
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use std::thread;

    use serde_json::{Value, json};

    use super::*;
    use crate::testutil::TempDir;
    use crate::{Cache, CacheOptions, DEFAULT_ADVISORY_TTL, ManualClock, WARN_CACHE_CORRUPT};

    const T0: u64 = 1_700_000_000_000;

    fn clock() -> Arc<ManualClock> {
        Arc::new(ManualClock::new(UNIX_EPOCH + Duration::from_millis(T0)))
    }

    fn open(dir: &Path, clock: &Arc<ManualClock>, max: u64) -> Cache {
        let clock: Arc<dyn Clock> = clock.clone();
        Cache::open(CacheOptions {
            advisory_max_bytes: max,
            clock,
            ..CacheOptions::new(dir)
        })
    }

    fn adv(id: &str) -> Vec<Value> {
        vec![json!({ "id": id, "affected": ["< 1.2.3"] })]
    }

    fn entry_file(dir: &Path, purl: &str) -> PathBuf {
        entry_path(&dir.join("v1/advisories"), &sha256_hex(purl.as_bytes()))
    }

    fn index(dir: &Path) -> IndexFile {
        serde_json::from_slice(&fs::read(dir.join("v1/advisories/index.json")).unwrap()).unwrap()
    }

    #[test]
    fn round_trip_and_layout() {
        let t = TempDir::new("adv-rt");
        let c = clock();
        let cache = open(t.path(), &c, u64::MAX);
        let a = cache.advisories();
        assert_eq!(a.get::<Value>("pkg:npm/lodash@4.17.20"), None);
        a.put("pkg:npm/lodash@4.17.20", "bskg", &adv("GHSA-1"));
        let got = a.get::<Value>("pkg:npm/lodash@4.17.20").unwrap();
        assert_eq!(got.source, "bskg");
        assert_eq!(got.advisories, adv("GHSA-1"));
        assert_eq!(got.fetched_at, UNIX_EPOCH + Duration::from_millis(T0));
        let f = entry_file(t.path(), "pkg:npm/lodash@4.17.20");
        let on_disk: Value = serde_json::from_slice(&fs::read(&f).unwrap()).unwrap();
        assert_eq!(on_disk["entry"]["purl"], "pkg:npm/lodash@4.17.20");
        assert_eq!(on_disk["sha256"].as_str().unwrap().len(), 64);
        // An empty advisory list (package known to be clean) is a hit too.
        a.put::<Value>("pkg:npm/clean@1.0.0", "osv", &[]);
        assert_eq!(
            a.get::<Value>("pkg:npm/clean@1.0.0").unwrap().advisories,
            Vec::<Value>::new()
        );
        cache.flush();
        assert_eq!(index(t.path()).entries.len(), 2);
        assert!(cache.take_warnings().is_empty());
    }

    #[test]
    fn ttl_boundary_and_future_dates() {
        let t = TempDir::new("adv-ttl");
        let c = clock();
        let cache = open(t.path(), &c, u64::MAX);
        let a = cache.advisories();
        a.put("pkg:pypi/requests@2.0.0", "osv", &adv("PYSEC-1"));
        c.advance(DEFAULT_ADVISORY_TTL - Duration::from_millis(1));
        assert!(
            a.get::<Value>("pkg:pypi/requests@2.0.0").is_some(),
            "1 ms before the TTL: fresh"
        );
        c.advance(Duration::from_millis(1));
        assert!(
            a.get::<Value>("pkg:pypi/requests@2.0.0").is_none(),
            "age == TTL: expired"
        );
        // Only the opt-in stale read still sees it.
        assert_eq!(
            a.get_stale::<Value>("pkg:pypi/requests@2.0.0")
                .unwrap()
                .advisories,
            adv("PYSEC-1")
        );
        assert!(a.get_stale::<Value>("pkg:pypi/absent@1.0.0").is_none());
        // Rewriting refreshes it.
        a.put("pkg:pypi/requests@2.0.0", "osv", &adv("PYSEC-1"));
        assert!(a.get::<Value>("pkg:pypi/requests@2.0.0").is_some());
        // Clock moved back (entry from the future): expired, refetch.
        c.set(UNIX_EPOCH + Duration::from_millis(T0));
        assert!(a.get::<Value>("pkg:pypi/requests@2.0.0").is_none());
        assert!(cache.take_warnings().is_empty());
    }

    #[test]
    fn lru_evicts_least_recently_used_first() {
        let t = TempDir::new("adv-lru");
        let c = clock();
        // Measure one entry, then allow exactly three.
        let probe = TempDir::new("adv-lru-probe");
        let size = {
            let p = open(probe.path(), &c, u64::MAX);
            p.advisories().put("pkg:npm/a@1.0.0", "bskg", &adv("X"));
            p.advisories().total_bytes()
        };
        let cache = open(t.path(), &c, 3 * size);
        let a = cache.advisories();
        for p in ["pkg:npm/a@1.0.0", "pkg:npm/b@1.0.0", "pkg:npm/c@1.0.0"] {
            a.put(p, "bskg", &adv("X"));
            c.advance(Duration::from_secs(1));
        }
        // Reading `a` makes `b` the least recently used.
        assert!(a.get::<Value>("pkg:npm/a@1.0.0").is_some());
        c.advance(Duration::from_secs(1));
        a.put("pkg:npm/d@1.0.0", "bskg", &adv("X"));
        assert!(
            !entry_file(t.path(), "pkg:npm/b@1.0.0").exists(),
            "b evicted"
        );
        for p in ["pkg:npm/a@1.0.0", "pkg:npm/c@1.0.0", "pkg:npm/d@1.0.0"] {
            assert!(a.get::<Value>(p).is_some(), "{p} kept");
            c.advance(Duration::from_secs(1));
        }
        assert!(a.total_bytes() <= 3 * size);
        // Reads went a, c, d; two more puts evict a, then c.
        a.put("pkg:npm/e@1.0.0", "bskg", &adv("X"));
        assert!(
            !entry_file(t.path(), "pkg:npm/a@1.0.0").exists(),
            "a evicted"
        );
        assert!(entry_file(t.path(), "pkg:npm/c@1.0.0").exists());
        c.advance(Duration::from_secs(1));
        a.put("pkg:npm/f@1.0.0", "bskg", &adv("X"));
        assert!(
            !entry_file(t.path(), "pkg:npm/c@1.0.0").exists(),
            "c evicted"
        );
        cache.flush();
        let idx = index(t.path());
        assert_eq!(idx.entries.len(), 3);
        assert!(idx.entries.iter().map(|e| e.size).sum::<u64>() <= 3 * size);
        drop(cache);

        // Reopening with a smaller bound evicts down to it, oldest first.
        let cache = open(t.path(), &c, size);
        let a = cache.advisories();
        assert!(a.get::<Value>("pkg:npm/f@1.0.0").is_some(), "newest kept");
        assert!(a.get::<Value>("pkg:npm/d@1.0.0").is_none());
        assert!(a.get::<Value>("pkg:npm/e@1.0.0").is_none());
    }

    #[test]
    fn corrupt_entries_and_index_are_ignored_and_warned() {
        let t = TempDir::new("adv-corrupt");
        let c = clock();
        let cache = open(t.path(), &c, u64::MAX);
        let a = cache.advisories();
        let purl = "pkg:golang/example.com/m@v1.0.0";
        a.put(purl, "bskg", &adv("GO-1"));
        let f = entry_file(t.path(), purl);
        let other_purl =
            br#"{"purl":"pkg:other/x@1","source":"bskg","fetched_at":1,"advisories":[]}"#;
        let mut flipped = fs::read(&f).unwrap();
        let at = flipped.len() - 6;
        flipped[at] ^= 0x01; // "GO-1" becomes "GO-0": still valid JSON
        for bad in [
            Vec::new(),
            b"{not json".to_vec(),
            other_purl.to_vec(),      // valid entry JSON without the envelope
            fsutil::seal(other_purl), // sealed, but for another purl
            flipped,                  // checksum mismatch
        ] {
            fs::write(&f, &bad).unwrap();
            assert!(a.get::<Value>(purl).is_none());
            assert!(!f.exists(), "corrupt entry removed");
            a.put(purl, "bskg", &adv("GO-1"));
            assert!(a.get::<Value>(purl).is_some(), "rewritten");
        }
        // A typed read that does not match the stored shape is corrupt too.
        #[derive(Deserialize, Debug, PartialEq)]
        #[allow(dead_code)]
        struct Strict {
            id: u32,
        }
        assert!(a.get::<Strict>(purl).is_none());
        cache.flush();
        drop(cache);

        fs::write(t.path().join("v1/advisories/index.json"), b"[1,2").unwrap();
        let cache = open(t.path(), &c, u64::MAX);
        // The index is rebuilt from the directory; the entry removed by the
        // Strict read is not in it.
        assert!(cache.advisories().get::<Value>(purl).is_none());
        assert_eq!(cache.advisories().total_bytes(), 0);
        let w = cache.take_warnings();
        assert_eq!(w.len(), 1);
        assert_eq!(w[0].code, WARN_CACHE_CORRUPT);
        assert!(
            w[0].message.contains("1 advisory entries"),
            "{}",
            w[0].message
        );
        cache.flush();
        assert!(
            index(t.path()).entries.is_empty(),
            "rebuilt index has no stale keys"
        );
    }

    #[test]
    fn disabled_never_reads_or_writes() {
        let t = TempDir::new("adv-disabled");
        let c = clock();
        open(t.path(), &c, u64::MAX)
            .advisories()
            .put("pkg:npm/a@1.0.0", "bskg", &adv("X"));
        let cache = Cache::disabled();
        assert!(cache.advisories().get::<Value>("pkg:npm/a@1.0.0").is_none());
        cache.advisories().put("pkg:npm/b@1.0.0", "bskg", &adv("X"));
        cache.flush();
        assert!(!entry_file(t.path(), "pkg:npm/b@1.0.0").exists());
        assert_eq!(cache.advisories().total_bytes(), 0);
    }

    #[test]
    fn concurrent_processes_merge_index_and_respect_bound() {
        let t = TempDir::new("adv-concurrent");
        let c = clock();
        let size = {
            let probe = TempDir::new("adv-concurrent-probe");
            let p = open(probe.path(), &c, u64::MAX);
            p.advisories().put("pkg:npm/p00@1.0.0", "bskg", &adv("X"));
            p.advisories().total_bytes()
        };
        let max = 10 * size;
        let caches = [
            Arc::new(open(t.path(), &c, max)),
            Arc::new(open(t.path(), &c, max)),
        ];
        let handles: Vec<_> = (0..8)
            .map(|i| {
                let cache = Arc::clone(&caches[i % 2]);
                thread::spawn(move || {
                    for n in 0..6 {
                        // Overlapping purls between threads and "processes".
                        let purl = format!("pkg:npm/p{:02}@1.0.0", (i * 3 + n) % 20);
                        cache.advisories().put(&purl, "bskg", &adv("X"));
                        if let Some(hit) = cache.advisories().get::<Value>(&purl) {
                            assert_eq!(hit.advisories, adv("X"));
                        }
                        if n % 3 == 0 {
                            cache.flush();
                        }
                    }
                })
            })
            .collect();
        for h in handles {
            h.join().unwrap();
        }
        for cache in &caches {
            cache.flush();
            assert!(cache.take_warnings().is_empty());
        }
        let idx = index(t.path());
        let keys: HashSet<_> = idx.entries.iter().map(|e| e.key.clone()).collect();
        assert_eq!(keys.len(), idx.entries.len(), "no duplicate keys");
        assert!(idx.entries.iter().map(|e| e.size).sum::<u64>() <= max);
        let on_disk: usize = fs::read_dir(t.path().join("v1/advisories"))
            .unwrap()
            .flatten()
            .filter(|e| e.path().is_dir())
            .map(|s| fs::read_dir(s.path()).unwrap().count())
            .sum();
        assert!(on_disk <= 10, "disk holds at most the bound: {on_disk}");
        for e in &idx.entries {
            assert!(
                entry_path(&t.path().join("v1/advisories"), &e.key).is_file(),
                "index entry has a file"
            );
        }
    }
}
