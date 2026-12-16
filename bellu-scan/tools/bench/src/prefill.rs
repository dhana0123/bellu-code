//! Pre-filled Advisory_Cache and local advisory database for the vuln corpus
//! (Requirement 39.2): the corpus never depends on network state.
//!
//! `bench/advisories/<project>.json` holds `{"entries":[{"purl","advisories"}]}`
//! with OSV records written for the Benchmark_Suite. The same records are
//! written into bellu-scan's Advisory_Cache and, as one stored zip per
//! ecosystem, into the local database layout osv-scanner reads offline.
use bellu_scan_cache::{Cache, CacheOptions};
use serde_json::Value;
use std::collections::BTreeMap;
use std::fs;
use std::path::Path;

/// The CRC-32 (IEEE) of `data`.
pub fn crc32(data: &[u8]) -> u32 {
    let mut crc = !0u32;
    for &b in data {
        crc ^= u32::from(b);
        for _ in 0..8 {
            crc = if crc & 1 == 1 {
                (crc >> 1) ^ 0xEDB8_8320
            } else {
                crc >> 1
            };
        }
    }
    !crc
}

/// A zip archive with uncompressed entries.
pub fn stored_zip(entries: &[(String, Vec<u8>)]) -> Vec<u8> {
    let mut out = Vec::new();
    let mut central = Vec::new();
    for (name, data) in entries {
        let offset = out.len() as u32;
        let crc = crc32(data);
        let (size, nlen) = (data.len() as u32, name.len() as u16);
        let mut local = Vec::new();
        local.extend_from_slice(&0x0403_4b50u32.to_le_bytes());
        local.extend_from_slice(&[20, 0, 0, 0, 0, 0, 0, 0, 0x21, 0]);
        local.extend_from_slice(&crc.to_le_bytes());
        local.extend_from_slice(&size.to_le_bytes());
        local.extend_from_slice(&size.to_le_bytes());
        local.extend_from_slice(&nlen.to_le_bytes());
        local.extend_from_slice(&0u16.to_le_bytes());
        local.extend_from_slice(name.as_bytes());
        out.extend_from_slice(&local);
        out.extend_from_slice(data);
        central.extend_from_slice(&0x0201_4b50u32.to_le_bytes());
        central.extend_from_slice(&[20, 0, 20, 0, 0, 0, 0, 0, 0, 0, 0x21, 0]);
        central.extend_from_slice(&crc.to_le_bytes());
        central.extend_from_slice(&size.to_le_bytes());
        central.extend_from_slice(&size.to_le_bytes());
        central.extend_from_slice(&nlen.to_le_bytes());
        central.extend_from_slice(&[0; 12]);
        central.extend_from_slice(&offset.to_le_bytes());
        central.extend_from_slice(name.as_bytes());
    }
    let (start, len, count) = (out.len() as u32, central.len() as u32, entries.len() as u16);
    out.extend_from_slice(&central);
    out.extend_from_slice(&0x0605_4b50u32.to_le_bytes());
    out.extend_from_slice(&[0; 4]);
    out.extend_from_slice(&count.to_le_bytes());
    out.extend_from_slice(&count.to_le_bytes());
    out.extend_from_slice(&len.to_le_bytes());
    out.extend_from_slice(&start.to_le_bytes());
    out.extend_from_slice(&0u16.to_le_bytes());
    out
}

/// The `entries` of every `*.json` file in `dir`, in file-name order.
pub fn load_entries(dir: &Path) -> Result<Vec<(String, Vec<Value>)>, String> {
    let mut files: Vec<_> = fs::read_dir(dir)
        .map_err(|e| format!("{}: {e}", dir.display()))?
        .filter_map(|e| e.ok().map(|e| e.path()))
        .filter(|p| p.extension().is_some_and(|x| x == "json"))
        .collect();
    files.sort();
    let mut out = Vec::new();
    for f in files {
        let text = fs::read_to_string(&f).map_err(|e| format!("{}: {e}", f.display()))?;
        let doc: Value =
            serde_json::from_str(&text).map_err(|e| format!("{}: {e}", f.display()))?;
        for e in doc["entries"].as_array().into_iter().flatten() {
            let purl = e["purl"]
                .as_str()
                .ok_or_else(|| format!("{}: entry without purl", f.display()))?;
            let advisories = e["advisories"].as_array().cloned().unwrap_or_default();
            out.push((purl.to_owned(), advisories));
        }
    }
    Ok(out)
}

/// Write every entry into the Advisory_Cache under `<home>/.cache/bellu-scan`
/// (the default cache folder when `HOME` is `home`). A purl with no
/// advisories is cached too, as "answered, clean".
pub fn fill_cache(home: &Path, entries: &[(String, Vec<Value>)]) -> Result<(), String> {
    let dir = home.join(".cache").join("bellu-scan");
    fs::create_dir_all(&dir).map_err(|e| e.to_string())?;
    let cache = Cache::open(CacheOptions::new(&dir));
    for (purl, advisories) in entries {
        cache.advisories().put(purl, "osv", advisories);
    }
    cache.flush();
    let warnings = cache.take_warnings();
    if warnings.is_empty() {
        Ok(())
    } else {
        Err(format!("advisory cache: {warnings:?}"))
    }
}

/// Write `<db>/osv-scalibr/<ecosystem>/all.zip` from the distinct records.
pub fn write_osv_db(db: &Path, entries: &[(String, Vec<Value>)]) -> Result<(), String> {
    let mut by_eco: BTreeMap<String, BTreeMap<String, Vec<u8>>> = BTreeMap::new();
    for (_, advisories) in entries {
        for a in advisories {
            let Some(id) = a["id"].as_str() else { continue };
            for aff in a["affected"].as_array().into_iter().flatten() {
                if let Some(eco) = aff["package"]["ecosystem"].as_str() {
                    let body = serde_json::to_vec(a).map_err(|e| e.to_string())?;
                    by_eco
                        .entry(eco.to_owned())
                        .or_default()
                        .insert(format!("{id}.json"), body);
                }
            }
        }
    }
    for (eco, files) in by_eco {
        let dir = db.join("osv-scalibr").join(&eco);
        fs::create_dir_all(&dir).map_err(|e| e.to_string())?;
        let entries: Vec<(String, Vec<u8>)> = files.into_iter().collect();
        fs::write(dir.join("all.zip"), stored_zip(&entries)).map_err(|e| e.to_string())?;
    }
    Ok(())
}
