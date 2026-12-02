//! Reading inside zip, tar and gzip files, and printable strings of binary
//! files (Requirement 8.14).
//!
//! Everything happens in memory. Nothing is written to disk, no entry name
//! is ever joined to a real path, and no entry content is executed, so path
//! traversal can at most produce a skipped entry and a warning. The readers
//! are our own small parsers over `miniz_oxide`'s inflate: they take only
//! what Requirement 8.14 names (zip with stored/deflate entries, ustar/GNU
//! tar, gzip) and fail closed on everything else.
//!
//! Bounds ([`ArchiveLimits`]): nesting depth, entries per scanned file, total
//! expanded bytes per scanned file, and bytes per entry. Inflate runs with an
//! output cap, so a zip bomb allocates at most the remaining budget.
//! Reference: see the study note `~/scanner-ref/notes/secrets.md` (depth, size
//! and time caps per archive in the reference scanners).

use miniz_oxide::inflate::decompress_to_vec_with_limit;

/// Warning: an archive or entry was not read in full; the message says why.
pub const WARN_ARCHIVE_LIMIT: &str = "archive_limit_reached";
/// Warning: an archive is damaged, encrypted or uses an unsupported format.
pub const WARN_ARCHIVE_UNREADABLE: &str = "archive_unreadable";
/// Warning: an entry name was absolute or had a `..` segment and was skipped.
pub const WARN_ARCHIVE_UNSAFE_PATH: &str = "archive_unsafe_path";

/// Limits for one scanned file and everything nested in it.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct ArchiveLimits {
    /// Archive levels that are opened: the file itself is level 1.
    pub max_depth: u32,
    /// Entries visited, all levels together.
    pub max_entries: usize,
    /// Bytes produced by decompression and extraction, all levels together.
    pub max_total: u64,
    /// Bytes of one entry.
    pub max_entry: u64,
}

impl Default for ArchiveLimits {
    fn default() -> Self {
        ArchiveLimits {
            max_depth: 3,
            max_entries: 1_000,
            max_total: 64 * 1024 * 1024,
            max_entry: 16 * 1024 * 1024,
        }
    }
}

/// Container formats that are opened.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum ArchiveKind {
    Zip,
    Gzip,
    Tar,
}

/// Recognizes a format by magic bytes: `PK\x03\x04` (or an empty zip's
/// `PK\x05\x06`), `1f 8b`, and `ustar` at offset 257.
pub fn sniff(data: &[u8]) -> Option<ArchiveKind> {
    if data.starts_with(b"PK\x03\x04") || data.starts_with(b"PK\x05\x06") {
        Some(ArchiveKind::Zip)
    } else if data.starts_with(&[0x1f, 0x8b]) {
        Some(ArchiveKind::Gzip)
    } else if data.len() >= 512 && &data[257..262] == b"ustar" {
        Some(ArchiveKind::Tar)
    } else {
        None
    }
}

/// A problem found while reading; the engine turns it into a Warning.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ArchiveNote {
    pub code: &'static str,
    pub message: String,
}

/// Running counters for one scanned file.
#[derive(Debug, Default)]
pub struct ArchiveState {
    entries: usize,
    total: u64,
    pub notes: Vec<ArchiveNote>,
    /// A limit warning was already recorded (one per file is enough).
    limit_noted: bool,
}

impl ArchiveState {
    fn note(&mut self, code: &'static str, message: String) {
        if code == WARN_ARCHIVE_LIMIT {
            if self.limit_noted {
                return;
            }
            self.limit_noted = true;
        }
        if self.notes.len() < 20 {
            self.notes.push(ArchiveNote { code, message });
        }
    }
}

