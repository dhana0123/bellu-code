//! `bellu-scan-cache`: the file-result cache and the Advisory_Cache of
//! bellu-scan (Requirement 7, criteria 10 to 16; Requirement 14, criteria 11
//! to 16).
//!
//! Layout under the cache directory (`cache.dir`, default
//! `~/.cache/bellu-scan`):
//!
//! ```text
//! v1/files/<sha256(target_root)>/<shard>/<sha256(rel_path)>.<engine>.json
//! v1/advisories/<shard>/<sha256(purl)>.json
//! v1/advisories/index.json      LRU index { entries: [{key, size, last_used}] }
//! v1/lock                       cross-process lock for index updates
//! ```
//!
//! `<shard>` is the first two hex characters of the file's hash name.
//!
//! Each entry file is the envelope `{"sha256": <hex>, "entry": {...}}`,
//! where the hash covers the exact bytes of `entry`; an entry whose
//! checksum does not match is corrupt.
//!
//! The cache never fails a scan. Every problem becomes a [`Warning`] that
//! the caller collects with [`Cache::take_warnings`]:
//! - a corrupt entry is treated as a miss, removed, and counted in one
//!   [`WARN_CACHE_CORRUPT`] warning; the caller's next `put` rewrites it;
//! - a cache directory that cannot be created or written gives one
//!   [`WARN_CACHE_UNAVAILABLE`] warning and the scan goes on without
//!   writing to the cache.
//!
//! [`Cache::disabled`] (`--no-cache`) never touches the file system.
//!
//! All writes are atomic (temp file in the same directory, then rename), so
//! threads of the rayon pool and concurrent bellu-scan processes may share
//! one cache directory; the last writer of an entry wins.

mod advisory;
mod files;
mod fsutil;
#[cfg(test)]
mod testutil;

use std::fmt;
use std::fs;
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::sync::{Arc, Mutex};
use std::time::{Duration, SystemTime, UNIX_EPOCH};

use bellu_scan_finding::Warning;

pub use advisory::{AdvisoryCache, CachedAdvisories};
pub use files::{FileCache, FileKey, FileResult};

/// Layout version: the first directory level below the cache directory.
pub const LAYOUT_VERSION: &str = "v1";
/// Warning code: one or more cache entries were corrupt and were ignored.
pub const WARN_CACHE_CORRUPT: &str = "cache_corrupt";
/// Warning code: the cache directory cannot be created or written.
pub const WARN_CACHE_UNAVAILABLE: &str = "cache_unavailable";
/// Default Advisory_Cache time to live (`vuln.cache_ttl`, Req 14.12).
pub const DEFAULT_ADVISORY_TTL: Duration = Duration::from_secs(24 * 60 * 60);
/// Default Advisory_Cache size bound (`vuln.cache_max_mb`, Req 14.13).
pub const DEFAULT_ADVISORY_MAX_BYTES: u64 = 100 * 1024 * 1024;

/// Source of the current time, injectable so TTL and LRU behaviour can be
/// tested without sleeping.
pub trait Clock: Send + Sync + fmt::Debug {
    fn now(&self) -> SystemTime;
}

/// The real wall clock.
#[derive(Debug, Default, Clone, Copy)]
pub struct SystemClock;

impl Clock for SystemClock {
    fn now(&self) -> SystemTime {
        SystemTime::now()
    }
}

/// A clock that only moves when told to; for tests of TTL and LRU order.
#[derive(Debug)]
pub struct ManualClock(Mutex<SystemTime>);

impl ManualClock {
    pub fn new(start: SystemTime) -> Self {
        ManualClock(Mutex::new(start))
    }
    pub fn set(&self, t: SystemTime) {
        *self.0.lock().unwrap_or_else(|e| e.into_inner()) = t;
    }
    pub fn advance(&self, d: Duration) {
        let mut t = self.0.lock().unwrap_or_else(|e| e.into_inner());
        *t += d;
    }
}

