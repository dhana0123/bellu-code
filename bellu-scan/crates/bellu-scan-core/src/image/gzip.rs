//! A streaming gzip reader over `miniz_oxide`'s inflate core.
//!
//! Layers can be larger than memory, so the in-memory readers of the secrets
//! Engine do not fit here. The reader keeps one 32 KiB window, checks the
//! CRC-32 and length of every member, and accepts concatenated members.
//! Anything else after a member (trailing bytes that are not a gzip header)
//! is an error: a layer that is cut or padded is a corrupt layer.

use std::io::{self, BufRead, Read};

use miniz_oxide::inflate::TINFLStatus;
use miniz_oxide::inflate::core::{
    DecompressorOxide, TINFL_LZ_DICT_SIZE, decompress, inflate_flags,
};

const CRC_TABLE: [u32; 256] = {
    let mut table = [0u32; 256];
    let mut i = 0;
    while i < 256 {
        let mut c = i as u32;
        let mut k = 0;
        while k < 8 {
            c = if c & 1 != 0 {
                0xEDB8_8320 ^ (c >> 1)
            } else {
                c >> 1
            };
            k += 1;
        }
        table[i] = c;
        i += 1;
    }
    table
};

/// Running CRC-32 (IEEE) of the bytes fed to it.
#[derive(Clone, Copy)]
struct Crc(u32);

impl Crc {
    fn new() -> Self {
        Crc(!0)
    }
    fn update(&mut self, data: &[u8]) {
        let mut c = self.0;
        for &b in data {
            c = CRC_TABLE[usize::from((c as u8) ^ b)] ^ (c >> 8);
        }
        self.0 = c;
    }
    fn value(self) -> u32 {
        !self.0
    }
}

fn bad(msg: &str) -> io::Error {
    io::Error::new(io::ErrorKind::InvalidData, msg.to_owned())
}

fn eof(msg: &str) -> io::Error {
    io::Error::new(io::ErrorKind::UnexpectedEof, msg.to_owned())
}

enum Phase {
    /// Before the header of a member.
    Header,
    /// Inside the deflate stream of a member.
    Body,
    /// After the last member.
    End,
}

/// Reads the decompressed bytes of a gzip stream.
pub(crate) struct GzipReader<R: BufRead> {
    inner: R,
    state: Box<DecompressorOxide>,
    window: Vec<u8>,
    window_pos: usize,
    /// Bytes of `window` produced by the last call and not yet handed out.
    ready: std::ops::Range<usize>,
    phase: Phase,
    members: u32,
    crc: Crc,
    len: u32,
}

impl<R: BufRead> GzipReader<R> {
    pub(crate) fn new(inner: R) -> Self {
        GzipReader {
            inner,
            state: Box::default(),
            window: vec![0; TINFL_LZ_DICT_SIZE],
            window_pos: 0,
            ready: 0..0,
            phase: Phase::Header,
            members: 0,
            crc: Crc::new(),
            len: 0,
        }
    }

    fn read_byte(&mut self) -> io::Result<u8> {
        let mut b = [0u8; 1];
        self.inner.read_exact(&mut b).map_err(|e| {
            if e.kind() == io::ErrorKind::UnexpectedEof {
                eof("gzip header or trailer is cut off")
            } else {
                e
            }
        })?;
        Ok(b[0])
    }

    fn skip_bytes(&mut self, mut n: usize) -> io::Result<()> {
        while n > 0 {
            let buf = self.inner.fill_buf()?;
            if buf.is_empty() {
                return Err(eof("gzip header is cut off"));
            }
            let k = buf.len().min(n);
            self.inner.consume(k);
            n -= k;
        }
        Ok(())
    }

    fn skip_cstr(&mut self) -> io::Result<()> {
        // A header string is bounded so a hostile stream cannot spin here.
        for _ in 0..65_536 {
            if self.read_byte()? == 0 {
                return Ok(());
            }
        }
        Err(bad("gzip header string is too long"))
    }

    /// Reads one member header. `false` at a clean end of the stream.
    fn header(&mut self) -> io::Result<bool> {
        if self.inner.fill_buf()?.is_empty() {
            return Ok(false);
        }
        let mut fixed = [0u8; 10];
        self.inner.read_exact(&mut fixed).map_err(|e| {
            if e.kind() == io::ErrorKind::UnexpectedEof {
                eof("gzip header is cut off")
            } else {
                e
            }
        })?;
        if fixed[0] != 0x1f || fixed[1] != 0x8b {
            return Err(bad(if self.members == 0 {
                "not a gzip stream"
            } else {
                "bytes after the last gzip member"
            }));
        }
        if fixed[2] != 8 {
            return Err(bad("unknown gzip compression method"));
        }
        let flags = fixed[3];
        if flags & 0xe0 != 0 {
            return Err(bad("reserved gzip flags are set"));
        }
        if flags & 0x04 != 0 {
            let lo = usize::from(self.read_byte()?);
            let hi = usize::from(self.read_byte()?);
            self.skip_bytes(lo | (hi << 8))?;
        }
        if flags & 0x08 != 0 {
            self.skip_cstr()?;
        }
        if flags & 0x10 != 0 {
            self.skip_cstr()?;
        }
        if flags & 0x02 != 0 {
            self.skip_bytes(2)?;
        }
        self.state = Box::default();
        self.window_pos = 0;
        self.crc = Crc::new();
        self.len = 0;
        self.members += 1;
        Ok(true)
    }

