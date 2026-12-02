//! The production [`Transport`]: HTTP/1.1 over rustls (feature `https`).
//!
//! One request per connection (`Connection: close`), no redirects (a 3xx is
//! returned as it is and the client treats it as a failure), a hard overall
//! deadline per request, and a body cap of [`MAX_RESPONSE_BYTES`].
//!
//! If a proxy socket is configured (`BELLU_SCAN_PROXY_UNIX`), the connection
//! is a `CONNECT host:port` tunnel over that Unix socket and TLS still ends at
//! the real host, so the proxy sees only the host name. Plain `http://` is
//! used only for loopback endpoints (the client enforces that) and never goes
//! through the proxy.
//!
//! Dependencies are `rustls` (ring provider, no C++ toolchain) and
//! `webpki-roots`; the HTTP/1.1 framing here is about 150 lines because only
//! one fixed request shape exists (Study_Note `vuln.md`, "Transport").
use std::io::{self, Read, Write};
use std::net::{TcpStream, ToSocketAddrs};
#[cfg(unix)]
use std::os::unix::net::UnixStream;
use std::path::PathBuf;
use std::sync::Arc;
use std::time::{Duration, Instant};

use rustls::pki_types::ServerName;

use crate::transport::{
    HttpRequest, HttpResponse, MAX_RESPONSE_BYTES, Method, Transport, TransportError,
};

const MAX_HEAD: usize = 64 * 1024;

/// Sends requests over TLS, optionally through a Unix-socket CONNECT proxy.
pub struct HttpsTransport {
    proxy_unix: Option<PathBuf>,
    tls: Arc<rustls::ClientConfig>,
}

impl HttpsTransport {
    /// Builds the TLS configuration once (Mozilla roots, TLS 1.2 and 1.3).
    pub fn new(proxy_unix: Option<PathBuf>) -> Self {
        let roots =
            rustls::RootCertStore::from_iter(webpki_roots::TLS_SERVER_ROOTS.iter().cloned());
        let provider = Arc::new(rustls::crypto::ring::default_provider());
        let tls = rustls::ClientConfig::builder_with_provider(provider)
            .with_safe_default_protocol_versions()
            .map(|b| b.with_root_certificates(roots).with_no_client_auth())
            .unwrap_or_else(|_| unreachable!("ring provider supports the default TLS versions"));
        HttpsTransport {
            proxy_unix,
            tls: Arc::new(tls),
        }
    }
}

struct Target<'a> {
    https: bool,
    host: &'a str,
    port: u16,
    /// The `Host` header value.
    authority: &'a str,
    path: &'a str,
}

fn parse_url(url: &str) -> Result<Target<'_>, TransportError> {
    let bad = |m: &str| TransportError::Unreachable(format!("bad url: {m}"));
    let (https, rest) = if let Some(r) = url.strip_prefix("https://") {
        (true, r)
    } else if let Some(r) = url.strip_prefix("http://") {
        (false, r)
    } else {
        return Err(bad("scheme must be http or https"));
    };
    let split = rest.find(['/', '?']).unwrap_or(rest.len());
    let (authority, tail) = rest.split_at(split);
    let path = if tail.is_empty() { "/" } else { tail };
    if authority.is_empty() || authority.contains('@') {
        return Err(bad("empty host or user info"));
    }
    if url.chars().any(|c| c.is_control() || c == ' ' || c == '#') {
        return Err(bad("control character, space or fragment"));
    }
    let default_port = if https { 443 } else { 80 };
    let (host, port) = if let Some(v6) = authority.strip_prefix('[') {
        let (h, after) = v6
            .split_once(']')
            .ok_or_else(|| bad("unclosed [ in host"))?;
        match after.strip_prefix(':') {
            Some(p) => (h, p.parse().map_err(|_| bad("port"))?),
            None if after.is_empty() => (h, default_port),
            None => return Err(bad("after ]")),
        }
    } else {
        match authority.rsplit_once(':') {
            Some((h, p)) => (h, p.parse().map_err(|_| bad("port"))?),
            None => (authority, default_port),
        }
    };
    if host.is_empty() || port == 0 {
        return Err(bad("host or port"));
    }
    Ok(Target {
        https,
        host,
        port,
        authority,
        path,
    })
}

enum Sock {
    Tcp(TcpStream),
    #[cfg(unix)]
    Unix(UnixStream),
}

/// A socket whose every operation is bounded by one overall deadline.
struct Timed {
    sock: Sock,
    deadline: Instant,
}

