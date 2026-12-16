//! Live_Verification (`--verify-secrets`, Requirements 9.8 to 9.13).
//!
//! A [`Verifier`] turns "this rule matched this value" into `active`,
//! `inactive` or `unknown`:
//!
//! * the value goes only to the host the matching rule names (`verify.host`)
//!   and only over HTTPS; a host that no selected rule names is refused
//!   (egress allow-list, one entry per rule host);
//! * HTTP 200 is `active`, 401 and 403 are `inactive`, everything else is
//!   `unknown`: 429, 5xx, redirects, a failed or refused connection and a
//!   call that runs past 10 seconds;
//! * one answer per (rule, value) is kept for the run, as a SHA-256 digest
//!   key, so a value that repeats in many files costs one call and the raw
//!   value is never stored.
//!
//! The network sits behind [`VerifyTransport`]; the production one is
//! [`https::HttpsVerifyTransport`] (feature `https`).
use std::collections::{BTreeSet, HashMap};
use std::sync::Mutex;
use std::time::Duration;

use sha2::{Digest, Sha256};

use bellu_scan_finding::Verification;
use bellu_scan_rules::{Verify, VerifyAuth, VerifyMethod};

#[cfg(feature = "https")]
pub mod https;

/// Longest a call may take, connect to last byte of the status line
/// (Requirement 9.11).
pub const VERIFY_TIMEOUT: Duration = Duration::from_secs(10);
/// Longest the TCP connect may take.
pub const CONNECT_TIMEOUT: Duration = Duration::from_secs(2);

/// Warning code when `--verify-secrets` is passed together with `--offline`.
pub const WARN_VERIFICATION_OFFLINE: &str = "verification_offline";

/// One verification call. Holds the secret in `authorization`, so it has no
/// `Debug` implementation.
pub struct VerifyRequest<'a> {
    /// The rule's `verify.host`; the connection goes here and nowhere else.
    pub host: &'a str,
    pub method: VerifyMethod,
    pub path: &'a str,
    /// Full `Authorization` header value.
    pub authorization: String,
    pub timeout: Duration,
}

/// Why a call produced no HTTP status. Every variant maps to `unknown`.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum VerifyError {
    Timeout,
    /// The target resolves only to non-public addresses, or the proxy
    /// refused the tunnel.
    Refused(String),
    Network(String),
}

/// Sends one request and returns the HTTP status of the response.
pub trait VerifyTransport: Send + Sync {
    fn status(&self, req: &VerifyRequest<'_>) -> Result<u16, VerifyError>;
}

/// Maps an HTTP status to a verification result (design "Secrets_Engine").
pub fn map_status(status: u16) -> Verification {
    match status {
        200 => Verification::Active,
        401 | 403 => Verification::Inactive,
        _ => Verification::Unknown,
    }
}

/// Verifies secret values through a [`VerifyTransport`].
pub struct Verifier {
    transport: Box<dyn VerifyTransport>,
    /// Lower-case hosts that selected rules name.
    allowed_hosts: BTreeSet<String>,
    seen: Mutex<HashMap<[u8; 32], Verification>>,
}

impl Verifier {
    pub fn new(
        transport: Box<dyn VerifyTransport>,
        allowed_hosts: impl IntoIterator<Item = String>,
    ) -> Self {
        Verifier {
            transport,
            allowed_hosts: allowed_hosts
                .into_iter()
                .map(|h| h.to_ascii_lowercase())
                .collect(),
            seen: Mutex::new(HashMap::new()),
        }
    }

    /// The hosts a call may reach.
    pub fn allowed_hosts(&self) -> &BTreeSet<String> {
        &self.allowed_hosts
    }