    fn trailer(&mut self) -> io::Result<()> {
        let mut t = [0u8; 8];
        self.inner.read_exact(&mut t).map_err(|e| {
            if e.kind() == io::ErrorKind::UnexpectedEof {
                eof("gzip trailer is cut off")
            } else {
                e
            }
        })?;
        let crc = u32::from_le_bytes([t[0], t[1], t[2], t[3]]);
        let len = u32::from_le_bytes([t[4], t[5], t[6], t[7]]);
        if crc != self.crc.value() {
            return Err(bad("gzip CRC-32 does not match"));
        }
        if len != self.len {
            return Err(bad("gzip length does not match"));
        }
        Ok(())
    }
}

impl<R: BufRead> Read for GzipReader<R> {
    fn read(&mut self, out: &mut [u8]) -> io::Result<usize> {
        if out.is_empty() {
            return Ok(0);
        }
        loop {
            if !self.ready.is_empty() {
                let n = self.ready.len().min(out.len());
                out[..n].copy_from_slice(&self.window[self.ready.start..self.ready.start + n]);
                self.ready.start += n;
                return Ok(n);
            }
            match self.phase {
                Phase::End => return Ok(0),
                Phase::Header => {
                    self.phase = if self.header()? {
                        Phase::Body
                    } else if self.members == 0 {
                        return Err(eof("empty gzip stream"));
                    } else {
                        Phase::End
                    };
                }
                Phase::Body => {
                    let input = self.inner.fill_buf()?;
                    let at_end = input.is_empty();
                    let flags = if at_end {
                        0
                    } else {
                        inflate_flags::TINFL_FLAG_HAS_MORE_INPUT
                    };
                    let (status, used, written) = decompress(
                        &mut self.state,
                        input,
                        &mut self.window,
                        self.window_pos,
                        flags,
                    );
                    self.inner.consume(used);
                    let start = self.window_pos;
                    self.window_pos = (start + written) & (TINFL_LZ_DICT_SIZE - 1);
                    self.ready = start..start + written;
                    self.crc.update(&self.window[self.ready.clone()]);
                    self.len = self.len.wrapping_add(written as u32);
                    match status {
                        TINFLStatus::Done => {
                            self.trailer()?;
                            self.phase = Phase::Header;
                        }
                        TINFLStatus::NeedsMoreInput | TINFLStatus::HasMoreOutput => {
                            if used == 0 && written == 0 && at_end {
                                return Err(eof("gzip stream is cut off"));
                            }
                        }
                        TINFLStatus::FailedCannotMakeProgress => {
                            return Err(eof("gzip stream is cut off"));
                        }
                        _ => return Err(bad("deflate data is damaged")),
                    }
                }
            }
        }
    }
}

#[cfg(test)]
pub(crate) mod tests {
    use super::*;
    use std::io::Cursor;

    pub(crate) fn gz(data: &[u8]) -> Vec<u8> {
        let raw = miniz_oxide::deflate::compress_to_vec(data, 6);
        let mut crc = Crc::new();
        crc.update(data);
        let mut v = vec![0x1f, 0x8b, 8, 0, 0, 0, 0, 0, 0, 255];
        v.extend(raw);
        v.extend(crc.value().to_le_bytes());
        v.extend((data.len() as u32).to_le_bytes());
        v
    }

    fn read_all(bytes: &[u8]) -> io::Result<Vec<u8>> {
        let mut out = Vec::new();
        GzipReader::new(Cursor::new(bytes)).read_to_end(&mut out)?;
        Ok(out)
    }

    #[test]
    fn round_trips_large_and_concatenated_members() {
        let big: Vec<u8> = (0..300_000u32).map(|i| (i % 251) as u8).collect();
        assert_eq!(read_all(&gz(&big)).unwrap(), big);
        let mut two = gz(b"hello ");
        two.extend(gz(b"world"));
        assert_eq!(read_all(&two).unwrap(), b"hello world");
    }

    #[test]
    fn damage_is_an_error() {
        let mut v = gz(b"some data some data some data");
        let n = v.len();
        v[n - 6] ^= 0xff; // CRC
        assert_eq!(read_all(&v).unwrap_err().kind(), io::ErrorKind::InvalidData);
        let v = gz(b"some data some data some data");
        assert!(read_all(&v[..v.len() - 3]).is_err());
        assert!(read_all(&v[..14]).is_err());
        let mut v = gz(b"x");
        v.extend(b"garbage");
        assert!(read_all(&v).is_err());
        assert!(read_all(b"").is_err());
        assert!(read_all(b"plain text, not gzip").is_err());
    }
}
