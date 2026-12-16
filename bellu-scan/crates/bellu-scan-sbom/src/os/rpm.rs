//! rpm: the package database in its three on-disk forms and the package
//! header inside each record.
//!
//! - `rpmdb.sqlite` (rpm 4.16 and later): table `Packages(hnum, blob)`.
//! - `Packages` (Berkeley DB hash file, rpm up to 4.15 on RHEL 7/8, CentOS).
//! - `Packages.db` (NDB, SUSE and some containers).
//!
//! Each record is a header blob: `il` and `dl` (both big-endian u32), `il`
//! index entries of 16 bytes (tag, type, offset, count) and `dl` bytes of
//! data. Only a few tags are read. Berkeley DB btree files, files with
//! another page layout and encrypted files are reported with a warning.
use std::collections::HashMap;

use bellu_scan_finding::Relationship;

use super::sqlite::Db;
use super::{MAX_PACKAGES, distro_for, link, provide, warn_skipped};
use crate::model::{Builder, ParseCtx, RawPkg};

const ECO: &str = "rpm";

const TAG_NAME: u32 = 1000;
const TAG_VERSION: u32 = 1001;
const TAG_RELEASE: u32 = 1002;
const TAG_EPOCH: u32 = 1003;
const TAG_LICENSE: u32 = 1014;
const TAG_ARCH: u32 = 1022;
const TAG_SOURCERPM: u32 = 1044;
const TAG_PROVIDENAME: u32 = 1047;
const TAG_REQUIRENAME: u32 = 1049;

/// Largest index a header may claim; real headers have a few hundred entries.
const MAX_ENTRIES: usize = 1 << 16;
/// Entries read from one string array (file lists are not read at all).
const MAX_ARRAY: usize = 4096;

/// What the SBOM takes from one header.
#[derive(Debug, Default, PartialEq)]
pub(crate) struct Header {
    pub name: String,
    pub version: String,
    pub release: String,
    pub epoch: Option<u32>,
    pub arch: String,
    pub license: String,
    pub source_rpm: String,
    pub provides: Vec<String>,
    pub requires: Vec<String>,
}

fn be32(b: &[u8], at: usize) -> Option<u32> {
    Some(u32::from_be_bytes(b.get(at..at + 4)?.try_into().ok()?))
}

/// Parses a header blob; `None` when it is not one.
pub(crate) fn parse_header(blob: &[u8]) -> Option<Header> {
    let il = usize::try_from(be32(blob, 0)?).ok()?;
    let dl = usize::try_from(be32(blob, 4)?).ok()?;
    if il == 0 || il > MAX_ENTRIES {
        return None;
    }
    let data_at = 8usize.checked_add(il.checked_mul(16)?)?;
    let data = blob.get(data_at..data_at.checked_add(dl)?)?;
    let mut h = Header::default();
    let mut seen_name = false;
    for i in 0..il {
        let e = 8 + i * 16;
        let tag = be32(blob, e)?;
        let ty = be32(blob, e + 4)?;
        let off = usize::try_from(be32(blob, e + 8)?).ok()?;
        let count = usize::try_from(be32(blob, e + 12)?).ok()?;
        let string = |off: usize| -> Option<String> {
            let rest = data.get(off..)?;
            let end = rest.iter().position(|b| *b == 0)?;
            Some(String::from_utf8_lossy(&rest[..end]).into_owned())
        };
        let array = |off: usize| -> Option<Vec<String>> {
            let mut out = Vec::new();
            let mut at = off;
            for _ in 0..count.min(MAX_ARRAY) {
                let s = string(at)?;
                at += s.len() + 1;
                out.push(s);
            }
            Some(out)
        };
        // String (6), I18N string (9) and string array (8) entries.
        match tag {
            TAG_NAME if ty == 6 => {
                h.name = string(off)?;
                seen_name = true;
            }
            TAG_VERSION if ty == 6 => h.version = string(off)?,
            TAG_RELEASE if ty == 6 => h.release = string(off)?,
            TAG_ARCH if ty == 6 => h.arch = string(off)?,
            TAG_SOURCERPM if ty == 6 => h.source_rpm = string(off)?,
            TAG_LICENSE if ty == 6 || ty == 9 => h.license = string(off)?,
            TAG_EPOCH if ty == 4 && count >= 1 => h.epoch = be32(data, off),
            TAG_PROVIDENAME if ty == 8 => h.provides = array(off)?,
            TAG_REQUIRENAME if ty == 8 => h.requires = array(off)?,
            _ => {}
        }
    }
    seen_name.then_some(h)
}

