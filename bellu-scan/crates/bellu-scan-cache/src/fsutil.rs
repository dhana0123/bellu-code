//! Small file helpers shared by both caches: atomic writes and tolerant reads.

use std::fs::{self, File};
use std::io::{self, Write};
use std::path::Path;
use std::process;
use std::sync::atomic::{AtomicU64, Ordering};

/// Makes temp names unique between threads of one process; the process id
/// makes them unique between processes.
static TEMP_COUNTER: AtomicU64 = AtomicU64::new(0);

/// Writes `bytes` to `path` so that readers see either the old file or the
/// whole new file, never a partial one.
///
/// The data goes to a uniquely named temp file in the same directory, which
/// is then renamed over `path`. Concurrent writers of the same path (threads
/// or processes) each rename a complete file; the last rename wins. No fsync
/// is done: a cache entry lost or truncated by a crash is detected as corrupt
/// on the next read and rewritten.
pub(crate) fn write_atomic(path: &Path, bytes: &[u8]) -> io::Result<()> {
    let dir = path
        .parent()
        .ok_or_else(|| io::Error::new(io::ErrorKind::InvalidInput, "cache path has no parent"))?;
    fs::create_dir_all(dir)?;
    let name = path
        .file_name()
        .map(|n| n.to_string_lossy())
        .unwrap_or_default();
    let n = TEMP_COUNTER.fetch_add(1, Ordering::Relaxed);
    let tmp = dir.join(format!(".{name}.{}.{n}.tmp", process::id()));
    let result = File::create_new(&tmp)
        .and_then(|mut f| f.write_all(bytes))
        .and_then(|()| fs::rename(&tmp, path));
    if result.is_err() {
        let _ = fs::remove_file(&tmp);
    }
    result
}

/// Reads a file; a missing file is `Ok(None)`.
pub(crate) fn read_optional(path: &Path) -> io::Result<Option<Vec<u8>>> {
    match fs::read(path) {
        Ok(b) => Ok(Some(b)),
        Err(e) if e.kind() == io::ErrorKind::NotFound => Ok(None),
        Err(e) => Err(e),
    }
}

/// Removes a file, ignoring "not found" and any other error: removal is only
/// cleanup and a race with another writer is harmless.
pub(crate) fn remove_quietly(path: &Path) {
    let _ = fs::remove_file(path);
}

/// On-disk envelope of a cache entry: the entry JSON exactly as written plus
/// the SHA-256 of those bytes.
#[derive(serde::Deserialize)]
#[serde(deny_unknown_fields)]
struct Sealed<'a> {
    sha256: &'a str,
    #[serde(borrow)]
    entry: &'a serde_json::value::RawValue,
}

/// Wraps an entry's JSON `body` in `{"sha256": <hex of body>, "entry": body}`.
///
/// Strict decoding alone does not catch every damaged entry: one changed
/// byte inside a string (a file path, a title) still decodes to a valid but
/// different entry. The checksum makes any change to the stored bytes a
/// detectable corruption (Req 7.13, 14.15).
pub(crate) fn seal(body: &[u8]) -> Vec<u8> {
    let h = bellu_scan_finding::sha256_hex(body);
    let mut out = Vec::with_capacity(body.len() + 90);
    out.extend_from_slice(br#"{"sha256":""#);
    out.extend_from_slice(h.as_bytes());
    out.extend_from_slice(br#"","entry":"#);
    out.extend_from_slice(body);
    out.push(b'}');
    out
}

/// The entry JSON inside a sealed file; `None` when the envelope does not
/// parse or the checksum does not match.
pub(crate) fn unseal(bytes: &[u8]) -> Option<&[u8]> {
    let s: Sealed<'_> = serde_json::from_slice(bytes).ok()?;
    let body = s.entry.get().as_bytes();
    (bellu_scan_finding::sha256_hex(body) == s.sha256).then_some(body)
}

/// Two-character shard directory name for a hex key.
pub(crate) fn shard(key: &str) -> &str {
    key.get(..2).unwrap_or("00")
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::testutil::TempDir;

    #[test]
    fn atomic_write_replaces_and_leaves_no_temp_files() {
        let t = TempDir::new("fsutil");
        let p = t.path().join("a/b/x.json");
        write_atomic(&p, b"one").unwrap();
        write_atomic(&p, b"two").unwrap();
        assert_eq!(fs::read(&p).unwrap(), b"two");
        let names: Vec<_> = fs::read_dir(p.parent().unwrap())
            .unwrap()
            .map(|e| e.unwrap().file_name())
            .collect();
        assert_eq!(names, ["x.json"]);
        assert_eq!(read_optional(&t.path().join("missing")).unwrap(), None);
    }

    #[test]
    fn seal_round_trips_and_detects_any_changed_byte() {
        let body = br#"{"file":"a.py","n":[1,2]}"#;
        let sealed = seal(body);
        assert!(serde_json::from_slice::<serde_json::Value>(&sealed).is_ok());
        assert_eq!(unseal(&sealed), Some(&body[..]));
        for i in 0..sealed.len() {
            let mut bad = sealed.clone();
            bad[i] ^= 0x01;
            assert_eq!(unseal(&bad), None, "flip at {i}");
            assert_eq!(unseal(&sealed[..i]), None, "truncated to {i}");
        }
        assert_eq!(unseal(body), None, "unsealed JSON is rejected");
    }
}
