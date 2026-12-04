//! The HTTP seam of the vulnerability client.
//!
//! The client builds requests and validates responses; a [`Transport`] only
//! moves bytes. Production code supplies a TLS transport (with the optional
//! Unix-socket CONNECT tunnel); tests supply an in-process fake, so no test
//! touches the network (Req 14.20).
use std::fmt;
use std::time::Duration;

/// Largest response body a transport may return (Req 14.18).
pub const MAX_RESPONSE_BYTES: usize = 32 * 1024 * 1024;

/// HTTP method; the client only needs these two.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Method {
    Get,
    Post,
}

/// A request. `Debug` hides the `Authorization` value (Req 14.3).
#[derive(Clone, PartialEq, Eq)]
pub struct HttpRequest {
    pub method: Method,
    pub url: String,
    pub headers: Vec<(String, String)>,
    pub body: Vec<u8>,
    pub timeout: Duration,
}

impl HttpRequest {
    /// The value of header `name`, compared case-insensitively.
    pub fn header(&self, name: &str) -> Option<&str> {
        self.headers
            .iter()
            .find(|(k, _)| k.eq_ignore_ascii_case(name))
            .map(|(_, v)| v.as_str())
    }
}

impl fmt::Debug for HttpRequest {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        let headers: Vec<(&str, &str)> = self
            .headers
            .iter()
            .map(|(k, v)| {
                let hidden = k.eq_ignore_ascii_case("authorization");
                (k.as_str(), if hidden { "****" } else { v.as_str() })
            })
            .collect();
        f.debug_struct("HttpRequest")
            .field("method", &self.method)
            .field("url", &self.url)
            .field("headers", &headers)
            .field("body_len", &self.body.len())
            .finish()
    }
}

/// A response with its whole body, already capped by the transport.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct HttpResponse {
    pub status: u16,
    pub body: Vec<u8>,
}

/// Why no response arrived.
#[derive(Clone, Debug, PartialEq, Eq)]
pub enum TransportError {
    Timeout,
    /// Connection, DNS or TLS failure. The text must not contain the key.
    Unreachable(String),
    /// The body exceeded [`MAX_RESPONSE_BYTES`].
    TooLarge,
}

impl fmt::Display for TransportError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            TransportError::Timeout => f.write_str("timeout"),
            TransportError::Unreachable(m) => write!(f, "unreachable: {m}"),
            TransportError::TooLarge => f.write_str("response over 32 MB"),
        }
    }
}

/// Sends one request. Implementations must not follow redirects to another
/// host and must stop reading at [`MAX_RESPONSE_BYTES`].
pub trait Transport: Send + Sync {
    fn send(&self, req: &HttpRequest) -> Result<HttpResponse, TransportError>;
}