/// `bash-5.1.8-6.el9.src.rpm` into (`bash`, `5.1.8-6.el9`).
pub(crate) fn split_source_rpm(s: &str) -> Option<(&str, &str)> {
    let stem = s
        .strip_suffix(".src.rpm")
        .or_else(|| s.strip_suffix(".nosrc.rpm"))?;
    let (rest, release) = stem.rsplit_once('-')?;
    let (name, version) = rest.rsplit_once('-')?;
    (!name.is_empty() && !version.is_empty() && !release.is_empty())
        .then(|| (name, &stem[name.len() + 1..]))
}

/// Adds the packages of the headers to a builder.
fn add_headers(headers: Vec<Header>, ctx: &ParseCtx<'_>, b: &mut Builder, bad: usize) {
    let distro = distro_for(ctx, b);
    let mut provides: HashMap<String, String> = HashMap::new();
    let mut wants: Vec<(String, Vec<Vec<String>>)> = Vec::new();
    let mut skipped = bad;
    for h in headers {
        // The imported signing keys are rpm database entries, not software.
        if h.name == "gpg-pubkey" {
            continue;
        }
        if h.name.is_empty() || h.version.is_empty() {
            skipped += 1;
            continue;
        }
        let mut version = h.version.clone();
        if !h.release.is_empty() {
            version = format!("{version}-{}", h.release);
        }
        if let Some(e) = h.epoch.filter(|e| *e != 0) {
            version = format!("{e}:{version}");
        }
        let upstream = split_source_rpm(&h.source_rpm)
            .map(|(n, v)| format!("{n} ({v})"))
            .unwrap_or_default();
        let mut p = RawPkg::new(ECO, &h.name, &version, Relationship::Unknown)
            .qualifier("arch", &h.arch)
            .qualifier("upstream", &upstream);
        if let Some(d) = &distro {
            p = p.qualifier("distro", d);
        }
        if !h.license.is_empty() {
            p = p.licenses(vec![h.license.clone()]);
        }
        p.id = format!("{}.{}@{version}", h.name, h.arch);
        let id = p.id.clone();
        b.add(p);
        provide(&mut provides, &h.name, &id);
        for n in &h.provides {
            provide(&mut provides, n, &id);
        }
        // `rpmlib(...)` and file paths name no package.
        let groups: Vec<Vec<String>> = h
            .requires
            .iter()
            .filter(|r| !r.starts_with("rpmlib(") && !r.starts_with('/'))
            .map(|r| vec![r.clone()])
            .collect();
        if !groups.is_empty() {
            wants.push((id, groups));
        }
    }
    warn_skipped(b, "rpm", skipped);
    link(b, &provides, &wants);
}

/// A warning when a write-ahead log sits next to the database: rows that
/// were not yet checkpointed into the main file are not read.
pub(crate) fn warn_wal(ctx: &ParseCtx<'_>, db: &Db<'_>, b: &mut Builder) {
    let Some(root) = ctx.root else { return };
    if !db.wal {
        return;
    }
    let wal = root.join(format!("{}-wal", ctx.path));
    if std::fs::metadata(&wal).is_ok_and(|m| m.is_file() && m.len() > 0) {
        b.warn("a write-ahead log (-wal) sits next to this database and is not read; packages changed after the last checkpoint may be missing");
    }
}

