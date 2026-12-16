//! Build-information readers for Go binaries and Rust binaries built with
//! `cargo auditable` (Req 11.3, 11.4).
//!
//! The readers work on the bytes the Walker already read (at most the file
//! size limit). Every declared length is checked against the data and
//! against a fixed cap before anything is copied or inflated. A binary with
//! no build information gives no result and no warning.
use std::borrow::Cow;

use bellu_scan_finding::Relationship;
use miniz_oxide::inflate::decompress_to_vec_zlib_with_limit;
use serde_json::Value;

use crate::model::{Builder, ParseCtx, RawPkg};

const GO_MAGIC: &[u8] = b"\xff Go buildinf:";
/// Largest version or module-info string accepted from Go build info.
const MAX_GO_STRING: u64 = 16 * 1024 * 1024;
/// Largest section-name table accepted after decompression.
const MAX_SHSTR: u64 = 1024 * 1024;
/// Largest audit-data JSON accepted after decompression.
const MAX_AUDIT: usize = 8 * 1024 * 1024;
/// Most ELF section headers examined.
const MAX_SECTIONS: usize = 10_000;
const SHF_COMPRESSED: u64 = 0x800;

fn varint(d: &[u8], mut pos: usize) -> Option<(u64, usize)> {
    let mut v: u64 = 0;
    for shift in (0..70).step_by(7) {
        let byte = *d.get(pos)?;
        pos += 1;
        v |= u64::from(byte & 0x7f).checked_shl(shift)?;
        if byte & 0x80 == 0 {
            return Some((v, pos));
        }
    }
    None
}

fn go_string(d: &[u8], pos: usize) -> Result<(&[u8], usize), String> {
    let (len, p) = varint(d, pos).ok_or("truncated Go build info")?;
    if len > MAX_GO_STRING {
        return Err(format!(
            "Go build info declares a {len} byte string, over the limit"
        ));
    }
    let len = usize::try_from(len).map_err(|_| "bad Go build info length")?;
    let end = p.checked_add(len).ok_or("bad Go build info length")?;
    let s = d
        .get(p..end)
        .ok_or("Go build info string runs past the end of the file")?;
    Ok((s, end))
}

/// Go build info (Go 1.18 and later, inline format) from any executable
/// format. Multi-architecture files may hold several records.
pub fn parse_go_binary(content: &[u8], _ctx: &ParseCtx<'_>) -> Builder {
    let mut b = Builder::new();
    let mut off = 0;
    while off + 32 <= content.len() {
        if content[off] == 0xff && content[off..].starts_with(GO_MAGIC) {
            let flags = content[off + 15];
            if flags & 2 != 0 {
                match read_go_record(content, off + 32, &mut b) {
                    Ok(()) => {}
                    Err(e) => b.warn(e),
                }
            }
        }
        off += 16;
    }
    b
}

fn read_go_record(d: &[u8], pos: usize, b: &mut Builder) -> Result<(), String> {
    let (_version, p) = go_string(d, pos)?;
    let (mod_info, _) = go_string(d, p)?;
    // The module info is framed by a 16-byte marker on each side.
    let info = if mod_info.len() >= 32 {
        &mod_info[16..mod_info.len() - 16]
    } else {
        return Ok(());
    };
    let text = String::from_utf8_lossy(info);
    let mut deps: Vec<(String, String)> = Vec::new();
    for line in text.lines() {
        let f: Vec<&str> = line.split('\t').collect();
        match f.as_slice() {
            ["dep", path, version, ..] => deps.push(((*path).to_owned(), (*version).to_owned())),
            ["=>", path, version, ..] if !version.is_empty() => {
                if let Some(last) = deps.last_mut() {
                    *last = ((*path).to_owned(), (*version).to_owned());
                }
            }
            _ => {}
        }
    }
    for (p, v) in deps {
        if !p.is_empty() && !v.is_empty() {
            b.add(RawPkg::new("golang", &p, &v, Relationship::Unknown));
        }
    }
    Ok(())
}

struct Elf<'a> {
    d: &'a [u8],
    is64: bool,
    le: bool,
}

impl Elf<'_> {
    fn u16(&self, off: usize) -> Option<u64> {
        let x: [u8; 2] = self.d.get(off..off + 2)?.try_into().ok()?;
        Some(u64::from(if self.le {
            u16::from_le_bytes(x)
        } else {
            u16::from_be_bytes(x)
        }))
    }

    fn u32(&self, off: usize) -> Option<u64> {
        let x: [u8; 4] = self.d.get(off..off + 4)?.try_into().ok()?;
        Some(u64::from(if self.le {
            u32::from_le_bytes(x)
        } else {
            u32::from_be_bytes(x)
        }))
    }

    fn u64(&self, off: usize) -> Option<u64> {
        let x: [u8; 8] = self.d.get(off..off + 8)?.try_into().ok()?;
        Some(if self.le {
            u64::from_le_bytes(x)
        } else {
            u64::from_be_bytes(x)
        })
    }
}