impl Timed {
    fn arm(&self) -> io::Result<()> {
        let left = self
            .deadline
            .checked_duration_since(Instant::now())
            .filter(|d| !d.is_zero())
            .ok_or_else(|| io::Error::from(io::ErrorKind::TimedOut))?;
        match &self.sock {
            Sock::Tcp(s) => {
                s.set_read_timeout(Some(left))?;
                s.set_write_timeout(Some(left))
            }
            #[cfg(unix)]
            Sock::Unix(s) => {
                s.set_read_timeout(Some(left))?;
                s.set_write_timeout(Some(left))
            }
        }
    }
}

impl Read for Timed {
    fn read(&mut self, buf: &mut [u8]) -> io::Result<usize> {
        self.arm()?;
        match &mut self.sock {
            Sock::Tcp(s) => s.read(buf),
            #[cfg(unix)]
            Sock::Unix(s) => s.read(buf),
        }
    }
}

impl Write for Timed {
    fn write(&mut self, buf: &[u8]) -> io::Result<usize> {
        self.arm()?;
        match &mut self.sock {
            Sock::Tcp(s) => s.write(buf),
            #[cfg(unix)]
            Sock::Unix(s) => s.write(buf),
        }
    }
    fn flush(&mut self) -> io::Result<()> {
        match &mut self.sock {
            Sock::Tcp(s) => s.flush(),
            #[cfg(unix)]
            Sock::Unix(s) => s.flush(),
        }
    }
}

fn map_io(e: &io::Error, what: &str) -> TransportError {
    match e.kind() {
        io::ErrorKind::TimedOut | io::ErrorKind::WouldBlock => TransportError::Timeout,
        _ => TransportError::Unreachable(format!("{what}: {}", e.kind())),
    }
}

fn connect_tcp(host: &str, port: u16, deadline: Instant) -> Result<TcpStream, TransportError> {
    let addrs = (host, port)
        .to_socket_addrs()
        .map_err(|e| TransportError::Unreachable(format!("dns: {}", e.kind())))?;
    let mut last = TransportError::Unreachable("no address".to_owned());
    for a in addrs {
        let left = deadline
            .checked_duration_since(Instant::now())
            .filter(|d| !d.is_zero())
            .ok_or(TransportError::Timeout)?;
        match TcpStream::connect_timeout(&a, left) {
            Ok(s) => {
                let _ = s.set_nodelay(true);
                return Ok(s);
            }
            Err(e) => last = map_io(&e, "connect"),
        }
    }
    Err(last)
}

/// Reads up to and including the blank line; returns the head and any bytes
/// read past it.
fn read_head(r: &mut dyn Read) -> Result<(Vec<u8>, Vec<u8>), TransportError> {
    let mut buf: Vec<u8> = Vec::with_capacity(1024);
    let mut chunk = [0u8; 4096];
    loop {
        if let Some(i) = buf.windows(4).position(|w| w == b"\r\n\r\n") {
            let rest = buf.split_off(i + 4);
            return Ok((buf, rest));
        }
        if buf.len() > MAX_HEAD {
            return Err(TransportError::Unreachable(
                "response head too large".into(),
            ));
        }
        match r.read(&mut chunk) {
            Ok(0) => {
                return Err(TransportError::Unreachable(
                    "connection closed before the response head".into(),
                ));
            }
            Ok(n) => buf.extend_from_slice(&chunk[..n]),
            Err(e) if e.kind() == io::ErrorKind::Interrupted => {}
            Err(e) => return Err(map_io(&e, "read")),
        }
    }
}

fn status_of(head: &[u8]) -> Result<(u16, &str), TransportError> {
    let text = std::str::from_utf8(head)
        .map_err(|_| TransportError::Unreachable("response head is not UTF-8".into()))?;
    let mut lines = text.split("\r\n");
    let first = lines.next().unwrap_or("");
    let mut parts = first.split(' ');
    let version = parts.next().unwrap_or("");
    let code = parts.next().and_then(|c| c.parse::<u16>().ok());
    match (version.starts_with("HTTP/1."), code) {
        (true, Some(c)) if (100..=599).contains(&c) => Ok((c, text)),
        _ => Err(TransportError::Unreachable("malformed status line".into())),
    }
}

fn header<'a>(head: &'a str, name: &str) -> Option<&'a str> {
    head.split("\r\n").skip(1).find_map(|l| {
        let (k, v) = l.split_once(':')?;
        k.trim().eq_ignore_ascii_case(name).then(|| v.trim())
    })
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

