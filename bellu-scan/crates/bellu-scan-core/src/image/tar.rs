//! A streaming tar reader (ustar, GNU long names, pax extended headers).
//!
//! It only parses headers and hands out entry data. It never touches the file
//! system, so a hostile name or link target cannot do anything here; the
//! extractor decides what to do with every entry.

use std::io::{self, Read};

const BLOCK: usize = 512;
/// Largest GNU long name or pax header read into memory.
const MAX_META: u64 = 1024 * 1024;

fn bad(msg: impl Into<String>) -> io::Error {
    io::Error::new(io::ErrorKind::InvalidData, msg.into())
}

/// What an entry is, reduced to what the extractor acts on.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum Kind {
    File,
    Dir,
    Symlink,
    Hardlink,
    /// Devices, FIFOs, sparse files and anything unknown.
    Other,
}

/// One entry header, with long-name and pax overrides applied.
#[derive(Debug, Clone)]
pub(crate) struct Header {
    pub name: Vec<u8>,
    pub link: Vec<u8>,
    pub kind: Kind,
    pub size: u64,
}

/// Why the first block of a stream is not a tar header.
#[derive(Debug)]
pub(crate) struct NotTar;

impl std::fmt::Display for NotTar {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.write_str("tar header checksum does not match")
    }
}

impl std::error::Error for NotTar {}

pub(crate) struct TarReader<R: Read> {
    r: R,
    /// Data bytes of the current entry that are not read yet.
    remaining: u64,
    /// Padding bytes after the current entry's data.
    pad: u64,
    ended: bool,
    first: bool,
    /// Bytes consumed from `r`.
    pos: u64,
}

fn octal(field: &[u8]) -> io::Result<u64> {
    if field.first().is_some_and(|b| b & 0x80 != 0) {
        // GNU base-256.
        let mut v: u64 = u64::from(field[0] & 0x7f);
        for &b in &field[1..] {
            v = v
                .checked_mul(256)
                .ok_or_else(|| bad("tar size is too large"))?
                + u64::from(b);
        }
        return Ok(v);
    }
    let mut v: u64 = 0;
    let mut seen = false;
    for &b in field {
        match b {
            b'0'..=b'7' => {
                seen = true;
                v = v
                    .checked_mul(8)
                    .and_then(|v| v.checked_add(u64::from(b - b'0')))
                    .ok_or_else(|| bad("tar number is too large"))?;
            }
            b' ' | 0 if !seen => {}
            b' ' | 0 => break,
            _ => return Err(bad("tar number is not octal")),
        }
    }
    Ok(v)
}

fn cstr(field: &[u8]) -> &[u8] {
    let end = field.iter().position(|&b| b == 0).unwrap_or(field.len());
    &field[..end]
}

fn checksum_ok(block: &[u8; BLOCK]) -> bool {
    let Ok(stored) = octal(&block[148..156]) else {
        return false;
    };
    let mut unsigned: u64 = 0;
    let mut signed: i64 = 0;
    for (i, &b) in block.iter().enumerate() {
        let b = if (148..156).contains(&i) { b' ' } else { b };
        unsigned += u64::from(b);
        signed += i64::from(b as i8);
    }
    stored == unsigned || i64::try_from(stored).is_ok_and(|s| s == signed)
}

/// Whether `block` is a valid tar header block (not an all-zero one).
pub(crate) fn looks_like_tar(block: &[u8; BLOCK]) -> bool {
    checksum_ok(block)
}

impl<R: Read> TarReader<R> {
    pub(crate) fn new(r: R) -> Self {
        TarReader {
            r,
            remaining: 0,
            pad: 0,
            ended: false,
            first: true,
            pos: 0,
        }
    }

    /// Bytes consumed from the stream so far.
    pub(crate) fn position(&self) -> u64 {
        self.pos
    }

    /// The stream, to be read to its end after the last entry.
    pub(crate) fn into_inner(self) -> R {
        self.r
    }

    fn read_exact_counted(&mut self, buf: &mut [u8]) -> io::Result<()> {
        self.r.read_exact(buf)?;
        self.pos += buf.len() as u64;
        Ok(())
    }