/// Opens `data` (an archive of kind `kind`, found at `label`, nested `depth`
/// levels deep, 1 for a file on disk) and calls `visit(entry_label, bytes)`
/// for every leaf entry. A nested archive is opened in place and is not a
/// leaf. Entry labels are `outer!/inner/path`, always `/`-separated and free
/// of `.`/`..` segments.
pub fn walk(
    kind: ArchiveKind,
    data: &[u8],
    label: &str,
    depth: u32,
    limits: &ArchiveLimits,
    state: &mut ArchiveState,
    visit: &mut dyn FnMut(&str, &[u8]),
) {
    if depth > limits.max_depth {
        state.note(
            WARN_ARCHIVE_LIMIT,
            format!(
                "`{label}` is nested more than {} archive levels deep and was not opened",
                limits.max_depth
            ),
        );
        return;
    }
    let mut leaf = |name: &str, bytes: Vec<u8>, state: &mut ArchiveState| {
        if state.entries >= limits.max_entries {
            state.note(
                WARN_ARCHIVE_LIMIT,
                format!(
                    "archive `{label}` has more than {} entries; the rest were not read",
                    limits.max_entries
                ),
            );
            return false;
        }
        state.entries += 1;
        let child = format!("{label}!/{name}");
        match sniff(&bytes) {
            Some(k) => walk(k, &bytes, &child, depth + 1, limits, state, visit),
            None => visit(&child, &bytes),
        }
        true
    };
    match kind {
        ArchiveKind::Zip => zip_entries(data, label, limits, state, &mut leaf),
        ArchiveKind::Tar => tar_entries(data, label, limits, state, &mut leaf),
        ArchiveKind::Gzip => gzip_entry(data, label, limits, state, &mut leaf),
    }
}

type Leaf<'a> = dyn FnMut(&str, Vec<u8>, &mut ArchiveState) -> bool + 'a;

/// Takes `n` bytes from the total budget; false when it does not fit.
fn charge(state: &mut ArchiveState, n: u64, limits: &ArchiveLimits, label: &str) -> bool {
    if state.total.saturating_add(n) > limits.max_total {
        state.note(
            WARN_ARCHIVE_LIMIT,
            format!(
                "`{label}` expands past the {} byte total limit; the rest was not read",
                limits.max_total
            ),
        );
        return false;
    }
    state.total += n;
    true
}

/// Inflates raw deflate data within the per-entry and remaining total caps.
fn inflate(
    data: &[u8],
    label: &str,
    limits: &ArchiveLimits,
    state: &mut ArchiveState,
) -> Option<Vec<u8>> {
    let remaining = limits.max_total.saturating_sub(state.total);
    let cap = limits.max_entry.min(remaining);
    match decompress_to_vec_with_limit(data, usize::try_from(cap).unwrap_or(usize::MAX)) {
        Ok(v) => {
            state.total += v.len() as u64;
            Some(v)
        }
        Err(e) if e.status == miniz_oxide::inflate::TINFLStatus::HasMoreOutput => {
            state.note(
                WARN_ARCHIVE_LIMIT,
                format!("`{label}` expands past the size limit and was not read"),
            );
            None
        }
        Err(_) => {
            state.note(
                WARN_ARCHIVE_UNREADABLE,
                format!("`{label}` holds damaged compressed data"),
            );
            None
        }
    }
}

/// Cleans an entry name. `None` for an absolute path, a drive prefix, a NUL,
/// a backslash form of those, or any `..` segment. Empty and `.` segments
/// are dropped; a name with nothing left is `None` too.
pub fn safe_entry_name(raw: &str) -> Option<String> {
    if raw.contains('\0') || raw.starts_with('/') || raw.starts_with('\\') {
        return None;
    }
    let b = raw.as_bytes();
    if b.len() >= 2 && b[1] == b':' && b[0].is_ascii_alphabetic() {
        return None;
    }
    let mut parts = Vec::new();
    for seg in raw.split(['/', '\\']) {
        match seg {
            "" | "." => {}
            ".." => return None,
            s => parts.push(s),
        }
    }
    if parts.is_empty() {
        None
    } else {
        Some(parts.join("/"))
    }
}

fn u16le(d: &[u8], at: usize) -> Option<usize> {
    Some(u16::from_le_bytes(d.get(at..at + 2)?.try_into().ok()?) as usize)
}

