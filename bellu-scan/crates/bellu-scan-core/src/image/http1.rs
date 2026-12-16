//! Reading one HTTP/1.1 response from a stream, with the body copied to a
//! writer under a byte cap (task 21.48).
//!
//! Shared by the Docker daemon export (this crate) and the registry client
//! (`bellu-scan-vuln`), so there is one framing reader for bodies that can be
//! gigabytes: the body is never held in memory. Only what an image source
//! needs is supported: `Content-Length`, `chunked` and close-delimited bodies;
//! no compression, no trailers kept, no `Upgrade`.
use std::fmt;
use std::io::{self, Read, Write};

/// Largest response head accepted.
const MAX_HEAD: usize = 64 * 1024;
/// Most header lines kept.
const MAX_HEADERS: usize = 128;

/// Why a response could not be read.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum HttpError {
    /// A read or write timed out.
    Timeout,
    /// The body is larger than the cap.
    TooLarge,
    /// The body ended before the length it announced.
    Short,
    /// Anything else: malformed framing, I/O error (kind only).
    Other(String),
}

impl fmt::Display for HttpError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            HttpError::Timeout => f.write_str("timeout"),
            HttpError::TooLarge => f.write_str("response body is larger than the allowed size"),
            HttpError::Short => f.write_str("response body is shorter than announced"),
            HttpError::Other(m) => f.write_str(m),
        }
    }
}

impl std::error::Error for HttpError {}

fn map_io(e: &io::Error, what: &str) -> HttpError {
    match e.kind() {
        io::ErrorKind::TimedOut | io::ErrorKind::WouldBlock => HttpError::Timeout,
        io::ErrorKind::UnexpectedEof => HttpError::Short,
        k => HttpError::Other(format!("{what}: {k}")),
    }
}

/// A response head: the status and the header lines (names lower-cased).
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Head {
    pub status: u16,
    pub headers: Vec<(String, String)>,
}

impl Head {
    /// The first header named `name` (lower case).
    pub fn header(&self, name: &str) -> Option<&str> {
        self.headers
            .iter()
            .find(|(k, _)| k == name)
            .map(|(_, v)| v.as_str())
    }

    /// Every header named `name` (lower case).
    pub fn all<'a>(&'a self, name: &'a str) -> impl Iterator<Item = &'a str> {
        self.headers
            .iter()
            .filter(move |(k, _)| k == name)
            .map(|(_, v)| v.as_str())
    }
}

/// Reads up to the blank line after the head. Returns the head and the bytes
/// that were read past it.
pub fn read_head(r: &mut dyn Read) -> Result<(Head, Vec<u8>), HttpError> {
    let mut buf: Vec<u8> = Vec::with_capacity(1024);
    let mut chunk = [0u8; 4096];
    let end = loop {
        if let Some(i) = buf.windows(4).position(|w| w == b"\r\n\r\n") {
            break i;
        }
        if buf.len() > MAX_HEAD {
            return Err(HttpError::Other("response head too large".into()));
        }
        match r.read(&mut chunk) {
            Ok(0) => {
                return Err(HttpError::Other(
                    "connection closed before the response head".into(),
                ));
            }
            Ok(n) => buf.extend_from_slice(&chunk[..n]),
            Err(e) if e.kind() == io::ErrorKind::Interrupted => {}
            Err(e) => return Err(map_io(&e, "read")),
        }
    };
    let rest = buf.split_off(end + 4);
    let text = std::str::from_utf8(&buf)
        .map_err(|_| HttpError::Other("response head is not UTF-8".into()))?;
    let mut lines = text.split("\r\n");
    let first = lines.next().unwrap_or("");
    let mut parts = first.split(' ');
    let version = parts.next().unwrap_or("");
    let status = parts.next().and_then(|c| c.parse::<u16>().ok());
    let status = match (version.starts_with("HTTP/1."), status) {
        (true, Some(c)) if (100..=599).contains(&c) => c,
        _ => return Err(HttpError::Other("malformed status line".into())),
    };
    let mut headers = Vec::new();
    for l in lines {
        if l.is_empty() {
            continue;
        }
        let Some((k, v)) = l.split_once(':') else {
            return Err(HttpError::Other("malformed header line".into()));
        };
        if headers.len() >= MAX_HEADERS {
            return Err(HttpError::Other("too many response headers".into()));
        }
        headers.push((k.trim().to_ascii_lowercase(), v.trim().to_owned()));
    }
    Ok((Head { status, headers }, rest))
}