    /// Reads one block; `None` at a clean end of the stream.
    fn block(&mut self) -> io::Result<Option<[u8; BLOCK]>> {
        let mut b = [0u8; BLOCK];
        let mut got = 0;
        while got < BLOCK {
            let n = self.r.read(&mut b[got..])?;
            if n == 0 {
                break;
            }
            got += n;
        }
        self.pos += got as u64;
        match got {
            0 => Ok(None),
            BLOCK => Ok(Some(b)),
            _ => Err(io::Error::new(
                io::ErrorKind::UnexpectedEof,
                "tar stream ends inside a header block",
            )),
        }
    }

    /// Skips `n` bytes of the stream.
    fn skip(&mut self, mut n: u64) -> io::Result<()> {
        let mut sink = [0u8; 8192];
        while n > 0 {
            let k = usize::try_from(n.min(sink.len() as u64)).unwrap_or(sink.len());
            let got = self.r.read(&mut sink[..k])?;
            if got == 0 {
                return Err(io::Error::new(
                    io::ErrorKind::UnexpectedEof,
                    "tar stream ends inside an entry",
                ));
            }
            self.pos += got as u64;
            n -= got as u64;
        }
        Ok(())
    }

    fn read_meta(&mut self, size: u64) -> io::Result<Vec<u8>> {
        if size > MAX_META {
            return Err(bad("tar extended header is too large"));
        }
        let mut v = vec![0u8; usize::try_from(size).unwrap_or(0)];
        self.read_exact_counted(&mut v)?;
        self.skip((BLOCK as u64 - size % BLOCK as u64) % BLOCK as u64)?;
        Ok(v)
    }

    /// The next entry, or `None` at the end-of-archive marker or a clean end
    /// of the stream. A damaged header is an `InvalidData` error whose payload
    /// is [`NotTar`] when it is the very first block.
    pub(crate) fn next(&mut self) -> io::Result<Option<Header>> {
        if self.ended {
            return Ok(None);
        }
        self.skip(self.remaining + self.pad)?;
        self.remaining = 0;
        self.pad = 0;
        let mut long_name: Option<Vec<u8>> = None;
        let mut long_link: Option<Vec<u8>> = None;
        let mut pax_path: Option<Vec<u8>> = None;
        let mut pax_link: Option<Vec<u8>> = None;
        let mut pax_size: Option<u64> = None;
        loop {
            let Some(block) = self.block()? else {
                self.ended = true;
                return Ok(None);
            };
            let first = std::mem::replace(&mut self.first, false);
            if block.iter().all(|&b| b == 0) {
                self.ended = true;
                return Ok(None);
            }
            if !checksum_ok(&block) {
                return Err(if first {
                    io::Error::new(io::ErrorKind::InvalidData, NotTar)
                } else {
                    bad("tar header checksum does not match")
                });
            }
            let size = octal(&block[124..136])?;
            let flag = block[156];
            match flag {
                b'L' | b'K' => {
                    let mut data = self.read_meta(size)?;
                    data.truncate(cstr(&data).len());
                    if flag == b'L' {
                        long_name = Some(data);
                    } else {
                        long_link = Some(data);
                    }
                    continue;
                }
                b'x' => {
                    let data = self.read_meta(size)?;
                    parse_pax(&data, &mut pax_path, &mut pax_link, &mut pax_size)?;
                    continue;
                }
                b'g' => {
                    self.read_meta(size)?;
                    continue;
                }
                _ => {}
            }
            let size = pax_size.unwrap_or(size);
            let posix = &block[257..263] == b"ustar\0";
            let mut name = cstr(&block[0..100]).to_vec();
            if posix {
                let prefix = cstr(&block[345..500]);
                if !prefix.is_empty() {
                    let mut full = prefix.to_vec();
                    full.push(b'/');
                    full.extend_from_slice(&name);
                    name = full;
                }
            }
            let name = pax_path.or(long_name).unwrap_or(name);
            let link = pax_link
                .or(long_link)
                .unwrap_or_else(|| cstr(&block[157..257]).to_vec());
            let kind = match flag {
                // Old tar marks a directory by a trailing slash and no type flag.
                0 if name.ends_with(b"/") => Kind::Dir,
                0 | b'0' | b'7' => Kind::File,
                b'5' => Kind::Dir,
                b'2' => Kind::Symlink,
                b'1' => Kind::Hardlink,
                _ => Kind::Other,
            };
            // Only a regular file has data of its own; a link's size field is
            // not used by readers and a hostile value must not make us skip.
            let data = match kind {
                Kind::File | Kind::Other => size,
                _ => 0,
            };
            self.remaining = data;
            self.pad = (BLOCK as u64 - data % BLOCK as u64) % BLOCK as u64;
            return Ok(Some(Header {
                name,
                link,
                kind,
                size: data,
            }));
        }
    }