fn u32le(d: &[u8], at: usize) -> Option<u64> {
    Some(u32::from_le_bytes(d.get(at..at + 4)?.try_into().ok()?) as u64)
}

fn zip_entries(
    data: &[u8],
    label: &str,
    limits: &ArchiveLimits,
    state: &mut ArchiveState,
    leaf: &mut Leaf<'_>,
) {
    let unreadable = |state: &mut ArchiveState, why: &str| {
        state.note(
            WARN_ARCHIVE_UNREADABLE,
            format!("zip `{label}` was not read: {why}"),
        );
    };
    // End-of-central-directory record: last 22 bytes + up to 64 KiB comment.
    let start = data.len().saturating_sub(22 + 65_535);
    let Some(eocd) = (start..data.len().saturating_sub(21))
        .rev()
        .find(|&i| data[i..].starts_with(b"PK\x05\x06"))
    else {
        return unreadable(state, "no central directory");
    };
    let (Some(count), Some(cd_size), Some(cd_off)) = (
        u16le(data, eocd + 10),
        u32le(data, eocd + 12),
        u32le(data, eocd + 16),
    ) else {
        return unreadable(state, "truncated central directory record");
    };
    if count == 0xFFFF || cd_off == 0xFFFF_FFFF || cd_size == 0xFFFF_FFFF {
        return unreadable(state, "zip64 is not supported");
    }
    let mut pos = cd_off as usize;
    for _ in 0..count {
        if data.get(pos..pos + 4) != Some(b"PK\x01\x02") {
            return unreadable(state, "damaged central directory");
        }
        let (
            Some(flags),
            Some(method),
            Some(csize),
            Some(usize_),
            Some(nlen),
            Some(xlen),
            Some(clen),
            Some(loff),
        ) = (
            u16le(data, pos + 8),
            u16le(data, pos + 10),
            u32le(data, pos + 20),
            u32le(data, pos + 24),
            u16le(data, pos + 28),
            u16le(data, pos + 30),
            u16le(data, pos + 32),
            u32le(data, pos + 42),
        )
        else {
            return unreadable(state, "truncated central directory");
        };
        let Some(name_bytes) = data.get(pos + 46..pos + 46 + nlen) else {
            return unreadable(state, "truncated entry name");
        };
        pos += 46 + nlen + xlen + clen;
        let raw_name = String::from_utf8_lossy(name_bytes).into_owned();
        if raw_name.ends_with('/') {
            continue;
        }
        let Some(name) = safe_entry_name(&raw_name) else {
            state.note(
                WARN_ARCHIVE_UNSAFE_PATH,
                format!(
                    "entry `{}` of `{label}` has an unsafe path and was skipped",
                    raw_name.escape_debug()
                ),
            );
            continue;
        };
        if flags & 1 != 0 {
            state.note(
                WARN_ARCHIVE_UNREADABLE,
                format!("entry `{name}` of `{label}` is encrypted and was skipped"),
            );
            continue;
        }
        if csize == 0xFFFF_FFFF || usize_ == 0xFFFF_FFFF {
            state.note(
                WARN_ARCHIVE_UNREADABLE,
                format!("entry `{name}` of `{label}` needs zip64 and was skipped"),
            );
            continue;
        }
        if usize_ > limits.max_entry {
            state.note(
                WARN_ARCHIVE_LIMIT,
                format!("entry `{name}` of `{label}` is larger than the entry size limit and was skipped"),
            );
            continue;
        }
        let lo = loff as usize;
        let body = (|| {
            if data.get(lo..lo + 4)? != b"PK\x03\x04" {
                return None;
            }
            let start = lo + 30 + u16le(data, lo + 26)? + u16le(data, lo + 28)?;
            data.get(start..start.checked_add(csize as usize)?)
        })();
        let Some(body) = body else {
            unreadable(state, "an entry points outside the file");
            continue;
        };
        let bytes = match method {
            0 => {
                if !charge(state, body.len() as u64, limits, label) {
                    return;
                }
                body.to_vec()
            }
            8 => match inflate(body, &name, limits, state) {
                Some(v) => v,
                None => {
                    if state.total >= limits.max_total {
                        return;
                    }
                    continue;
                }
            },
            m => {
                state.note(
                    WARN_ARCHIVE_UNREADABLE,
                    format!("entry `{name}` of `{label}` uses compression method {m}, which is not supported"),
                );
                continue;
            }
        };
        if !leaf(&name, bytes, state) {
            return;
        }
    }
}

