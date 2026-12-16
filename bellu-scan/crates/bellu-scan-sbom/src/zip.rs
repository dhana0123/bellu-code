//! A minimal bounded ZIP reader for JAR, WAR, EAR and wheel files.
//!
//! Only the central directory is trusted for names and sizes, and every
//! declared size is checked against a limit before anything is allocated.
//! Nothing is extracted to disk. ZIP64 is not supported.
use miniz_oxide::inflate::decompress_to_vec_with_limit;

/// Most central-directory entries read from one archive.
pub const MAX_ENTRIES: usize = 100_000;

#[derive(Debug, Clone)]
pub struct Entry {
    pub name: String,
    method: u16,
    csize: u64,
    usize: u64,
    local_off: u64,
}

pub struct Zip<'a> {
    data: &'a [u8],
    entries: Vec<Entry>,
}

fn u16_at(d: &[u8], off: usize) -> Option<u16> {
    Some(u16::from_le_bytes(d.get(off..off + 2)?.try_into().ok()?))
}

fn u32_at(d: &[u8], off: usize) -> Option<u32> {
    Some(u32::from_le_bytes(d.get(off..off + 4)?.try_into().ok()?))
}

/// True when the entry name cannot escape a directory it is joined to.
pub fn safe_name(name: &str) -> bool {
    !name.is_empty()
        && !name.starts_with('/')
        && !name.contains('\\')
        && !name.contains('\0')
        && !name.split('/').any(|s| s == "..")
}

impl<'a> Zip<'a> {
    pub fn new(data: &'a [u8]) -> Result<Zip<'a>, String> {
        if data.len() < 22 {
            return Err("not a zip archive".into());
        }
        let search_from = data.len().saturating_sub(22 + 65_535);
        let eocd = (search_from..=data.len() - 22)
            .rev()
            .find(|&p| u32_at(data, p) == Some(0x0605_4b50))
            .ok_or("zip end-of-central-directory record not found")?;
        let total = usize::from(u16_at(data, eocd + 10).ok_or("truncated zip")?);
        let cd_off = u32_at(data, eocd + 16).ok_or("truncated zip")?;
        if total == 0xFFFF || cd_off == 0xFFFF_FFFF {
            return Err("zip64 archives are not supported".into());
        }
        if total > MAX_ENTRIES {
            return Err("zip has too many entries".into());
        }
        let mut entries = Vec::with_capacity(total.min(1024));
        let mut p = usize::try_from(cd_off).map_err(|_| "bad zip offset")?;
        for _ in 0..total {
            if u32_at(data, p) != Some(0x0201_4b50) {
                return Err("corrupt zip central directory".into());
            }
            let method = u16_at(data, p + 10).ok_or("truncated zip")?;
            let csize = u32_at(data, p + 20).ok_or("truncated zip")?;
            let usize_ = u32_at(data, p + 24).ok_or("truncated zip")?;
            let nlen = usize::from(u16_at(data, p + 28).ok_or("truncated zip")?);
            let elen = usize::from(u16_at(data, p + 30).ok_or("truncated zip")?);
            let clen = usize::from(u16_at(data, p + 32).ok_or("truncated zip")?);
            let local_off = u32_at(data, p + 42).ok_or("truncated zip")?;
            let name = data.get(p + 46..p + 46 + nlen).ok_or("truncated zip")?;
            entries.push(Entry {
                name: String::from_utf8_lossy(name).into_owned(),
                method,
                csize: u64::from(csize),
                usize: u64::from(usize_),
                local_off: u64::from(local_off),
            });
            p += 46 + nlen + elen + clen;
        }
        Ok(Zip { data, entries })
    }

    pub fn entries(&self) -> &[Entry] {
        &self.entries
    }

    /// Reads one entry. Fails when the declared size exceeds `limit`, when
    /// the data lies outside the archive, or when the actual size differs
    /// from the declared one.
    pub fn read(&self, e: &Entry, limit: u64) -> Result<Vec<u8>, String> {
        if e.usize > limit {
            return Err(format!(
                "entry {:?} declares {} bytes, over the {limit} byte limit",
                e.name, e.usize
            ));
        }
        let lo = usize::try_from(e.local_off).map_err(|_| "bad zip offset")?;
        if u32_at(self.data, lo) != Some(0x0403_4b50) {
            return Err(format!("entry {:?} has no local header", e.name));
        }
        let nlen = usize::from(u16_at(self.data, lo + 26).ok_or("truncated zip")?);
        let elen = usize::from(u16_at(self.data, lo + 28).ok_or("truncated zip")?);
        let start = lo + 30 + nlen + elen;
        let end = start
            .checked_add(usize::try_from(e.csize).map_err(|_| "bad zip size")?)
            .ok_or("bad zip size")?;
        let raw = self
            .data
            .get(start..end)
            .ok_or_else(|| format!("entry {:?} data is outside the archive", e.name))?;
        let out = match e.method {
            0 => raw.to_vec(),
            8 => decompress_to_vec_with_limit(raw, usize::try_from(limit).unwrap_or(usize::MAX))
                .map_err(|_| format!("entry {:?} does not inflate within the limit", e.name))?,
            m => return Err(format!("entry {:?} uses unsupported method {m}", e.name)),
        };
        if out.len() as u64 != e.usize {
            return Err(format!(
                "entry {:?} declares {} bytes but holds {}",
                e.name,
                e.usize,
                out.len()
            ));
        }
        Ok(out)
    }
}