impl Clock for ManualClock {
    fn now(&self) -> SystemTime {
        *self.0.lock().unwrap_or_else(|e| e.into_inner())
    }
}

/// Plain inputs for [`Cache::open`]; the caller maps configuration keys
/// (`cache.dir`, `vuln.cache_ttl`, `vuln.cache_max_mb`) onto them.
#[derive(Debug, Clone)]
pub struct CacheOptions {
    pub dir: PathBuf,
    pub advisory_ttl: Duration,
    pub advisory_max_bytes: u64,
    pub clock: Arc<dyn Clock>,
}

impl CacheOptions {
    /// Options with the default TTL, size bound and the system clock.
    pub fn new(dir: impl Into<PathBuf>) -> Self {
        CacheOptions {
            dir: dir.into(),
            advisory_ttl: DEFAULT_ADVISORY_TTL,
            advisory_max_bytes: DEFAULT_ADVISORY_MAX_BYTES,
            clock: Arc::new(SystemClock),
        }
    }
}

/// Problems seen while using the cache, turned into warnings on demand.
#[derive(Debug, Default)]
pub(crate) struct Diagnostics {
    corrupt_files: AtomicU64,
    corrupt_advisories: AtomicU64,
    /// Set once a write failed; later writes are skipped.
    writes_off: AtomicBool,
    unavailable: Mutex<Option<String>>,
}

impl Diagnostics {
    pub(crate) fn corrupt_file(&self) {
        self.corrupt_files.fetch_add(1, Ordering::Relaxed);
    }
    pub(crate) fn corrupt_advisory(&self) {
        self.corrupt_advisories.fetch_add(1, Ordering::Relaxed);
    }
    pub(crate) fn writes_enabled(&self) -> bool {
        !self.writes_off.load(Ordering::Relaxed)
    }
    /// Records that the cache directory cannot be written; the first reason
    /// is kept for the warning and later writes are skipped.
    pub(crate) fn unavailable(&self, dir: &Path, err: &std::io::Error) {
        self.writes_off.store(true, Ordering::Relaxed);
        let mut slot = self.unavailable.lock().unwrap_or_else(|e| e.into_inner());
        if slot.is_none() {
            *slot = Some(format!(
                "cache directory {} cannot be used ({err}); continuing without cache",
                dir.display()
            ));
        }
    }
    fn take(&self) -> Vec<Warning> {
        let mut out = Vec::new();
        if let Some(msg) = self
            .unavailable
            .lock()
            .unwrap_or_else(|e| e.into_inner())
            .take()
        {
            out.push(Warning::new(WARN_CACHE_UNAVAILABLE, msg));
        }
        let files = self.corrupt_files.swap(0, Ordering::Relaxed);
        let advisories = self.corrupt_advisories.swap(0, Ordering::Relaxed);
        if files + advisories > 0 {
            out.push(Warning::new(
                WARN_CACHE_CORRUPT,
                format!(
                    "ignored {} corrupt cache entries ({files} file results, {advisories} advisory entries); \
                     the affected data was computed again and the entries rewritten",
                    files + advisories
                ),
            ));
        }
        out
    }
}

/// The bellu-scan cache: file results plus the Advisory_Cache.
///
/// `Cache` is `Send + Sync`; share it as `Arc<Cache>` across the rayon pool.
#[derive(Debug)]
pub struct Cache {
    /// `<dir>/v1`; `None` when disabled.
    root: Option<PathBuf>,
    advisories: AdvisoryCache,
    diag: Arc<Diagnostics>,
}

impl Cache {
    /// A cache that never reads or writes (`--no-cache`, Req 7.15, 14.16).
    pub fn disabled() -> Self {
        Cache {
            root: None,
            advisories: AdvisoryCache::disabled(),
            diag: Arc::default(),
        }
    }