pub fn parse_sqlite(content: &[u8], ctx: &ParseCtx<'_>) -> Builder {
    let mut b = Builder::new();
    let db = match Db::open(content) {
        Ok(d) => d,
        Err(e) => {
            b.fail(format!("rpm database: {e}"));
            return b;
        }
    };
    let table = match db.table("Packages") {
        Ok(t) => t,
        Err(e) => {
            b.fail(format!("rpm database: {e}"));
            return b;
        }
    };
    let Some(col) = table.col("blob") else {
        b.fail("rpm database: Packages has no blob column");
        return b;
    };
    warn_wal(ctx, &db, &mut b);
    let mut headers = Vec::new();
    let mut bad = 0usize;
    if let Err(e) = db.rows(&table, MAX_PACKAGES, &mut |_, row| {
        match row.get(col).and_then(|v| v.blob()).and_then(parse_header) {
            Some(h) => headers.push(h),
            None => bad += 1,
        }
        true
    }) {
        b.fail(format!("rpm database: {e}"));
    }
    add_headers(headers, ctx, &mut b, bad);
    b
}

// --- Berkeley DB hash file -------------------------------------------------

/// Page types of a Berkeley DB hash database (4.x and 5.x).
const P_OVERFLOW: u8 = 7;
const P_HASHMETA: u8 = 8;
const P_HASH_UNSORTED: u8 = 2;
const P_HASH: u8 = 13;
const BDB_HASH_MAGIC: u32 = 0x0006_1561;
const BDB_BTREE_MAGIC: u32 = 0x0005_3162;
const BDB_PAGE_HEADER: usize = 26;
const H_KEYDATA: u8 = 1;
const H_OFFPAGE: u8 = 3;
/// Largest record the Berkeley DB reader assembles.
const MAX_RECORD: usize = 16 * 1024 * 1024;

#[derive(Debug)]
struct Bdb<'a> {
    d: &'a [u8],
    page: usize,
    be: bool,
}

impl<'a> Bdb<'a> {
    fn u16(&self, at: usize) -> Option<usize> {
        let b: [u8; 2] = self.d.get(at..at + 2)?.try_into().ok()?;
        Some(usize::from(if self.be {
            u16::from_be_bytes(b)
        } else {
            u16::from_le_bytes(b)
        }))
    }
    fn u32(&self, at: usize) -> Option<u32> {
        let b: [u8; 4] = self.d.get(at..at + 4)?.try_into().ok()?;
        Some(if self.be {
            u32::from_be_bytes(b)
        } else {
            u32::from_le_bytes(b)
        })
    }
    fn page_at(&self, n: u32) -> Option<&'a [u8]> {
        let start = usize::try_from(n).ok()?.checked_mul(self.page)?;
        self.d.get(start..start.checked_add(self.page)?)
    }
}

fn open_bdb(d: &[u8]) -> Result<Bdb<'_>, String> {
    let raw: [u8; 4] = d
        .get(12..16)
        .and_then(|s| s.try_into().ok())
        .ok_or("too short for a Berkeley DB file")?;
    let be = match (u32::from_le_bytes(raw), u32::from_be_bytes(raw)) {
        (BDB_HASH_MAGIC, _) => false,
        (_, BDB_HASH_MAGIC) => true,
        (BDB_BTREE_MAGIC, _) | (_, BDB_BTREE_MAGIC) => {
            return Err("Berkeley DB btree files are not supported".to_owned());
        }
        _ => return Err("not a Berkeley DB hash file".to_owned()),
    };
    let mut db = Bdb { d, page: 0, be };
    let page = usize::try_from(db.u32(20).ok_or("short header")?).map_err(|_| "bad page size")?;
    if !(512..=65536).contains(&page) || !page.is_power_of_two() {
        return Err("invalid Berkeley DB page size".to_owned());
    }
    if d.get(24) != Some(&0) {
        return Err("encrypted Berkeley DB files are not supported".to_owned());
    }
    if d.get(25) != Some(&P_HASHMETA) {
        return Err("Berkeley DB file has no hash meta page".to_owned());
    }
    db.page = page;
    Ok(db)
}