fn octal(field: &[u8]) -> Option<u64> {
    // GNU base-256 for sizes that do not fit in octal.
    if field.first().is_some_and(|b| b & 0x80 != 0) {
        let mut v: u64 = (field[0] & 0x7f) as u64;
        for b in &field[1..] {
            v = v.checked_mul(256)?.checked_add(*b as u64)?;
        }
        return Some(v);
    }
    let s: Vec<u8> = field
        .iter()
        .copied()
        .skip_while(|b| *b == b' ')
        .take_while(|b| (b'0'..=b'7').contains(b))
        .collect();
    if s.is_empty() {
        return Some(0);
    }
    u64::from_str_radix(std::str::from_utf8(&s).ok()?, 8).ok()
}

fn cstr(field: &[u8]) -> String {
    let end = field.iter().position(|b| *b == 0).unwrap_or(field.len());
    String::from_utf8_lossy(&field[..end]).into_owned()
}

fn tar_entries(
    data: &[u8],
    label: &str,
    limits: &ArchiveLimits,
    state: &mut ArchiveState,
    leaf: &mut Leaf<'_>,
) {
    let mut pos = 0usize;
    let mut long_name: Option<String> = None;
    while let Some(h) = data.get(pos..pos + 512) {
        if h.iter().all(|b| *b == 0) {
            return;
        }
        let Some(size) = octal(&h[124..136]) else {
            state.note(
                WARN_ARCHIVE_UNREADABLE,
                format!("tar `{label}` has a damaged header"),
            );
            return;
        };
        let body_start = pos + 512;
        let Some(body_end) = usize::try_from(size)
            .ok()
            .and_then(|s| body_start.checked_add(s))
            .filter(|e| *e <= data.len())
        else {
            state.note(
                WARN_ARCHIVE_UNREADABLE,
                format!("tar `{label}` is truncated"),
            );
            return;
        };
        pos = body_start + (size as usize).div_ceil(512) * 512;
        let body = &data[body_start..body_end];
        match h[156] {
            b'L' => {
                long_name = Some(cstr(body));
                continue;
            }
            b'0' | 0 | b'7' => {}
            // Directories, links, devices, pax headers: nothing to scan.
            _ => {
                long_name = None;
                continue;
            }
        }
        let mut raw = long_name.take().unwrap_or_else(|| {
            let mut n = cstr(&h[0..100]);
            if &h[257..262] == b"ustar" {
                let prefix = cstr(&h[345..500]);
                if !prefix.is_empty() {
                    n = format!("{prefix}/{n}");
                }
            }
            n
        });
        if raw.ends_with('/') {
            continue;
        }
        let Some(name) = safe_entry_name(&raw) else {
            raw = raw.escape_debug().to_string();
            state.note(
                WARN_ARCHIVE_UNSAFE_PATH,
                format!("entry `{raw}` of `{label}` has an unsafe path and was skipped"),
            );
            continue;
        };
        if size > limits.max_entry {
            state.note(
                WARN_ARCHIVE_LIMIT,
                format!("entry `{name}` of `{label}` is larger than the entry size limit and was skipped"),
            );
            continue;
        }
        if !charge(state, size, limits, label) {
            return;
        }
        if !leaf(&name, body.to_vec(), state) {
            return;
        }
    }
}

