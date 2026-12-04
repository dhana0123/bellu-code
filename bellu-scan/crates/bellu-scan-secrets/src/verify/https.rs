//! The production [`VerifyTransport`]: HTTP/1.1 over rustls, status line only.
//!
//! One request per connection, no redirects (a 3xx is just a status), a 2 s
//! connect limit and one 10 s deadline over resolve, connect, handshake,
//! write and read. The response body is never read.
//!
//! Without a proxy the host is resolved here and only public addresses are
//! dialled (loopback, private, link-local, CGNAT, benchmarking, reserved,
//! documentation, multicast, 6to4, Teredo, NAT64 and the cloud metadata range
//! are refused), so a DNS answer cannot steer the secret to an internal host.
//! The connection goes to the checked address itself, which closes the gap
//! between check and use. With `BELLU_SCAN_PROXY_UNIX` set, the call is a
//! `CONNECT host:443` tunnel over that Unix socket (the bellud egress
//! allow-list proxy) and TLS still ends at the real host.
use std::io::{self, Read, Write};
use std::net::{IpAddr, Ipv4Addr, Ipv6Addr, SocketAddr, TcpStream, ToSocketAddrs};
#[cfg(unix)]
use std::os::unix::net::UnixStream;
use std::path::PathBuf;
use std::sync::{Arc, mpsc};
use std::time::Instant;

use rustls::pki_types::ServerName;

use bellu_scan_rules::VerifyMethod;

use super::{CONNECT_TIMEOUT, VerifyError, VerifyRequest, VerifyTransport};

const MAX_HEAD: usize = 16 * 1024;

pub struct HttpsVerifyTransport {
    proxy_unix: Option<PathBuf>,
    tls: Arc<rustls::ClientConfig>,
}

impl HttpsVerifyTransport {
    pub fn new(proxy_unix: Option<PathBuf>) -> Self {
        let roots =
            rustls::RootCertStore::from_iter(webpki_roots::TLS_SERVER_ROOTS.iter().cloned());
        let provider = Arc::new(rustls::crypto::ring::default_provider());
        let tls = rustls::ClientConfig::builder_with_provider(provider)
            .with_safe_default_protocol_versions()
            .map(|b| b.with_root_certificates(roots).with_no_client_auth())
            .unwrap_or_else(|_| unreachable!("ring provider supports the default TLS versions"));
        HttpsVerifyTransport {
            proxy_unix,
            tls: Arc::new(tls),
        }
    }
}

/// True for an address that a verification call may dial.
pub fn is_public_ip(ip: IpAddr) -> bool {
    match ip {
        IpAddr::V4(v4) => public_v4(v4),
        IpAddr::V6(v6) => public_v6(v6),
    }
}

fn public_v4(ip: Ipv4Addr) -> bool {
    let [a, b, c, _] = ip.octets();
    !(ip.is_unspecified()
        || ip.is_loopback()
        || ip.is_private()
        || ip.is_link_local() // includes 169.254.169.254
        || ip.is_broadcast()
        || ip.is_documentation()
        || ip.is_multicast()
        || a == 0
        || (a == 100 && (b & 0xc0) == 64) // CGNAT 100.64.0.0/10
        || (a == 192 && b == 0 && c == 0) // IETF protocol assignments
        || (a == 198 && (b & 0xfe) == 18) // benchmarking 198.18.0.0/15
        || a >= 240) // reserved
}

fn public_v6(ip: Ipv6Addr) -> bool {
    if let Some(v4) = ip.to_ipv4_mapped() {
        return public_v4(v4);
    }
    let s = ip.segments();
    // NAT64 well-known prefix 64:ff9b::/96: DNS64 makes these for public
    // IPv4-only hosts, so the embedded IPv4 address decides.
    if s[..6] == [0x0064, 0xff9b, 0, 0, 0, 0] {
        let [a, b] = s[6].to_be_bytes();
        let [c, d] = s[7].to_be_bytes();
        return public_v4(Ipv4Addr::new(a, b, c, d));
    }
    !(ip.is_unspecified()
        || ip.is_loopback()
        || ip.is_multicast()
        || (s[0] & 0xfe00) == 0xfc00 // unique local
        || (s[0] & 0xffc0) == 0xfe80 // link-local
        || (s[0] & 0xffc0) == 0xfec0 // site-local (deprecated)
        || (s[0] == 0x2001 && s[1] == 0x0db8) // documentation
        || (s[0] == 0x2001 && s[1] == 0) // Teredo
        || s[0] == 0x2002 // 6to4
        || (s[0] == 0x0064 && s[1] == 0xff9b && s[2] == 1) // NAT64 local use
        || s[..4] == [0x0100, 0, 0, 0] // discard-only
        || s[..4].iter().all(|&x| x == 0) && s[4] == 0xffff && s[5] == 0 // SIIT
        || s[..6].iter().all(|&x| x == 0)) // IPv4-compatible
}

fn left(deadline: Instant) -> Result<std::time::Duration, VerifyError> {
    deadline
        .checked_duration_since(Instant::now())
        .filter(|d| !d.is_zero())
        .ok_or(VerifyError::Timeout)
}