/// The data items of all hash pages, in page order.
fn bdb_records(d: &[u8], max: usize) -> Result<(Vec<Vec<u8>>, usize), String> {
    let db = open_bdb(d)?;
    let pages = d.len() / db.page;
    let mut out = Vec::new();
    let mut bad = 0usize;
    for n in 1..pages {
        let n32 = u32::try_from(n).map_err(|_| "too many pages")?;
        let Some(page) = db.page_at(n32) else { break };
        let kind = page[25];
        if kind != P_HASH && kind != P_HASH_UNSORTED {
            continue;
        }
        let entries = db.u16(n * db.page + 20).unwrap_or(0);
        let base = n * db.page;
        let mut offs: Vec<usize> = Vec::new();
        for i in 0..entries {
            match db.u16(base + BDB_PAGE_HEADER + 2 * i) {
                Some(o) if o < db.page && o >= BDB_PAGE_HEADER + 2 * entries => offs.push(o),
                _ => {
                    offs.clear();
                    break;
                }
            }
        }
        if offs.len() != entries || entries % 2 != 0 {
            bad += 1;
            continue;
        }
        let mut sorted = offs.clone();
        sorted.sort_unstable();
        // Items alternate key, data.
        for pair in offs.chunks(2) {
            let off = pair[1];
            let end = sorted.iter().copied().find(|s| *s > off).unwrap_or(db.page);
            match page[off] {
                H_KEYDATA => out.push(page[off + 1..end].to_vec()),
                H_OFFPAGE => {
                    let Some(first) = db.u32(base + off + 4) else {
                        bad += 1;
                        continue;
                    };
                    let tlen = db.u32(base + off + 8).map_or(0, |v| v as usize);
                    if tlen > MAX_RECORD {
                        bad += 1;
                        continue;
                    }
                    match bdb_overflow(&db, first, tlen) {
                        Some(r) => out.push(r),
                        None => bad += 1,
                    }
                }
                _ => {}
            }
            if out.len() >= max {
                return Ok((out, bad));
            }
        }
    }
    Ok((out, bad))
}

fn bdb_overflow(db: &Bdb<'_>, first: u32, tlen: usize) -> Option<Vec<u8>> {
    let mut out = Vec::with_capacity(tlen);
    let mut next = first;
    let mut hops = 0usize;
    while out.len() < tlen {
        hops += 1;
        if next == 0 || hops > tlen / 256 + 4 {
            return None;
        }
        let page = db.page_at(next)?;
        if page[25] != P_OVERFLOW {
            return None;
        }
        let base = usize::try_from(next).ok()? * db.page;
        let used = db.u16(base + 22)?;
        let take = used.min(tlen - out.len());
        out.extend_from_slice(page.get(BDB_PAGE_HEADER..BDB_PAGE_HEADER + take)?);
        next = db.u32(base + 16)?;
    }
    Some(out)
}

pub fn parse_bdb(content: &[u8], ctx: &ParseCtx<'_>) -> Builder {
    let mut b = Builder::new();
    match bdb_records(content, MAX_PACKAGES) {
        Ok((records, bad)) => {
            // The database also keeps a 4-byte counter record; it is not a header.
            let headers: Vec<Header> = records
                .iter()
                .filter(|r| r.len() > 8)
                .filter_map(|r| parse_header(r))
                .collect();
            let bad = bad + records.iter().filter(|r| r.len() > 8).count() - headers.len();
            add_headers(headers, ctx, &mut b, bad);
        }
        Err(e) => b.fail(format!("rpm database: {e}")),
    }
    b
}

// --- NDB -------------------------------------------------------------------