/// The content of the ELF section called `want`, or `None`. Warnings go to
/// `b`.
fn elf_section<'a>(d: &'a [u8], want: &str, b: &mut Builder) -> Option<&'a [u8]> {
    if d.get(..4)? != b"\x7fELF" {
        return None;
    }
    let e = Elf {
        d,
        is64: *d.get(4)? == 2,
        le: *d.get(5)? != 2,
    };
    let (shoff, shentsize, shnum, shstrndx) = if e.is64 {
        (e.u64(0x28)?, e.u16(0x3a)?, e.u16(0x3c)?, e.u16(0x3e)?)
    } else {
        (e.u32(0x20)?, e.u16(0x2e)?, e.u16(0x30)?, e.u16(0x32)?)
    };
    let min = if e.is64 { 64 } else { 40 };
    if shnum == 0 || shentsize < min || usize::try_from(shnum).ok()? > MAX_SECTIONS {
        return None;
    }
    let shoff = usize::try_from(shoff).ok()?;
    let shentsize = usize::try_from(shentsize).ok()?;
    let header = |i: usize| -> Option<(u64, u64, u64, u64)> {
        // (name, flags, offset, size)
        let base = shoff.checked_add(i.checked_mul(shentsize)?)?;
        if e.is64 {
            Some((
                e.u32(base)?,
                e.u64(base + 8)?,
                e.u64(base + 24)?,
                e.u64(base + 32)?,
            ))
        } else {
            Some((
                e.u32(base)?,
                e.u32(base + 8)?,
                e.u32(base + 16)?,
                e.u32(base + 20)?,
            ))
        }
    };
    let slice = |off: u64, size: u64| -> Option<&'a [u8]> {
        let start = usize::try_from(off).ok()?;
        let end = start.checked_add(usize::try_from(size).ok()?)?;
        d.get(start..end)
    };
    let (_, str_flags, str_off, str_size) = header(usize::try_from(shstrndx).ok()?)?;
    let raw = slice(str_off, str_size)?;
    let names: Cow<'_, [u8]> = if str_flags & SHF_COMPRESSED != 0 {
        // Elf_Chdr: type, (reserved), declared size, alignment.
        let (ty, declared, skip) = if e.is64 {
            (e.u32(str_off as usize)?, e.u64(str_off as usize + 8)?, 24)
        } else {
            (e.u32(str_off as usize)?, e.u32(str_off as usize + 4)?, 12)
        };
        if ty != 1 || declared > MAX_SHSTR {
            b.warn(format!(
                "ELF section-name table declares {declared} bytes when inflated, over the {MAX_SHSTR} byte limit; binary skipped"
            ));
            return None;
        }
        let body = raw.get(skip..)?;
        match decompress_to_vec_zlib_with_limit(body, usize::try_from(MAX_SHSTR).ok()?) {
            Ok(v) => Cow::Owned(v),
            Err(_) => {
                b.warn("ELF section-name table does not inflate within the limit; binary skipped");
                return None;
            }
        }
    } else {
        Cow::Borrowed(raw)
    };
    for i in 0..usize::try_from(shnum).ok()? {
        let (name_off, _, off, size) = header(i)?;
        let tail = names.get(usize::try_from(name_off).ok()?..)?;
        let end = tail.iter().position(|c| *c == 0).unwrap_or(tail.len());
        if &tail[..end] == want.as_bytes() {
            return slice(off, size);
        }
    }
    None
}

/// Rust binary with `cargo auditable` data in the `.dep-v0` ELF section.
pub fn parse_rust_binary(content: &[u8], _ctx: &ParseCtx<'_>) -> Builder {
    let mut b = Builder::new();
    let Some(section) = elf_section(content, ".dep-v0", &mut b) else {
        return b;
    };
    let json = match decompress_to_vec_zlib_with_limit(section, MAX_AUDIT) {
        Ok(j) => j,
        Err(_) => {
            b.warn("Rust audit data does not inflate within the limit");
            return b;
        }
    };
    let v: Value = match serde_json::from_slice(&json) {
        Ok(v) => v,
        Err(e) => {
            b.fail(format!("Rust audit data: {e}"));
            return b;
        }
    };
    let Some(list) = v.get("packages").and_then(Value::as_array) else {
        return b;
    };
    let mut ids: Vec<Option<String>> = Vec::with_capacity(list.len());
    let mut root: Option<usize> = None;
    for (i, p) in list.iter().enumerate() {
        let is_root = p.get("root").and_then(Value::as_bool).unwrap_or(false);
        let local = p.get("source").and_then(Value::as_str) == Some("local");
        let (Some(name), Some(version)) = (
            p.get("name").and_then(Value::as_str),
            p.get("version").and_then(Value::as_str),
        ) else {
            ids.push(None);
            continue;
        };
        if is_root {
            root = Some(i);
        }
        if is_root || local {
            ids.push(None);
            continue;
        }
        let pkg = RawPkg::new("cargo", name, version, Relationship::Transitive);
        ids.push(Some(pkg.id.clone()));
        b.add(pkg);
    }
    let idx = |x: &Value| x.as_u64().and_then(|n| usize::try_from(n).ok());
    for (i, p) in list.iter().enumerate() {
        let Some(deps) = p.get("dependencies").and_then(Value::as_array) else {
            continue;
        };
        for t in deps.iter().filter_map(idx) {
            let Some(Some(to)) = ids.get(t) else { continue };
            match ids.get(i) {
                Some(Some(from)) => b.edge(from, to),
                _ if Some(i) == root => {
                    if let Some(p) = b.get_mut(to) {
                        p.rel = Relationship::Direct;
                    }
                }
                _ => {}
            }
        }
    }
    if root.is_none() {
        let all: Vec<String> = b.ids().to_vec();
        for id in all {
            if let Some(p) = b.get_mut(&id) {
                p.rel = Relationship::Unknown;
            }
        }
    }
    b
}