fn map_io(e: &io::Error, what: &str) -> VerifyError {
    match e.kind() {
        io::ErrorKind::TimedOut | io::ErrorKind::WouldBlock => VerifyError::Timeout,
        _ => VerifyError::Network(format!("{what}: {}", e.kind())),
    }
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
        let left = left(self.deadline).map_err(|_| io::Error::from(io::ErrorKind::TimedOut))?;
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

/// Resolves on a helper thread so a slow resolver cannot pass the deadline.
fn resolve(host: &str, deadline: Instant) -> Result<Vec<SocketAddr>, VerifyError> {
    let (tx, rx) = mpsc::channel();
    let name = host.to_owned();
    std::thread::spawn(move || {
        let _ = tx.send(
            (name.as_str(), 443)
                .to_socket_addrs()
                .map(Iterator::collect),
        );
    });
    match rx.recv_timeout(left(deadline)?) {
        Ok(Ok(v)) => Ok(v),
        Ok(Err(e)) => Err(VerifyError::Network(format!("dns: {}", e.kind()))),
        Err(_) => Err(VerifyError::Timeout),
    }
}

fn connect_public(host: &str, deadline: Instant) -> Result<TcpStream, VerifyError> {
    let addrs = resolve(host, deadline)?;
    let public: Vec<SocketAddr> = addrs.into_iter().filter(|a| is_public_ip(a.ip())).collect();
    if public.is_empty() {
        return Err(VerifyError::Refused(format!(
            "{host} has no public address"
        )));
    }
    let mut last = VerifyError::Network("no address".into());
    for a in public {
        let limit = left(deadline)?.min(CONNECT_TIMEOUT);
        match TcpStream::connect_timeout(&a, limit) {
            Ok(s) => {
                let _ = s.set_nodelay(true);
                return Ok(s);
            }
            Err(e) => last = map_io(&e, "connect"),
        }
    }
    Err(last)
}

fn read_head(r: &mut dyn Read) -> Result<Vec<u8>, VerifyError> {
    let mut buf: Vec<u8> = Vec::with_capacity(512);
    let mut chunk = [0u8; 1024];
    loop {
        if let Some(i) = buf.windows(4).position(|w| w == b"\r\n\r\n") {
            buf.truncate(i + 4);
            return Ok(buf);
        }
        // Some servers close right after the status line; that is enough.
        if buf.len() > MAX_HEAD {
            return Err(VerifyError::Network("response head too large".into()));
        }
        match r.read(&mut chunk) {
            Ok(0) => {
                return if buf.windows(2).any(|w| w == b"\r\n") {
                    Ok(buf)
                } else {
                    Err(VerifyError::Network("closed before a status line".into()))
                };
            }
            Ok(n) => buf.extend_from_slice(&chunk[..n]),
            Err(e) if e.kind() == io::ErrorKind::Interrupted => {}
            Err(e) => {
                // A TLS close without close_notify after a full status line
                // still carries the status.
                if buf.windows(2).any(|w| w == b"\r\n") {
                    return Ok(buf);
                }
                return Err(map_io(&e, "read"));
            }
        }
    }
}

fn status_of(head: &[u8]) -> Result<u16, VerifyError> {
    let line = head.split(|&b| b == b'\r').next().unwrap_or(&[]);
    let text = std::str::from_utf8(line)
        .map_err(|_| VerifyError::Network("status line is not UTF-8".into()))?;
    let mut parts = text.split(' ');
    let version = parts.next().unwrap_or("");
    match (
        version.starts_with("HTTP/1."),
        parts.next().and_then(|c| c.parse::<u16>().ok()),
    ) {
        (true, Some(c)) if (100..=599).contains(&c) => Ok(c),
        _ => Err(VerifyError::Network("malformed status line".into())),
    }
}

#[cfg(unix)]
fn tunnel(path: &PathBuf, host: &str, deadline: Instant) -> Result<Timed, VerifyError> {
    let s = UnixStream::connect(path).map_err(|e| map_io(&e, "proxy connect"))?;
    let mut timed = Timed {
        sock: Sock::Unix(s),
        deadline,
    };
    let line = format!("CONNECT {host}:443 HTTP/1.1\r\nHost: {host}:443\r\n\r\n");
    timed
        .write_all(line.as_bytes())
        .map_err(|e| map_io(&e, "proxy write"))?;
    let status = status_of(&read_head(&mut timed)?)?;
    if status != 200 {
        return Err(VerifyError::Refused(format!(
            "proxy refused the tunnel (http {status})"
        )));
    }
    Ok(timed)
}

#[cfg(not(unix))]
fn tunnel(_: &PathBuf, _: &str, _: Instant) -> Result<Timed, VerifyError> {
    Err(VerifyError::Refused(
        "Unix-socket proxy is not supported on this platform".into(),
    ))
}

impl VerifyTransport for HttpsVerifyTransport {
    fn status(&self, req: &VerifyRequest<'_>) -> Result<u16, VerifyError> {
        let deadline = Instant::now()
            .checked_add(req.timeout)
            .ok_or(VerifyError::Timeout)?;
        let timed = match &self.proxy_unix {
            Some(p) => tunnel(p, req.host, deadline)?,
            None => Timed {
                sock: Sock::Tcp(connect_public(req.host, deadline)?),
                deadline,
            },
        };
        let name = ServerName::try_from(req.host.to_owned())
            .map_err(|_| VerifyError::Refused("bad host name".into()))?;
        let conn = rustls::ClientConnection::new(Arc::clone(&self.tls), name)
            .map_err(|e| VerifyError::Network(format!("tls: {e}")))?;
        let mut stream = rustls::StreamOwned::new(conn, timed);
        let method = match req.method {
            VerifyMethod::Get => "GET",
            VerifyMethod::Post => "POST",
            VerifyMethod::Head => "HEAD",
        };
        let mut head = format!(
            "{method} {} HTTP/1.1\r\nHost: {}\r\nUser-Agent: bellu-scan\r\nAccept: application/json\r\n\
             Accept-Encoding: identity\r\nAuthorization: {}\r\nConnection: close\r\n",
            req.path, req.host, req.authorization
        );
        if req.method == VerifyMethod::Post {
            head.push_str("Content-Length: 0\r\n");
        }
        head.push_str("\r\n");
        stream
            .write_all(head.as_bytes())
            .and_then(|()| stream.flush())
            .map_err(|e| map_io(&e, "write"))?;
        status_of(&read_head(&mut stream)?)
    }
}

#[cfg(test)]
mod tests {
    use std::time::Duration;

    use super::*;

    #[test]
    fn non_public_addresses_are_refused() {
        for ip in [
            "0.0.0.0",
            "10.1.2.3",
            "127.0.0.1",
            "169.254.169.254",
            "172.16.0.1",
            "192.168.1.1",
            "100.64.0.1",
            "198.18.0.1",
            "192.0.2.1",
            "224.0.0.1",
            "240.0.0.1",
            "255.255.255.255",
            "::",
            "::1",
            "fc00::1",
            "fe80::1",
            "ff02::1",
            "2001:db8::1",
            "2002:c000:204::1",
            "2001:0:1::1",
            "64:ff9b::a00:1",
            "64:ff9b::a9fe:a9fe",
            "64:ff9b:1::1",
            "::ffff:0:7f00:1",
            "fec0::1",
            "100::1",
            "::ffff:127.0.0.1",
            "::ffff:169.254.169.254",
            "::7f00:1",
        ] {
            assert!(!is_public_ip(ip.parse().unwrap()), "{ip}");
        }
    }

    #[test]
    fn public_addresses_are_allowed() {
        for ip in [
            "8.8.8.8",
            "140.82.112.5",
            "2606:4700:4700::1111",
            "::ffff:8.8.8.8",
            "64:ff9b::808:808",
        ] {
            assert!(is_public_ip(ip.parse().unwrap()), "{ip}");
        }
    }

    #[test]
    fn loopback_host_is_refused_without_a_connection() {
        let t = HttpsVerifyTransport::new(None);
        let req = VerifyRequest {
            host: "localhost",
            method: VerifyMethod::Get,
            path: "/",
            authorization: "Bearer x".into(),
            timeout: Duration::from_secs(5),
        };
        assert!(matches!(t.status(&req), Err(VerifyError::Refused(_))));
    }

    #[cfg(unix)]
    #[test]
    fn proxy_refusal_is_an_error() {
        use std::os::unix::net::UnixListener;
        let dir = std::env::temp_dir().join(format!("bs-verify-{}", std::process::id()));
        std::fs::create_dir_all(&dir).unwrap();
        let sock = dir.join("p.sock");
        let l = UnixListener::bind(&sock).unwrap();
        let h = std::thread::spawn(move || {
            let (mut s, _) = l.accept().unwrap();
            let mut buf = [0u8; 512];
            let n = s.read(&mut buf).unwrap();
            let seen = String::from_utf8_lossy(&buf[..n]).into_owned();
            s.write_all(b"HTTP/1.1 403 Forbidden\r\n\r\n").unwrap();
            seen
        });
        let t = HttpsVerifyTransport::new(Some(sock));
        let req = VerifyRequest {
            host: "api.example.co",
            method: VerifyMethod::Get,
            path: "/",
            authorization: "Bearer x".into(),
            timeout: Duration::from_secs(5),
        };
        assert!(matches!(t.status(&req), Err(VerifyError::Refused(_))));
        let seen = h.join().unwrap();
        assert!(seen.starts_with("CONNECT api.example.co:443 "), "{seen}");
        assert!(
            !seen.contains("Bearer"),
            "the secret must not reach the proxy line"
        );
        let _ = std::fs::remove_dir_all(dir);
    }

    #[test]
    fn status_line_parsing() {
        assert_eq!(status_of(b"HTTP/1.1 200 OK\r\nA: b\r\n\r\n"), Ok(200));
        assert_eq!(status_of(b"HTTP/1.0 429 \r\n\r\n"), Ok(429));
        assert!(status_of(b"garbage\r\n").is_err());
        assert!(status_of(b"HTTP/1.1 999 x\r\n").is_err());
    }
}