const NDB_MAGIC: &[u8; 4] = b"RpmP";
const NDB_SLOT_MAGIC: &[u8; 4] = b"Slot";
const NDB_BLOB_MAGIC: &[u8; 4] = b"BlbS";
const NDB_BLOCK: usize = 16;

fn le32(b: &[u8], at: usize) -> Option<usize> {
    usize::try_from(u32::from_le_bytes(b.get(at..at + 4)?.try_into().ok()?)).ok()
}

/// Header blobs of an NDB `Packages.db`: a 32-byte header, slots of 16 bytes
/// (magic, package index, block offset, block count) and blobs in 16-byte
/// blocks, each with a 16-byte head (magic, index, generation, length).
fn ndb_records(d: &[u8], max: usize) -> Result<(Vec<&[u8]>, usize), String> {
    if d.get(..4) != Some(NDB_MAGIC) {
        return Err("not an rpm NDB database".to_owned());
    }
    if le32(d, 4) != Some(0) {
        return Err("unsupported rpm NDB version".to_owned());
    }
    let slot_pages = le32(d, 12).ok_or("short header")?;
    let slots_end = slot_pages.saturating_mul(4096).min(d.len());
    let mut out = Vec::new();
    let mut bad = 0usize;
    let mut at = 32;
    while at + 16 <= slots_end && out.len() < max {
        if d.get(at..at + 4) != Some(NDB_SLOT_MAGIC) {
            break;
        }
        let (idx, blkoff) = (le32(d, at + 4), le32(d, at + 8));
        at += 16;
        let (Some(idx), Some(blkoff)) = (idx, blkoff) else {
            break;
        };
        if idx == 0 || blkoff == 0 {
            continue;
        }
        let start = blkoff.saturating_mul(NDB_BLOCK);
        let blob = (|| {
            if d.get(start..start + 4)? != NDB_BLOB_MAGIC || le32(d, start + 4)? != idx {
                return None;
            }
            let len = le32(d, start + 12)?;
            d.get(start + NDB_BLOCK..start.checked_add(NDB_BLOCK)?.checked_add(len)?)
        })();
        match blob {
            Some(b) => out.push(b),
            None => bad += 1,
        }
    }
    Ok((out, bad))
}

pub fn parse_ndb(content: &[u8], ctx: &ParseCtx<'_>) -> Builder {
    let mut b = Builder::new();
    match ndb_records(content, MAX_PACKAGES) {
        Ok((records, bad)) => {
            let total = records.len();
            let headers: Vec<Header> = records.into_iter().filter_map(parse_header).collect();
            let bad = bad + total - headers.len();
            add_headers(headers, ctx, &mut b, bad);
        }
        Err(e) => b.fail(format!("rpm database: {e}")),
    }
    b
}

#[cfg(test)]
pub(crate) mod testutil {
    //! Writers for header blobs and the three database files, used by the
    //! tests here and in `tests/os.rs` is not possible (private), so the
    //! integration fixtures are built by the same layout by hand.
    pub fn header(entries: &[(u32, u32, &[u8], u32)]) -> Vec<u8> {
        // (tag, type, data, count)
        let mut data = Vec::new();
        let mut index = Vec::new();
        for (tag, ty, bytes, count) in entries {
            index.extend_from_slice(&tag.to_be_bytes());
            index.extend_from_slice(&ty.to_be_bytes());
            index.extend_from_slice(&u32::try_from(data.len()).unwrap().to_be_bytes());
            index.extend_from_slice(&count.to_be_bytes());
            data.extend_from_slice(bytes);
        }
        let mut out = Vec::new();
        out.extend_from_slice(&u32::try_from(entries.len()).unwrap().to_be_bytes());
        out.extend_from_slice(&u32::try_from(data.len()).unwrap().to_be_bytes());
        out.extend_from_slice(&index);
        out.extend_from_slice(&data);
        out
    }

