//! Content-based detection of pickle model files (Req 30.5).
//!
//! The file content decides, not the extension: a pickle stream of protocol
//! 2 to 5, a zip archive with a pickle member (the `torch` zip layout), or
//! either of those inside a zlib or gzip wrapper. Nothing is unpickled and
//! the opcodes are not walked; a "pickle" verdict means only that the file
//! is a pickle container, not that it is hostile.
use miniz_oxide::inflate::{decompress_to_vec_with_limit, decompress_to_vec_zlib_with_limit};

/// Bytes read from the start of an oversized file.
pub(crate) const PREFIX_BYTES: usize = 64 * 1024;
/// Most bytes inflated from a wrapper when looking for the stream start.
const INFLATE_LIMIT: usize = 4096;
/// Zip members listed before giving up.
const MAX_MEMBERS: usize = 4096;

/// How a pickle was recognised.
#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) enum PickleKind {
    /// A raw pickle stream of this protocol.
    Stream(u8),
    /// A zip archive with a member whose name ends in `.pkl`.
    Zip,
    /// A pickle inside a zlib or gzip wrapper.
    Wrapped(u8),
}

impl PickleKind {
    pub(crate) fn describe(&self) -> String {
        match self {
            PickleKind::Stream(p) => format!("pickle stream, protocol {p}"),
            PickleKind::Zip => "zip archive with a pickle member".to_owned(),
            PickleKind::Wrapped(p) => format!("compressed pickle stream, protocol {p}"),
        }
    }
}

/// Opcodes that can follow the protocol header in a real stream.
fn plausible_first(op: u8) -> bool {
    matches!(
        op,
        b'}' | b']' | b')' | b'(' | b'c' | 0x95 | 0x8c | b'N' | b'X' | b'K' | b'M' | b'J' | 0x80
    )
}

fn stream_protocol(b: &[u8], complete: bool) -> Option<u8> {
    if b.len() < 3 || b[0] != 0x80 || !(2..=5).contains(&b[1]) || !plausible_first(b[2]) {
        return None;
    }
    // A whole file must end with the STOP opcode; a prefix cannot be checked.
    if complete && b.last() != Some(&b'.') {
        return None;
    }
    Some(b[1])
}

fn zip_with_pickle(b: &[u8]) -> bool {
    if !b.starts_with(b"PK\x03\x04") {
        return false;
    }
    let mut i = 0;
    let mut seen = 0;
    while let Some(p) = find(b, b"PK\x03\x04", i) {
        seen += 1;
        if seen > MAX_MEMBERS || p + 30 > b.len() {
            return false;
        }
        let name_len = usize::from(u16::from_le_bytes([b[p + 26], b[p + 27]]));
        let extra_len = usize::from(u16::from_le_bytes([b[p + 28], b[p + 29]]));
        let Some(name) = b.get(p + 30..p + 30 + name_len) else {
            return false;
        };
        if name.ends_with(b".pkl") {
            return true;
        }
        i = p + 30 + name_len + extra_len;
        // Members are stored, so the next header follows the data; scan on.
        if i >= b.len() {
            return false;
        }
    }
    false
}

fn find(hay: &[u8], needle: &[u8], from: usize) -> Option<usize> {
    hay.get(from..)?
        .windows(needle.len())
        .position(|w| w == needle)
        .map(|p| p + from)
}

fn inflate_head(b: &[u8]) -> Option<Vec<u8>> {
    let take = |r: Result<Vec<u8>, miniz_oxide::inflate::DecompressError>| match r {
        Ok(v) => Some(v),
        // Past the limit is the normal case; the partial output is enough.
        Err(e) if !e.output.is_empty() => Some(e.output),
        Err(_) => None,
    };
    if b.starts_with(&[0x1f, 0x8b]) && b.len() > 18 && b[2] == 8 {
        let flags = b[3];
        let mut pos = 10;
        if flags & 4 != 0 {
            let n = usize::from(u16::from_le_bytes([*b.get(pos)?, *b.get(pos + 1)?]));
            pos += 2 + n;
        }
        for bit in [8u8, 16] {
            if flags & bit != 0 {
                pos += b.get(pos..)?.iter().position(|c| *c == 0)? + 1;
            }
        }
        if flags & 2 != 0 {
            pos += 2;
        }
        return take(decompress_to_vec_with_limit(b.get(pos..)?, INFLATE_LIMIT));
    }
    if b.len() > 2 && b[0] == 0x78 && matches!(b[1], 0x01 | 0x5e | 0x9c | 0xda) {
        return take(decompress_to_vec_zlib_with_limit(b, INFLATE_LIMIT));
    }
    None
}

/// Sniffs `bytes`. `complete` is true when they are the whole file;
/// `unwrap_ok` allows looking inside a zlib or gzip wrapper (only done for
/// names that model libraries use, to keep random binaries out).
pub(crate) fn sniff(bytes: &[u8], complete: bool, unwrap_ok: bool) -> Option<PickleKind> {
    if let Some(p) = stream_protocol(bytes, complete) {
        return Some(PickleKind::Stream(p));
    }
    if zip_with_pickle(bytes) {
        return Some(PickleKind::Zip);
    }
    if unwrap_ok {
        let inner = inflate_head(bytes)?;
        // The inflated head is never the whole stream.
        return stream_protocol(&inner, false).map(PickleKind::Wrapped);
    }
    None
}

#[cfg(test)]
mod tests {
    use super::*;

    fn stream(proto: u8) -> Vec<u8> {
        vec![0x80, proto, b'}', b'q', 0, b'.']
    }

    #[test]
    fn raw_streams_are_found_by_content() {
        assert_eq!(sniff(&stream(4), true, false), Some(PickleKind::Stream(4)));
        // A truncated file with the header only is not complete without STOP.
        assert_eq!(sniff(&[0x80, 4, b'}', 1, 2], true, false), None);
        assert_eq!(
            sniff(&[0x80, 4, b'}', 1, 2], false, false),
            Some(PickleKind::Stream(4))
        );
        assert_eq!(sniff(b"plain text file", true, false), None);
        assert_eq!(sniff(&[0x80, 9, b'}', b'.'], true, false), None);
    }

    #[test]
    fn zip_with_pickle_member() {
        let mut z = b"PK\x03\x04".to_vec();
        z.extend_from_slice(&[0; 22]);
        let name = b"archive/data.pkl";
        z.extend_from_slice(&(name.len() as u16).to_le_bytes());
        z.extend_from_slice(&0u16.to_le_bytes());
        z.extend_from_slice(name);
        assert_eq!(sniff(&z, true, false), Some(PickleKind::Zip));
        let mut other = z.clone();
        let n = other.len();
        other[n - 4..].copy_from_slice(b".txt");
        assert_eq!(sniff(&other, true, false), None);
    }

    #[test]
    fn zlib_wrapped_stream() {
        let packed = miniz_oxide::deflate::compress_to_vec_zlib(&stream(2), 6);
        assert_eq!(sniff(&packed, true, true), Some(PickleKind::Wrapped(2)));
        assert_eq!(sniff(&packed, true, false), None);
    }
}