    /// Reads data of the current entry.
    pub(crate) fn read_data(&mut self, buf: &mut [u8]) -> io::Result<usize> {
        if self.remaining == 0 || buf.is_empty() {
            return Ok(0);
        }
        let k = usize::try_from(self.remaining.min(buf.len() as u64)).unwrap_or(buf.len());
        let n = self.r.read(&mut buf[..k])?;
        if n == 0 {
            return Err(io::Error::new(
                io::ErrorKind::UnexpectedEof,
                "tar stream ends inside an entry",
            ));
        }
        self.pos += n as u64;
        self.remaining -= n as u64;
        Ok(n)
    }
}

/// The records `path`, `linkpath` and `size` of a pax header (`<len> k=v\n`).
fn parse_pax(
    mut data: &[u8],
    path: &mut Option<Vec<u8>>,
    link: &mut Option<Vec<u8>>,
    size: &mut Option<u64>,
) -> io::Result<()> {
    while !data.is_empty() {
        let sp = data
            .iter()
            .position(|&b| b == b' ')
            .ok_or_else(|| bad("pax record has no length"))?;
        let len: usize = std::str::from_utf8(&data[..sp])
            .ok()
            .and_then(|s| s.parse().ok())
            .ok_or_else(|| bad("pax record length is not a number"))?;
        if len <= sp + 1 || len > data.len() {
            return Err(bad("pax record length is out of range"));
        }
        let rec = &data[sp + 1..len];
        let rec = rec.strip_suffix(b"\n").unwrap_or(rec);
        data = &data[len..];
        let Some(eq) = rec.iter().position(|&b| b == b'=') else {
            continue;
        };
        let (k, v) = (&rec[..eq], &rec[eq + 1..]);
        match k {
            b"path" => *path = Some(v.to_vec()),
            b"linkpath" => *link = Some(v.to_vec()),
            b"size" => {
                *size = Some(
                    std::str::from_utf8(v)
                        .ok()
                        .and_then(|s| s.parse().ok())
                        .ok_or_else(|| bad("pax size is not a number"))?,
                );
            }
            _ => {}
        }
    }
    Ok(())
}

#[cfg(test)]
pub(crate) mod build {
    //! A tiny tar writer for tests.
    use super::BLOCK;

    pub(crate) fn header(name: &str, flag: u8, size: usize, link: &str) -> Vec<u8> {
        let mut b = vec![0u8; BLOCK];
        b[..name.len().min(100)].copy_from_slice(&name.as_bytes()[..name.len().min(100)]);
        b[100..108].copy_from_slice(b"0000644\0");
        b[108..116].copy_from_slice(b"0000000\0");
        b[116..124].copy_from_slice(b"0000000\0");
        b[124..136].copy_from_slice(format!("{size:011o}\0").as_bytes());
        b[136..148].copy_from_slice(b"00000000000\0");
        b[148..156].copy_from_slice(b"        ");
        b[156] = flag;
        b[157..157 + link.len()].copy_from_slice(link.as_bytes());
        b[257..263].copy_from_slice(b"ustar\0");
        b[263..265].copy_from_slice(b"00");
        let sum: u32 = b.iter().map(|&x| u32::from(x)).sum();
        b[148..156].copy_from_slice(format!("{sum:06o}\0 ").as_bytes());
        b
    }