    pub fn simple(name: &str, version: &str, release: &str, arch: &str, srpm: &str) -> Vec<u8> {
        let s = |v: &str| {
            let mut b = v.as_bytes().to_vec();
            b.push(0);
            b
        };
        header(&[
            (1000, 6, &s(name), 1),
            (1001, 6, &s(version), 1),
            (1002, 6, &s(release), 1),
            (1022, 6, &s(arch), 1),
            (1044, 6, &s(srpm), 1),
        ])
    }
}

#[cfg(test)]
mod tests {
    use super::testutil::*;
    use super::*;

    #[test]
    fn header_fields() {
        let h = parse_header(&simple(
            "bash",
            "5.1.8",
            "6.el9",
            "x86_64",
            "bash-5.1.8-6.el9.src.rpm",
        ))
        .unwrap();
        assert_eq!(h.name, "bash");
        assert_eq!(h.release, "6.el9");
        assert_eq!(h.source_rpm, "bash-5.1.8-6.el9.src.rpm");
    }

    #[test]
    fn hostile_headers_are_rejected() {
        assert!(parse_header(&[]).is_none());
        assert!(parse_header(&[0xff; 64]).is_none());
        // Claims 65536 entries in a 16-byte blob.
        let mut b = vec![0, 1, 0, 0, 0, 0, 0, 0];
        b.extend_from_slice(&[0; 8]);
        assert!(parse_header(&b).is_none());
        // A string offset past the data.
        let mut h = simple("a", "1", "1", "noarch", "");
        let n = h.len();
        h.truncate(n - 3);
        let _ = parse_header(&h);
    }

    #[test]
    fn source_rpm_names() {
        assert_eq!(
            split_source_rpm("bash-5.1.8-6.el9.src.rpm"),
            Some(("bash", "5.1.8-6.el9"))
        );
        assert_eq!(
            split_source_rpm("perl-Foo-Bar-1.2-3.fc39.src.rpm"),
            Some(("perl-Foo-Bar", "1.2-3.fc39"))
        );
        assert_eq!(split_source_rpm("(none)"), None);
        assert_eq!(split_source_rpm("x.src.rpm"), None);
    }

    #[test]
    fn ndb_round_trip() {
        let blob = simple("curl", "8.0", "1", "x86_64", "curl-8.0-1.src.rpm");
        let mut d = vec![0u8; 4096];
        d[..4].copy_from_slice(b"RpmP");
        d[12..16].copy_from_slice(&1u32.to_le_bytes());
        d[32..36].copy_from_slice(b"Slot");
        d[36..40].copy_from_slice(&1u32.to_le_bytes());
        d[40..44].copy_from_slice(&256u32.to_le_bytes());
        d.resize(256 * 16, 0);
        let mut blk = Vec::new();
        blk.extend_from_slice(b"BlbS");
        blk.extend_from_slice(&1u32.to_le_bytes());
        blk.extend_from_slice(&0u32.to_le_bytes());
        blk.extend_from_slice(&u32::try_from(blob.len()).unwrap().to_le_bytes());
        blk.extend_from_slice(&blob);
        d.extend_from_slice(&blk);
        let (recs, bad) = ndb_records(&d, 10).unwrap();
        assert_eq!((recs.len(), bad), (1, 0));
        assert_eq!(parse_header(recs[0]).unwrap().name, "curl");
        // A slot that points past the end is counted, not followed.
        let mut cut = d.clone();
        cut.truncate(256 * 16 + 20);
        let (recs, bad) = ndb_records(&cut, 10).unwrap();
        assert_eq!((recs.len(), bad), (0, 1));
    }

    #[test]
    fn bdb_rejects_other_files() {
        assert!(open_bdb(&[0u8; 100]).is_err());
        let mut d = vec![0u8; 4096];
        d[12..16].copy_from_slice(&BDB_BTREE_MAGIC.to_le_bytes());
        assert!(open_bdb(&d).unwrap_err().contains("btree"));
    }
}