/// A reader over bytes already buffered, then the stream.
struct Prefixed<'a> {
    pre: io::Cursor<Vec<u8>>,
    rest: &'a mut dyn Read,
}

impl Read for Prefixed<'_> {
    fn read(&mut self, buf: &mut [u8]) -> io::Result<usize> {
        let n = self.pre.read(buf)?;
        if n > 0 { Ok(n) } else { self.rest.read(buf) }
    }
}

fn write_all(sink: &mut dyn Write, data: &[u8]) -> Result<(), HttpError> {
    sink.write_all(data)
        .map_err(|e| HttpError::Other(format!("write: {}", e.kind())))
}

/// Copies exactly `n` bytes; `Short` when the stream ends first.
fn copy_exact(
    r: &mut dyn Read,
    n: u64,
    sink: &mut dyn Write,
    total: &mut u64,
    max: u64,
) -> Result<(), HttpError> {
    let mut left = n;
    let mut chunk = vec![0u8; 64 * 1024];
    while left > 0 {
        let want = usize::try_from(left.min(chunk.len() as u64)).unwrap_or(chunk.len());
        match r.read(&mut chunk[..want]) {
            Ok(0) => return Err(HttpError::Short),
            Ok(k) => {
                *total += k as u64;
                if *total > max {
                    return Err(HttpError::TooLarge);
                }
                write_all(sink, &chunk[..k])?;
                left -= k as u64;
            }
            Err(e) if e.kind() == io::ErrorKind::Interrupted => {}
            Err(e) => return Err(map_io(&e, "read")),
        }
    }
    Ok(())
}

fn read_line(r: &mut dyn Read) -> Result<String, HttpError> {
    let mut line = Vec::new();
    let mut b = [0u8; 1];
    loop {
        match r.read(&mut b) {
            Ok(0) => return Err(HttpError::Short),
            Ok(_) => {
                if b[0] == b'\n' {
                    break;
                }
                line.push(b[0]);
                if line.len() > 1024 {
                    return Err(HttpError::Other("chunk header too long".into()));
                }
            }
            Err(e) if e.kind() == io::ErrorKind::Interrupted => {}
            Err(e) => return Err(map_io(&e, "read")),
        }
    }
    Ok(String::from_utf8_lossy(&line)
        .trim_end_matches('\r')
        .to_owned())
}

