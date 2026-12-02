//! Export of an image from the local Docker (or Podman) daemon (Requirement
//! 27.4, 27.5, task 21.48).
//!
//! One request over the daemon's Unix socket: `GET /images/<name>/get`, which
//! returns the same archive as `docker save`. That is all this module can do:
//! it never creates, starts or execs a container, never pulls, and never
//! starts a process. The answer is written to a file and then unpacked like any
//! image archive, so the daemon is not trusted either.
//!
//! The socket is `/var/run/docker.sock`, or the path of a `unix://` value of
//! `DOCKER_HOST`. TCP and SSH daemon addresses are refused: a remote daemon
//! would need credentials and TLS settings this tool does not read.
use std::fmt;
use std::io::{self, Read, Write};
use std::path::{Path, PathBuf};
use std::time::{Duration, Instant};

use super::http1::{self, HttpError};

/// The socket used when `DOCKER_HOST` is not set.
pub const DEFAULT_SOCKET: &str = "/var/run/docker.sock";
/// Longest wait for one read; the whole export has its own deadline.
const IDLE: Duration = Duration::from_secs(60);

/// Why the export failed. The text is safe to print.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct DaemonError(pub String);

impl fmt::Display for DaemonError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(&self.0)
    }
}

impl std::error::Error for DaemonError {}

fn err(m: impl Into<String>) -> DaemonError {
    DaemonError(m.into())
}

/// The daemon socket for a `DOCKER_HOST` value (`None` or empty: the default).
pub fn socket_path(docker_host: Option<&str>) -> Result<PathBuf, DaemonError> {
    match docker_host.map(str::trim).filter(|h| !h.is_empty()) {
        None => Ok(PathBuf::from(DEFAULT_SOCKET)),
        Some(h) => match h.strip_prefix("unix://") {
            Some(p) if Path::new(p).is_absolute() => Ok(PathBuf::from(p)),
            Some(_) => Err(err("DOCKER_HOST must name an absolute socket path")),
            None => Err(err(
                "only a unix:// DOCKER_HOST is supported; a remote daemon is not used",
            )),
        },
    }
}

/// An image name or ID the daemon API accepts in a path, without escaping.
fn valid_name(name: &str) -> bool {
    !name.is_empty()
        && name.len() <= 512
        && !name.starts_with(['-', '/', '.'])
        && !name.contains("..")
        && !name.contains("//")
        && name
            .chars()
            .all(|c| c.is_ascii_alphanumeric() || matches!(c, '.' | '_' | '-' | '/' | ':' | '@'))
}

/// A socket with an overall deadline and an idle limit per read.
struct Bounded {
    sock: std::os::unix::net::UnixStream,
    deadline: Instant,
}

impl Bounded {
    fn arm(&self) -> io::Result<()> {
        let left = self
            .deadline
            .checked_duration_since(Instant::now())
            .filter(|d| !d.is_zero())
            .ok_or_else(|| io::Error::from(io::ErrorKind::TimedOut))?;
        let t = left.min(IDLE);
        self.sock.set_read_timeout(Some(t))?;
        self.sock.set_write_timeout(Some(t))
    }
}

impl Read for Bounded {
    fn read(&mut self, buf: &mut [u8]) -> io::Result<usize> {
        self.arm()?;
        self.sock.read(buf)
    }
}

impl Write for Bounded {
    fn write(&mut self, buf: &[u8]) -> io::Result<usize> {
        self.arm()?;
        self.sock.write(buf)
    }
    fn flush(&mut self) -> io::Result<()> {
        self.sock.flush()
    }
}

/// Writes the archive of `image` to the new file `dest`. At most `max_bytes`
/// are accepted and the whole call stops after `timeout`. Returns the size.
pub fn export_image(
    socket: &Path,
    image: &str,
    dest: &Path,
    max_bytes: u64,
    timeout: Duration,
) -> Result<u64, DaemonError> {
    use std::os::unix::fs::OpenOptionsExt;
    if !valid_name(image) {
        return Err(err("the image name is not valid for the daemon"));
    }
    let deadline = Instant::now() + timeout;
    let sock = std::os::unix::net::UnixStream::connect(socket).map_err(|e| {
        err(format!(
            "the container daemon is not reachable at {}: {}",
            socket.display(),
            describe(&e)
        ))
    })?;
    let mut conn = Bounded { sock, deadline };
    let req = format!(
        "GET /images/{image}/get HTTP/1.1\r\nHost: docker\r\nUser-Agent: bellu-scan\r\nAccept: application/x-tar\r\nConnection: close\r\n\r\n"
    );
    conn.write_all(req.as_bytes())
        .and_then(|()| conn.flush())
        .map_err(|e| {
            err(format!(
                "cannot send the request to the daemon: {}",
                describe(&e)
            ))
        })?;
    let (head, rest) = http1::read_head(&mut conn).map_err(|e| err(format!("daemon: {e}")))?;
    if head.status != 200 {
        let mut body = Vec::new();
        let _ = http1::copy_body(&mut conn, rest, &head, &mut body, 4096);
        let msg = serde_json::from_slice::<serde_json::Value>(&body)
            .ok()
            .and_then(|v| v["message"].as_str().map(str::to_owned))
            .unwrap_or_default();
        let msg: String = msg.chars().filter(|c| !c.is_control()).take(300).collect();
        return Err(err(if msg.is_empty() {
            format!("the daemon answered with HTTP {}", head.status)
        } else {
            format!("the daemon answered with HTTP {}: {msg}", head.status)
        }));
    }
    let mut file = std::fs::OpenOptions::new()
        .write(true)
        .create_new(true)
        .mode(0o600)
        .open(dest)
        .map_err(|e| err(format!("cannot create the export file: {}", describe(&e))))?;
    let n =
        http1::copy_body(&mut conn, rest, &head, &mut file, max_bytes).map_err(|e| match e {
            HttpError::TooLarge => err(format!(
                "the exported image is larger than {max_bytes} bytes"
            )),
            other => err(format!("export from the daemon failed: {other}")),
        })?;
    file.flush()
        .map_err(|e| err(format!("cannot write the export file: {}", describe(&e))))?;
    Ok(n)
}