    pub(crate) fn entry(name: &str, flag: u8, data: &[u8], link: &str) -> Vec<u8> {
        let mut v = header(name, flag, data.len(), link);
        v.extend_from_slice(data);
        v.resize(v.len() + (BLOCK - data.len() % BLOCK) % BLOCK, 0);
        v
    }

    /// Replaces the mode field of the entry that starts `entry` and fixes the checksum.
    pub(crate) fn with_mode(mut entry: Vec<u8>, mode: &str) -> Vec<u8> {
        entry[100..100 + mode.len()].copy_from_slice(mode.as_bytes());
        entry[148..156].copy_from_slice(b"        ");
        let sum: u32 = entry[..BLOCK].iter().map(|&x| u32::from(x)).sum();
        entry[148..156].copy_from_slice(format!("{sum:06o}\0 ").as_bytes());
        entry
    }

    pub(crate) fn file(name: &str, data: &[u8]) -> Vec<u8> {
        entry(name, b'0', data, "")
    }

    pub(crate) fn dir(name: &str) -> Vec<u8> {
        entry(name, b'5', b"", "")
    }

    pub(crate) fn symlink(name: &str, target: &str) -> Vec<u8> {
        entry(name, b'2', b"", target)
    }

    pub(crate) fn finish(mut parts: Vec<Vec<u8>>) -> Vec<u8> {
        parts.push(vec![0u8; 1024]);
        parts.concat()
    }
}

#[cfg(test)]
mod tests {
    use super::build::*;
    use super::*;
    use std::io::Cursor;

    fn names(bytes: Vec<u8>) -> io::Result<Vec<(String, Kind, u64)>> {
        let mut t = TarReader::new(Cursor::new(bytes));
        let mut out = Vec::new();
        while let Some(h) = t.next()? {
            out.push((
                String::from_utf8_lossy(&h.name).into_owned(),
                h.kind,
                h.size,
            ));
        }
        Ok(out)
    }

    #[test]
    fn reads_entries_and_skips_unread_data() {
        let tar = finish(vec![
            dir("a/"),
            file("a/f", &[7u8; 700]),
            symlink("a/l", "f"),
            file("b", b"x"),
        ]);
        let got = names(tar).unwrap();
        assert_eq!(
            got,
            [
                ("a/".to_owned(), Kind::Dir, 0),
                ("a/f".to_owned(), Kind::File, 700),
                ("a/l".to_owned(), Kind::Symlink, 0),
                ("b".to_owned(), Kind::File, 1),
            ]
        );
    }

    #[test]
    fn gnu_long_names_and_pax_paths_apply_to_the_next_entry() {
        let long = "d/".repeat(120) + "file";
        let mut parts = vec![entry(
            "././@LongLink",
            b'L',
            format!("{long}\0").as_bytes(),
            "",
        )];
        parts.push(file("short", b"1"));
        parts.push(entry("PaxHeader", b'x', b"12 path=p/q\n", ""));
        parts.push(file("ignored", b"2"));
        let got = names(finish(parts)).unwrap();
        assert_eq!(got[0].0, long);
        assert_eq!(got[1].0, "p/q");
    }

    #[test]
    fn damage_is_reported() {
        let tar = finish(vec![file("a", &[1u8; 600])]);
        // Cut inside the data of the first entry.
        assert!(names(tar[..700].to_vec()).is_err());
        // Cut inside a header.
        let two = finish(vec![file("a", b"1"), file("b", b"2")]);
        assert!(names(two[..1000].to_vec()).is_err());
        // A flipped byte in the second header.
        let mut bad_sum = two.clone();
        bad_sum[1024 + 3] ^= 1;
        assert!(names(bad_sum).is_err());
        // Garbage first block is NotTar.
        let e = names(vec![b'x'; 1024]).unwrap_err();
        assert!(e.get_ref().is_some_and(|i| i.is::<NotTar>()));
    }

    #[test]
    fn a_link_size_field_does_not_skip_data() {
        let mut v = header("l", b'2', 5000, "t");
        v.extend(file("after", b"z"));
        let got = names(finish(vec![v])).unwrap();
        assert_eq!(got.len(), 2);
        assert_eq!(got[1].0, "after");
    }
}