    /// Verifies `value` against the rule's `verify` target. Never fails: any
    /// problem is `unknown` (Requirement 9.11).
    pub fn verify(&self, rule_id: &str, value: &str, spec: &Verify) -> Verification {
        let host = spec.host.to_ascii_lowercase();
        if !self.allowed_hosts.contains(&host) || !sendable(value) {
            return Verification::Unknown;
        }
        let mut hasher = Sha256::new();
        hasher.update(rule_id.as_bytes());
        hasher.update([0]);
        hasher.update(value.as_bytes());
        let key: [u8; 32] = hasher.finalize().into();
        if let Some(done) = self.seen.lock().ok().and_then(|m| m.get(&key).copied()) {
            return done;
        }
        let request = VerifyRequest {
            host: &host,
            method: spec.method,
            path: &spec.path,
            authorization: match spec.auth {
                VerifyAuth::Bearer => format!("Bearer {value}"),
                VerifyAuth::Basic => format!("Basic {}", base64(format!("{value}:").as_bytes())),
            },
            timeout: VERIFY_TIMEOUT,
        };
        let result = match self.transport.status(&request) {
            Ok(status) => map_status(status),
            Err(_) => Verification::Unknown,
        };
        if let Ok(mut m) = self.seen.lock() {
            m.insert(key, result);
        }
        result
    }
}

/// A value may go into a header only as visible ASCII.
fn sendable(value: &str) -> bool {
    !value.is_empty() && value.bytes().all(|b| (0x21..=0x7e).contains(&b))
}

fn base64(input: &[u8]) -> String {
    const T: &[u8; 64] = b"ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";
    let mut out = String::with_capacity(input.len().div_ceil(3) * 4);
    for chunk in input.chunks(3) {
        let b = [
            chunk[0],
            *chunk.get(1).unwrap_or(&0),
            *chunk.get(2).unwrap_or(&0),
        ];
        let n = (u32::from(b[0]) << 16) | (u32::from(b[1]) << 8) | u32::from(b[2]);
        for i in 0..4 {
            if i <= chunk.len() {
                out.push(T[((n >> (18 - 6 * i)) & 63) as usize] as char);
            } else {
                out.push('=');
            }
        }
    }
    out
}

#[cfg(test)]
mod tests {
    use std::sync::Arc;
    use std::sync::atomic::{AtomicUsize, Ordering};

    use super::*;

    struct Fixed(Result<u16, VerifyError>, Arc<AtomicUsize>);
    impl VerifyTransport for Fixed {
        fn status(&self, _: &VerifyRequest<'_>) -> Result<u16, VerifyError> {
            self.1.fetch_add(1, Ordering::SeqCst);
            self.0.clone()
        }
    }

    fn spec(host: &str) -> Verify {
        Verify {
            host: host.to_owned(),
            method: VerifyMethod::Get,
            path: "/me".to_owned(),
            auth: VerifyAuth::Bearer,
        }
    }

    fn verifier(r: Result<u16, VerifyError>) -> (Verifier, Arc<AtomicUsize>) {
        let calls = Arc::new(AtomicUsize::new(0));
        (
            Verifier::new(
                Box::new(Fixed(r, calls.clone())),
                ["api.example.co".to_owned()],
            ),
            calls,
        )
    }

    #[test]
    fn status_mapping() {
        for (s, want) in [
            (200, Verification::Active),
            (401, Verification::Inactive),
            (403, Verification::Inactive),
            (204, Verification::Unknown),
            (302, Verification::Unknown),
            (404, Verification::Unknown),
            (429, Verification::Unknown),
            (500, Verification::Unknown),
            (503, Verification::Unknown),
        ] {
            assert_eq!(map_status(s), want, "{s}");
        }
    }

    #[test]
    fn transport_errors_are_unknown() {
        for e in [
            VerifyError::Timeout,
            VerifyError::Refused("x".into()),
            VerifyError::Network("x".into()),
        ] {
            let (v, calls) = verifier(Err(e));
            assert_eq!(
                v.verify("r", "tok", &spec("api.example.co")),
                Verification::Unknown
            );
            assert_eq!(calls.load(Ordering::SeqCst), 1);
        }
    }

    #[test]
    fn host_outside_the_allow_list_is_not_called() {
        let (v, calls) = verifier(Ok(200));
        assert_eq!(
            v.verify("r", "tok", &spec("evil.example")),
            Verification::Unknown
        );
        assert_eq!(calls.load(Ordering::SeqCst), 0);
        assert_eq!(
            v.verify("r", "tok", &spec("API.example.co")),
            Verification::Active
        );
    }

    #[test]
    fn unsendable_values_are_not_called() {
        let (v, calls) = verifier(Ok(200));
        for bad in ["", "a b", "a\r\nX: y", "tök"] {
            assert_eq!(
                v.verify("r", bad, &spec("api.example.co")),
                Verification::Unknown
            );
        }
        assert_eq!(calls.load(Ordering::SeqCst), 0);
    }

    #[test]
    fn repeated_value_is_verified_once() {
        let (v, calls) = verifier(Ok(401));
        for _ in 0..5 {
            assert_eq!(
                v.verify("r", "tok", &spec("api.example.co")),
                Verification::Inactive
            );
        }
        assert_eq!(calls.load(Ordering::SeqCst), 1);
        v.verify("other", "tok", &spec("api.example.co"));
        assert_eq!(calls.load(Ordering::SeqCst), 2);
    }

    #[test]
    fn base64_matches_rfc4648_vectors() {
        for (i, o) in [
            ("", ""),
            ("f", "Zg=="),
            ("fo", "Zm8="),
            ("foo", "Zm9v"),
            ("foob", "Zm9vYg=="),
        ] {
            assert_eq!(base64(i.as_bytes()), o);
        }
    }
}