/// Copies the body that follows `head` to `sink`, at most `max` bytes, and
/// returns the number of bytes copied. `leftover` is what [`read_head`]
/// returned. A response without a body (1xx, 204, 304) copies nothing.
pub fn copy_body(
    stream: &mut dyn Read,
    leftover: Vec<u8>,
    head: &Head,
    sink: &mut dyn Write,
    max: u64,
) -> Result<u64, HttpError> {
    if matches!(head.status, 204 | 304) || head.status < 200 {
        return Ok(0);
    }
    if let Some(enc) = head.header("content-encoding")
        && !enc.eq_ignore_ascii_case("identity")
    {
        return Err(HttpError::Other("unsupported content-encoding".into()));
    }
    let mut body = Prefixed {
        pre: io::Cursor::new(leftover),
        rest: stream,
    };
    let mut total = 0u64;
    if head
        .header("transfer-encoding")
        .is_some_and(|v| v.to_ascii_lowercase().contains("chunked"))
    {
        loop {
            let line = read_line(&mut body)?;
            let size_text = line.split(';').next().unwrap_or("").trim();
            let size = u64::from_str_radix(size_text, 16)
                .map_err(|_| HttpError::Other("bad chunk size".into()))?;
            if size == 0 {
                while !read_line(&mut body)?.is_empty() {}
                return Ok(total);
            }
            copy_exact(&mut body, size, sink, &mut total, max)?;
            if !read_line(&mut body)?.is_empty() {
                return Err(HttpError::Other("missing chunk terminator".into()));
            }
        }
    }
    if let Some(len) = head.header("content-length") {
        let n: u64 = len
            .parse()
            .map_err(|_| HttpError::Other("bad content-length".into()))?;
        if n > max {
            return Err(HttpError::TooLarge);
        }
        copy_exact(&mut body, n, sink, &mut total, max)?;
        return Ok(total);
    }
    // Delimited by close. A TLS stream that ends without close_notify
    // reports an error, so a cut body is not kept silently.
    let mut chunk = vec![0u8; 64 * 1024];
    loop {
        match body.read(&mut chunk) {
            Ok(0) => return Ok(total),
            Ok(k) => {
                total += k as u64;
                if total > max {
                    return Err(HttpError::TooLarge);
                }
                write_all(sink, &chunk[..k])?;
            }
            Err(e) if e.kind() == io::ErrorKind::Interrupted => {}
            Err(e) => return Err(map_io(&e, "read")),
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn run(raw: &[u8], max: u64) -> Result<(Head, Vec<u8>), HttpError> {
        let mut r = io::Cursor::new(raw.to_vec());
        let (head, rest) = read_head(&mut r)?;
        let mut out = Vec::new();
        copy_body(&mut r, rest, &head, &mut out, max)?;
        Ok((head, out))
    }

    #[test]
    fn content_length_chunked_and_close_bodies() {
        let (h, b) = run(
            b"HTTP/1.1 200 OK\r\nContent-Length: 5\r\nX-A: b\r\n\r\nhello",
            100,
        )
        .unwrap();
        assert_eq!(
            (h.status, b.as_slice(), h.header("x-a")),
            (200, &b"hello"[..], Some("b"))
        );
        let (_, b) = run(
            b"HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\n3\r\nabc\r\n2;x=1\r\nde\r\n0\r\nT: v\r\n\r\n",
            100,
        )
        .unwrap();
        assert_eq!(b, b"abcde");
        let (_, b) = run(b"HTTP/1.1 200 OK\r\n\r\nuntil close", 100).unwrap();
        assert_eq!(b, b"until close");
    }

    #[test]
    fn caps_short_bodies_and_bad_framing_are_errors() {
        assert_eq!(
            run(b"HTTP/1.1 200 OK\r\nContent-Length: 10\r\n\r\nabc", 100).unwrap_err(),
            HttpError::Short
        );
        assert_eq!(
            run(
                b"HTTP/1.1 200 OK\r\nContent-Length: 10\r\n\r\n0123456789",
                5
            )
            .unwrap_err(),
            HttpError::TooLarge
        );
        assert_eq!(
            run(b"HTTP/1.1 200 OK\r\n\r\n0123456789", 5).unwrap_err(),
            HttpError::TooLarge
        );
        assert!(matches!(
            run(
                b"HTTP/1.1 200 OK\r\nContent-Encoding: gzip\r\nContent-Length: 1\r\n\r\nx",
                5
            ),
            Err(HttpError::Other(_))
        ));
        assert!(matches!(
            run(b"garbage\r\n\r\n", 5),
            Err(HttpError::Other(_))
        ));
        let (h, b) = run(b"HTTP/1.1 304 Not Modified\r\n\r\n", 5).unwrap();
        assert_eq!((h.status, b.len()), (304, 0));
    }
}