fn gzip_entry(
    data: &[u8],
    label: &str,
    limits: &ArchiveLimits,
    state: &mut ArchiveState,
    leaf: &mut Leaf<'_>,
) {
    let bad = |state: &mut ArchiveState| {
        state.note(
            WARN_ARCHIVE_UNREADABLE,
            format!("gzip `{label}` has a damaged header"),
        );
    };
    if data.len() < 18 || data[2] != 8 {
        return bad(state);
    }
    let flags = data[3];
    let mut pos = 10usize;
    let mut stored_name = None;
    if flags & 4 != 0 {
        let Some(n) = u16le(data, pos) else {
            return bad(state);
        };
        pos += 2 + n;
    }
    for bit in [8u8, 16] {
        if flags & bit != 0 {
            let Some(rest) = data.get(pos..) else {
                return bad(state);
            };
            let Some(end) = rest.iter().position(|b| *b == 0) else {
                return bad(state);
            };
            if bit == 8 {
                stored_name = Some(String::from_utf8_lossy(&rest[..end]).into_owned());
            }
            pos += end + 1;
        }
    }
    if flags & 2 != 0 {
        pos += 2;
    }
    let Some(body) = data.get(pos..) else {
        return bad(state);
    };
    let Some(out) = inflate(body, label, limits, state) else {
        return;
    };
    // The inner name is the stored FNAME, else the outer name without `.gz`.
    let outer = label.rsplit(['/', '!']).next().unwrap_or(label);
    let inner = stored_name
        .as_deref()
        .and_then(|n| safe_entry_name(n.rsplit(['/', '\\']).next().unwrap_or(n)))
        .unwrap_or_else(|| {
            let stem = outer
                .strip_suffix(".gz")
                .or_else(|| outer.strip_suffix(".tgz"))
                .unwrap_or(outer);
            if stem.is_empty() {
                "content".to_owned()
            } else {
                stem.to_owned()
            }
        });
    leaf(&inner, out, state);
}

/// Printable ASCII runs of at least `MIN_RUN` bytes, one per line, so rules
/// can match text inside a binary file. A run is cut at `MAX_RUN` bytes.
/// Line numbers of Findings then count runs, not source lines.
pub fn printable_strings(data: &[u8]) -> String {
    const MIN_RUN: usize = 6;
    const MAX_RUN: usize = 4096;
    let mut out = String::new();
    let mut run = 0usize;
    let mut start = 0usize;
    let flush = |out: &mut String, from: usize, to: usize| {
        if to - from >= MIN_RUN {
            out.push_str(&String::from_utf8_lossy(&data[from..to]));
            out.push('\n');
        }
    };
    for (i, b) in data.iter().enumerate() {
        if (0x20..0x7f).contains(b) || *b == b'\t' {
            if run == 0 {
                start = i;
            }
            run += 1;
            if run == MAX_RUN {
                flush(&mut out, start, i + 1);
                run = 0;
            }
        } else {
            if run > 0 {
                flush(&mut out, start, i);
            }
            run = 0;
        }
    }
    if run > 0 {
        flush(&mut out, start, data.len());
    }
    out
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn names_are_sanitized() {
        assert_eq!(safe_entry_name("a/./b//c").as_deref(), Some("a/b/c"));
        for bad in [
            "../x",
            "a/../../x",
            "/etc/passwd",
            "C:\\x",
            "a\\..\\b",
            "a\0b",
            "",
            "./",
        ] {
            assert_eq!(safe_entry_name(bad), None, "{bad:?}");
        }
    }

    #[test]
    fn strings_split_on_non_printable() {
        let s = printable_strings(b"\0\0hello world\x01ab\x02secret_value\0");
        assert_eq!(s, "hello world\nsecret_value\n");
    }

    #[test]
    fn sniffs_formats() {
        assert_eq!(sniff(b"PK\x03\x04rest"), Some(ArchiveKind::Zip));
        assert_eq!(sniff(&[0x1f, 0x8b, 8]), Some(ArchiveKind::Gzip));
        assert_eq!(sniff(b"plain text"), None);
    }
}