    /// Opens (and creates) the cache under `opts.dir`. Never fails: when the
    /// directory cannot be created or written, the returned cache is disabled
    /// and holds a [`WARN_CACHE_UNAVAILABLE`] warning (Req 7.14).
    pub fn open(opts: CacheOptions) -> Self {
        let diag = Arc::new(Diagnostics::default());
        let root = opts.dir.join(LAYOUT_VERSION);
        if let Err(e) = prepare(&root) {
            diag.unavailable(&opts.dir, &e);
            return Cache {
                root: None,
                advisories: AdvisoryCache::disabled(),
                diag,
            };
        }
        let advisories = AdvisoryCache::open(
            root.join("advisories"),
            root.join("lock"),
            opts.advisory_ttl,
            opts.advisory_max_bytes,
            opts.clock,
            Arc::clone(&diag),
        );
        Cache {
            root: Some(root),
            advisories,
            diag,
        }
    }

    /// Whether the cache reads entries (false for [`Cache::disabled`] and an
    /// unusable directory).
    pub fn is_enabled(&self) -> bool {
        self.root.is_some()
    }

    /// The file-result cache for one Target. `target_root` should be the
    /// canonical absolute Target path so that two spellings of one Target
    /// share entries.
    pub fn files(&self, target_root: &Path) -> FileCache<'_> {
        FileCache::new(self, target_root)
    }

    /// The Advisory_Cache.
    pub fn advisories(&self) -> &AdvisoryCache {
        &self.advisories
    }

    /// Writes pending Advisory_Cache index changes (LRU order, evictions).
    /// Also done on drop; call it before [`Cache::take_warnings`] so that
    /// problems found while flushing are reported.
    pub fn flush(&self) {
        self.advisories.flush();
    }

    /// Returns the warnings collected so far and clears them.
    pub fn take_warnings(&self) -> Vec<Warning> {
        self.diag.take()
    }

    pub(crate) fn root(&self) -> Option<&Path> {
        self.root.as_deref()
    }

    pub(crate) fn diag(&self) -> &Diagnostics {
        &self.diag
    }
}

/// Creates the layout and proves the directory is writable.
fn prepare(root: &Path) -> std::io::Result<()> {
    fs::create_dir_all(root.join("files"))?;
    fs::create_dir_all(root.join("advisories"))?;
    let probe = root.join("probe");
    fsutil::write_atomic(&probe, b"ok")?;
    fsutil::remove_quietly(&probe);
    Ok(())
}

/// Milliseconds since the Unix epoch; times before the epoch map to 0.
pub(crate) fn unix_ms(t: SystemTime) -> u64 {
    t.duration_since(UNIX_EPOCH)
        .map(|d| u64::try_from(d.as_millis()).unwrap_or(u64::MAX))
        .unwrap_or(0)
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::testutil::TempDir;

    #[test]
    fn unwritable_directory_gives_warning_and_disabled_cache() {
        let t = TempDir::new("unwritable");
        // A regular file where the directory should be: create_dir_all fails
        // on every platform and for every user, root included.
        let blocker = t.path().join("cache");
        fs::write(&blocker, b"x").unwrap();
        let cache = Cache::open(CacheOptions::new(&blocker));
        assert!(!cache.is_enabled());
        let w = cache.take_warnings();
        assert_eq!(w.len(), 1);
        assert_eq!(w[0].code, WARN_CACHE_UNAVAILABLE);
        assert!(w[0].message.contains("continuing without cache"));
        assert!(cache.take_warnings().is_empty(), "warnings are taken once");
    }

    #[test]
    fn open_creates_layout() {
        let t = TempDir::new("layout");
        let cache = Cache::open(CacheOptions::new(t.path()));
        assert!(cache.is_enabled());
        assert!(t.path().join("v1/files").is_dir());
        assert!(t.path().join("v1/advisories").is_dir());
        assert!(!t.path().join("v1/probe").exists());
        assert!(cache.take_warnings().is_empty());
    }

    #[test]
    fn cache_is_send_and_sync() {
        fn check<T: Send + Sync>() {}
        check::<Cache>();
    }
}