fn read_exact_capped(r: &mut dyn Read, n: usize, out: &mut Vec<u8>) -> Result<(), TransportError> {
    let before = out.len();
    let got = r
        .take(n as u64)
        .read_to_end(out)
        .map_err(|e| map_io(&e, "read"))?;
    if got != n || out.len() - before != n {
        return Err(TransportError::Unreachable(
            "body shorter than declared".into(),
        ));
    }
    Ok(())
}

fn read_line(r: &mut dyn Read) -> Result<String, TransportError> {
    let mut line = Vec::new();
    let mut b = [0u8; 1];
    loop {
        match r.read(&mut b) {
            Ok(0) => return Err(TransportError::Unreachable("truncated chunked body".into())),
            Ok(_) => {
                if b[0] == b'\n' {
                    break;
                }
                line.push(b[0]);
                if line.len() > 1024 {
                    return Err(TransportError::Unreachable("chunk header too long".into()));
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

fn read_chunked(r: &mut dyn Read) -> Result<Vec<u8>, TransportError> {
    let mut out = Vec::new();
    loop {
        let line = read_line(r)?;
        let size_text = line.split(';').next().unwrap_or("").trim();
        let size = usize::from_str_radix(size_text, 16)
            .map_err(|_| TransportError::Unreachable("bad chunk size".into()))?;
        if size == 0 {
            // Trailers up to the blank line.
            while !read_line(r)?.is_empty() {}
            return Ok(out);
        }
        if out.len().saturating_add(size) > MAX_RESPONSE_BYTES {
            return Err(TransportError::TooLarge);
        }
        read_exact_capped(r, size, &mut out)?;
        if !read_line(r)?.is_empty() {
            return Err(TransportError::Unreachable(
                "missing chunk terminator".into(),
            ));
        }
    }
}

/// Reads one response from `stream`.
fn read_response(stream: &mut dyn Read) -> Result<HttpResponse, TransportError> {
    let (head, rest) = read_head(stream)?;
    let (status, head_text) = status_of(&head)?;
    let mut body_reader = Prefixed {
        pre: io::Cursor::new(rest),
        rest: stream,
    };
    if matches!(status, 204 | 304) || status < 200 {
        return Ok(HttpResponse {
            status,
            body: Vec::new(),
        });
    }
    if let Some(enc) = header(head_text, "content-encoding")
        && !enc.eq_ignore_ascii_case("identity")
    {
        return Err(TransportError::Unreachable(
            "unsupported content-encoding".into(),
        ));
    }
    let body = if header(head_text, "transfer-encoding")
        .is_some_and(|v| v.to_ascii_lowercase().contains("chunked"))
    {
        read_chunked(&mut body_reader)?
    } else if let Some(len) = header(head_text, "content-length") {
        let n: usize = len
            .parse()
            .map_err(|_| TransportError::Unreachable("bad content-length".into()))?;
        if n > MAX_RESPONSE_BYTES {
            return Err(TransportError::TooLarge);
        }
        let mut out = Vec::with_capacity(n.min(1 << 20));
        read_exact_capped(&mut body_reader, n, &mut out)?;
        out
    } else {
        // Delimited by close. A TLS stream that ends without close_notify
        // reports an error, which fails the request instead of keeping a
        // body that may be cut short.
        let mut out = Vec::new();
        let got = (&mut body_reader)
            .take(MAX_RESPONSE_BYTES as u64 + 1)
            .read_to_end(&mut out)
            .map_err(|e| map_io(&e, "read"))?;
        if got > MAX_RESPONSE_BYTES {
            return Err(TransportError::TooLarge);
        }
        out
    };
    Ok(HttpResponse { status, body })
}

fn write_request(
    w: &mut dyn Write,
    t: &Target<'_>,
    req: &HttpRequest,
) -> Result<(), TransportError> {
    let mut head = format!(
        "{} {} HTTP/1.1\r\nHost: {}\r\nConnection: close\r\nAccept-Encoding: identity\r\n",
        if req.method == Method::Get {
            "GET"
        } else {
            "POST"
        },
        t.path,
        t.authority
    );
    for (k, v) in &req.headers {
        let reserved = [
            "host",
            "connection",
            "content-length",
            "transfer-encoding",
            "accept-encoding",
        ]
        .iter()
        .any(|r| k.eq_ignore_ascii_case(r));
        if reserved {
            continue;
        }
        let ok_name = !k.is_empty() && k.bytes().all(|b| b.is_ascii_alphanumeric() || b == b'-');
        if !ok_name || v.chars().any(|c| c == '\r' || c == '\n' || c == '\0') {
            return Err(TransportError::Unreachable("invalid header".into()));
        }
        head.push_str(k);
        head.push_str(": ");
        head.push_str(v);
        head.push_str("\r\n");
    }
    if req.method == Method::Post {
        head.push_str(&format!("Content-Length: {}\r\n", req.body.len()));
    }
    head.push_str("\r\n");
    let io = |e: io::Error| map_io(&e, "write");
    w.write_all(head.as_bytes()).map_err(io)?;
    if req.method == Method::Post {
        w.write_all(&req.body).map_err(io)?;
    }
    w.flush().map_err(io)
}

/// Opens the tunnel through the proxy socket and returns the stream.
#[cfg(unix)]
fn tunnel(path: &PathBuf, t: &Target<'_>, deadline: Instant) -> Result<Timed, TransportError> {
    let s = UnixStream::connect(path).map_err(|e| map_io(&e, "proxy connect"))?;
    let mut timed = Timed {
        sock: Sock::Unix(s),
        deadline,
    };
    let host = if t.host.contains(':') {
        format!("[{}]", t.host)
    } else {
        t.host.to_owned()
    };
    let line = format!(
        "CONNECT {host}:{p} HTTP/1.1\r\nHost: {host}:{p}\r\n\r\n",
        p = t.port
    );
    timed
        .write_all(line.as_bytes())
        .map_err(|e| map_io(&e, "proxy write"))?;
    let (head, rest) = read_head(&mut timed)?;
    let (status, _) = status_of(&head)?;
    if status != 200 || !rest.is_empty() {
        return Err(TransportError::Unreachable(format!(
            "proxy refused the tunnel (http {status})"
        )));
    }
    Ok(timed)
}

#[cfg(not(unix))]
fn tunnel(_: &PathBuf, _: &Target<'_>, _: Instant) -> Result<Timed, TransportError> {
    Err(TransportError::Unreachable(
        "Unix-socket proxy is not supported on this platform".into(),
    ))
}

trait Duplex: Read + Write {}
impl<T: Read + Write> Duplex for T {}

impl HttpsTransport {
    /// Opens the connection (direct, or through the proxy tunnel for https) and
    /// completes the TLS handshake lazily on first use.
    fn open(&self, t: &Target<'_>, deadline: Instant) -> Result<Box<dyn Duplex>, TransportError> {
        let timed = match (&self.proxy_unix, t.https) {
            (Some(p), true) => tunnel(p, t, deadline)?,
            _ => Timed {
                sock: Sock::Tcp(connect_tcp(t.host, t.port, deadline)?),
                deadline,
            },
        };
        if !t.https {
            return Ok(Box::new(timed));
        }
        let name = ServerName::try_from(t.host.to_owned())
            .map_err(|_| TransportError::Unreachable("bad host name".into()))?;
        let conn = rustls::ClientConnection::new(Arc::clone(&self.tls), name)
            .map_err(|e| TransportError::Unreachable(format!("tls: {e}")))?;
        Ok(Box::new(rustls::StreamOwned::new(conn, timed)))
    }

    /// Sends a GET and copies the body to `sink` without holding it in memory
    /// (image blobs). At most `max_body` bytes are accepted; the request has
    /// the overall deadline `req.timeout`. Redirects are not followed; the
    /// status and headers (names lower-cased) are returned as they came.
    pub fn fetch(
        &self,
        req: &HttpRequest,
        sink: &mut dyn Write,
        max_body: u64,
    ) -> Result<Streamed, TransportError> {
        let t = parse_url(&req.url)?;
        let deadline = Instant::now()
            .checked_add(req.timeout)
            .unwrap_or_else(|| Instant::now() + Duration::from_secs(20));
        let mut stream = self.open(&t, deadline)?;
        write_request(&mut stream, &t, req)?;
        let map = |e: bellu_scan_core::image::http1::HttpError| {
            use bellu_scan_core::image::http1::HttpError as H;
            match e {
                H::Timeout => TransportError::Timeout,
                H::TooLarge => TransportError::TooLarge,
                H::Short => TransportError::Unreachable("body shorter than declared".into()),
                H::Other(m) => TransportError::Unreachable(m),
            }
        };
        let (head, rest) = bellu_scan_core::image::http1::read_head(&mut stream).map_err(map)?;
        // The body of a redirect or an error is not wanted in the sink.
        let wanted = (200..300).contains(&head.status);
        let mut small = Vec::new();
        let target: &mut dyn Write = if wanted { sink } else { &mut small };
        let cap = if wanted { max_body } else { 64 * 1024 };
        match bellu_scan_core::image::http1::copy_body(&mut stream, rest, &head, target, cap) {
            Ok(_) => {}
            Err(bellu_scan_core::image::http1::HttpError::TooLarge) if !wanted => {}
            Err(e) => return Err(map(e)),
        }
        Ok(Streamed {
            status: head.status,
            headers: head.headers,
            error_body: small,
        })
    }
}

/// The answer of [`HttpsTransport::fetch`].
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Streamed {
    pub status: u16,
    /// Header names are lower case.
    pub headers: Vec<(String, String)>,
    /// The first 64 KiB of the body of a non-2xx answer (a 2xx body went to
    /// the sink).
    pub error_body: Vec<u8>,
}

impl Streamed {
    pub fn header(&self, name: &str) -> Option<&str> {
        self.headers
            .iter()
            .find(|(k, _)| k == name)
            .map(|(_, v)| v.as_str())
    }
}

impl Transport for HttpsTransport {
    fn send(&self, req: &HttpRequest) -> Result<HttpResponse, TransportError> {
        let t = parse_url(&req.url)?;
        let deadline = Instant::now()
            .checked_add(req.timeout)
            .unwrap_or_else(|| Instant::now() + Duration::from_secs(20));
        let mut stream = self.open(&t, deadline)?;
        write_request(&mut stream, &t, req)?;
        read_response(&mut stream)
    }
}

#[cfg(test)]
mod tests {
    use std::io::{BufRead, BufReader};
    use std::net::TcpListener;
    use std::thread;

    use super::*;

    fn req(url: &str, method: Method, body: &[u8]) -> HttpRequest {
        HttpRequest {
            method,
            url: url.to_owned(),
            headers: vec![
                ("User-Agent".into(), "t".into()),
                ("Authorization".into(), "Bearer secret".into()),
            ],
            body: body.to_vec(),
            timeout: Duration::from_secs(5),
        }
    }

    /// Serves one connection: reads the request head (and body), answers with
    /// `reply`, and returns what it read.
    fn serve(reply: Vec<u8>) -> (String, thread::JoinHandle<String>) {
        let l = TcpListener::bind("127.0.0.1:0").unwrap();
        let url = format!("http://127.0.0.1:{}", l.local_addr().unwrap().port());
        let h = thread::spawn(move || {
            let (s, _) = l.accept().unwrap();
            let mut r = BufReader::new(s.try_clone().unwrap());
            let mut seen = String::new();
            let mut len = 0usize;
            loop {
                let mut line = String::new();
                r.read_line(&mut line).unwrap();
                if let Some(v) = line.to_ascii_lowercase().strip_prefix("content-length:") {
                    len = v.trim().parse().unwrap();
                }
                let end = line == "\r\n";
                seen.push_str(&line);
                if end {
                    break;
                }
            }
            let mut body = vec![0; len];
            r.read_exact(&mut body).unwrap();
            seen.push_str(&String::from_utf8_lossy(&body));
            let mut w = s;
            let _ = w.write_all(&reply);
            seen
        });
        (url, h)
    }

    #[test]
    fn post_with_content_length() {
        let (url, h) = serve(b"HTTP/1.1 200 OK\r\nContent-Length: 5\r\n\r\nhello".to_vec());
        let t = HttpsTransport::new(None);
        let r = t
            .send(&req(&format!("{url}/v1/x?y=1"), Method::Post, b"{}"))
            .unwrap();
        assert_eq!((r.status, r.body.as_slice()), (200, &b"hello"[..]));
        let seen = h.join().unwrap();
        assert!(seen.starts_with("POST /v1/x?y=1 HTTP/1.1\r\n"), "{seen}");
        assert!(seen.contains("Authorization: Bearer secret\r\n"));
        assert!(seen.contains("Content-Length: 2\r\n"));
        assert!(seen.ends_with("\r\n\r\n{}"));
    }

    #[test]
    fn chunked_and_close_delimited_bodies() {
        let (url, _h) = serve(
            b"HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\n3\r\nabc\r\n2;x=1\r\nde\r\n0\r\nT: v\r\n\r\n"
                .to_vec(),
        );
        let r = HttpsTransport::new(None)
            .send(&req(&url, Method::Get, b""))
            .unwrap();
        assert_eq!(r.body, b"abcde");
        let (url, _h) = serve(b"HTTP/1.1 200 OK\r\n\r\nuntil close".to_vec());
        let r = HttpsTransport::new(None)
            .send(&req(&url, Method::Get, b""))
            .unwrap();
        assert_eq!(r.body, b"until close");
    }

    #[test]
    fn redirect_is_not_followed() {
        let (url, _h) = serve(
            b"HTTP/1.1 302 Found\r\nLocation: http://other.invalid/\r\nContent-Length: 0\r\n\r\n"
                .to_vec(),
        );
        let r = HttpsTransport::new(None)
            .send(&req(&url, Method::Get, b""))
            .unwrap();
        assert_eq!(r.status, 302);
    }

    #[test]
    fn oversized_and_truncated_bodies_fail() {
        let (url, _h) = serve(
            format!(
                "HTTP/1.1 200 OK\r\nContent-Length: {}\r\n\r\n",
                MAX_RESPONSE_BYTES + 1
            )
            .into_bytes(),
        );
        let e = HttpsTransport::new(None)
            .send(&req(&url, Method::Get, b""))
            .unwrap_err();
        assert_eq!(e, TransportError::TooLarge);
        let (url, _h) = serve(b"HTTP/1.1 200 OK\r\nContent-Length: 10\r\n\r\nabc".to_vec());
        assert!(matches!(
            HttpsTransport::new(None).send(&req(&url, Method::Get, b"")),
            Err(TransportError::Unreachable(_))
        ));
    }

    #[test]
    fn silent_server_times_out() {
        let l = TcpListener::bind("127.0.0.1:0").unwrap();
        let url = format!("http://127.0.0.1:{}", l.local_addr().unwrap().port());
        let mut r = req(&url, Method::Get, b"");
        r.timeout = Duration::from_millis(200);
        let e = HttpsTransport::new(None).send(&r).unwrap_err();
        assert_eq!(e, TransportError::Timeout);
        drop(l);
    }

    #[test]
    fn rejects_bad_urls_and_header_injection() {
        let t = HttpsTransport::new(None);
        for u in [
            "ftp://x/",
            "https://u@h/",
            "http:///x",
            "https://h:0/",
            "https://h/a b",
        ] {
            assert!(
                matches!(
                    t.send(&req(u, Method::Get, b"")),
                    Err(TransportError::Unreachable(_))
                ),
                "{u}"
            );
        }
        let mut r = req("http://127.0.0.1:1/", Method::Get, b"");
        r.headers.push(("X".into(), "a\r\nInjected: 1".into()));
        // Fails before or at connect; either way no request is written.
        assert!(t.send(&r).is_err());
    }

    #[test]
    fn url_parsing() {
        let t = parse_url("https://[::1]:8443/a?b=c").unwrap();
        assert_eq!(
            (t.host, t.port, t.path, t.https),
            ("::1", 8443, "/a?b=c", true)
        );
        let t = parse_url("https://api.osv.dev").unwrap();
        assert_eq!((t.host, t.port, t.path), ("api.osv.dev", 443, "/"));
    }

    #[cfg(unix)]
    #[test]
    fn proxy_receives_connect_and_refusal_is_an_error() {
        use std::os::unix::net::UnixListener;
        let dir = std::env::temp_dir().join(format!("bs-vuln-proxy-{}", std::process::id()));
        std::fs::create_dir_all(&dir).unwrap();
        let sock = dir.join("p.sock");
        let l = UnixListener::bind(&sock).unwrap();
        let h = thread::spawn(move || {
            let (mut s, _) = l.accept().unwrap();
            let mut r = BufReader::new(s.try_clone().unwrap());
            let mut first = String::new();
            r.read_line(&mut first).unwrap();
            s.write_all(b"HTTP/1.1 403 Forbidden\r\n\r\n").unwrap();
            first
        });
        let t = HttpsTransport::new(Some(sock));
        let e = t
            .send(&req(
                "https://api.osv.dev/v1/querybatch",
                Method::Post,
                b"{}",
            ))
            .unwrap_err();
        assert!(
            matches!(&e, TransportError::Unreachable(m) if m.contains("proxy refused")),
            "{e:?}"
        );
        assert_eq!(h.join().unwrap(), "CONNECT api.osv.dev:443 HTTP/1.1\r\n");
        let _ = std::fs::remove_dir_all(dir);
    }
}