fn describe(e: &io::Error) -> String {
    match e.kind() {
        io::ErrorKind::NotFound => "no such socket".to_owned(),
        io::ErrorKind::PermissionDenied => "permission denied".to_owned(),
        io::ErrorKind::ConnectionRefused => "connection refused".to_owned(),
        k => format!("{k}"),
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::io::{BufRead, BufReader};
    use std::os::unix::net::UnixListener;
    use std::thread;

    fn dir(name: &str) -> PathBuf {
        let p = std::env::temp_dir().join(format!("bs-daemon-{name}-{}", std::process::id()));
        let _ = std::fs::remove_dir_all(&p);
        std::fs::create_dir_all(&p).unwrap();
        p
    }

    /// Serves one request and answers with `reply`; returns the request line.
    fn serve(sock: &Path, reply: Vec<u8>) -> thread::JoinHandle<String> {
        let l = UnixListener::bind(sock).unwrap();
        thread::spawn(move || {
            let (mut s, _) = l.accept().unwrap();
            let mut r = BufReader::new(s.try_clone().unwrap());
            let mut first = String::new();
            r.read_line(&mut first).unwrap();
            loop {
                let mut l = String::new();
                r.read_line(&mut l).unwrap();
                if l == "\r\n" || l.is_empty() {
                    break;
                }
            }
            let _ = s.write_all(&reply);
            first
        })
    }

    #[test]
    fn exports_with_one_get_request() {
        let d = dir("ok");
        let sock = d.join("d.sock");
        let h = serve(&sock, b"HTTP/1.1 200 OK\r\nContent-Type: application/x-tar\r\nTransfer-Encoding: chunked\r\n\r\n3\r\nabc\r\n2\r\nde\r\n0\r\n\r\n".to_vec());
        let out = d.join("out.tar");
        let n = export_image(&sock, "demo:1", &out, 100, Duration::from_secs(5)).unwrap();
        assert_eq!(n, 5);
        assert_eq!(std::fs::read(&out).unwrap(), b"abcde");
        assert_eq!(h.join().unwrap(), "GET /images/demo:1/get HTTP/1.1\r\n");
        let _ = std::fs::remove_dir_all(d);
    }

    #[test]
    fn unreachable_missing_image_and_size_cap_are_errors() {
        let d = dir("err");
        let out = d.join("o.tar");
        let e =
            export_image(&d.join("none.sock"), "x", &out, 10, Duration::from_secs(2)).unwrap_err();
        assert!(e.0.contains("not reachable"), "{e}");
        let sock = d.join("d.sock");
        let body = r#"{"message":"No such image: nope:latest"}"#;
        let h = serve(
            &sock,
            format!(
                "HTTP/1.1 404 Not Found\r\nContent-Length: {}\r\n\r\n{body}",
                body.len()
            )
            .into_bytes(),
        );
        let e = export_image(&sock, "nope:latest", &out, 10, Duration::from_secs(5)).unwrap_err();
        assert!(e.0.contains("404") && e.0.contains("No such image"), "{e}");
        h.join().unwrap();
        let sock = d.join("e.sock");
        let h = serve(
            &sock,
            b"HTTP/1.1 200 OK\r\nContent-Length: 20\r\n\r\n01234567890123456789".to_vec(),
        );
        let e = export_image(&sock, "big", &out, 5, Duration::from_secs(5)).unwrap_err();
        assert!(e.0.contains("larger"), "{e}");
        h.join().unwrap();
        let _ = std::fs::remove_dir_all(d);
    }

    #[test]
    fn names_and_hosts_are_validated() {
        let out = Path::new("/nonexistent/x");
        for bad in ["", "a b", "x/../y", "-rf", "a?b", "a\r\nX: y", "a/%2e"] {
            let e = export_image(
                Path::new("/nonexistent"),
                bad,
                out,
                1,
                Duration::from_secs(1),
            )
            .unwrap_err();
            assert!(e.0.contains("not valid"), "{bad:?}: {e}");
        }
        assert_eq!(socket_path(None).unwrap(), PathBuf::from(DEFAULT_SOCKET));
        assert_eq!(
            socket_path(Some("unix:///run/user/1/docker.sock")).unwrap(),
            PathBuf::from("/run/user/1/docker.sock")
        );
        assert!(socket_path(Some("tcp://10.0.0.1:2375")).is_err());
        assert!(socket_path(Some("unix://rel.sock")).is_err());
    }
}
