//! Registry credentials (task 21.48).
//!
//! Sources, in this order: the environment variables
//! `BELLU_SCAN_REGISTRY_USER` and `BELLU_SCAN_REGISTRY_PASSWORD` (for the
//! registry of the image that was named on the command line only), then the
//! `auths` of the Docker client configuration (`$DOCKER_CONFIG/config.json`,
//! else `~/.docker/config.json`). Credential helpers (`credsStore`,
//! `credHelpers`) are external programs and are not run.
//!
//! A [`Credentials`] value has no `Debug` output of its secret and no method
//! that prints it. The only way out is [`Credentials::basic_header`], whose
//! result goes to an `Authorization` header.
use std::fmt;
use std::path::Path;

/// Largest Docker config file read.
const MAX_CONFIG: u64 = 1024 * 1024;

/// A user name and password (or token) for one registry.
#[derive(Clone, PartialEq, Eq)]
pub struct Credentials {
    user: String,
    password: String,
}

impl fmt::Debug for Credentials {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str("Credentials(****)")
    }
}

impl Credentials {
    /// `None` when either part is empty or has a control character.
    pub fn new(user: &str, password: &str) -> Option<Credentials> {
        let ok = |s: &str| !s.is_empty() && !s.chars().any(char::is_control);
        (ok(user) && ok(password)).then(|| Credentials {
            user: user.to_owned(),
            password: password.to_owned(),
        })
    }

    /// The value of a `Basic` `Authorization` header.
    pub fn basic_header(&self) -> String {
        format!(
            "Basic {}",
            base64_encode(format!("{}:{}", self.user, self.password).as_bytes())
        )
    }
}

/// The environment variables (read through `var` so tests need no real
/// environment).
pub fn from_env(var: impl Fn(&str) -> Option<String>) -> Option<Credentials> {
    let user = var("BELLU_SCAN_REGISTRY_USER")?;
    let pass = var("BELLU_SCAN_REGISTRY_PASSWORD")?;
    Credentials::new(&user, &pass)
}

/// What the Docker config says about one registry.
#[derive(Debug, PartialEq, Eq)]
pub enum ConfigLookup {
    Found(Credentials),
    /// No entry for the registry.
    Missing,
    /// The registry is served by a credential helper, which is not run.
    HelperNotSupported,
    /// The file exists but could not be used (the text has no secret).
    Unusable(String),
}

/// The keys under which the config may name `registry`.
fn matches_key(key: &str, registry: &str) -> bool {
    let k = key
        .strip_prefix("https://")
        .or_else(|| key.strip_prefix("http://"))
        .unwrap_or(key);
    let k = k.split('/').next().unwrap_or(k).to_ascii_lowercase();
    if registry == "docker.io" {
        matches!(
            k.as_str(),
            "docker.io" | "index.docker.io" | "registry-1.docker.io" | "registry.hub.docker.com"
        )
    } else {
        k == registry
    }
}

/// Looks `registry` (as in `Reference::registry`) up in `<dir>/config.json`.
pub fn from_docker_config(dir: &Path, registry: &str) -> ConfigLookup {
    use std::io::Read;
    let path = dir.join("config.json");
    let mut text = String::new();
    match std::fs::File::open(&path) {
        Ok(f) => {
            if f.take(MAX_CONFIG + 1).read_to_string(&mut text).is_err() {
                return ConfigLookup::Unusable("cannot read the Docker config file".to_owned());
            }
        }
        Err(e) if e.kind() == std::io::ErrorKind::NotFound => return ConfigLookup::Missing,
        Err(_) => return ConfigLookup::Unusable("cannot open the Docker config file".to_owned()),
    }
    if text.len() as u64 > MAX_CONFIG {
        return ConfigLookup::Unusable("the Docker config file is too large".to_owned());
    }
    let Ok(v) = serde_json::from_str::<serde_json::Value>(&text) else {
        return ConfigLookup::Unusable("the Docker config file is not valid JSON".to_owned());
    };
    if let Some(auths) = v["auths"].as_object() {
        for (k, e) in auths {
            if !matches_key(k, registry) {
                continue;
            }
            if let Some(a) = e["auth"].as_str()
                && let Some(raw) = base64_decode(a.trim())
                && let Ok(s) = String::from_utf8(raw)
                && let Some((u, p)) = s.split_once(':')
                && let Some(c) = Credentials::new(u, p)
            {
                return ConfigLookup::Found(c);
            }
            if let (Some(u), Some(p)) = (e["username"].as_str(), e["password"].as_str())
                && let Some(c) = Credentials::new(u, p)
            {
                return ConfigLookup::Found(c);
            }
        }
    }
    let helper = v["credHelpers"]
        .as_object()
        .is_some_and(|m| m.keys().any(|k| matches_key(k, registry)))
        || v["credsStore"].as_str().is_some_and(|s| !s.is_empty());
    if helper {
        ConfigLookup::HelperNotSupported
    } else {
        ConfigLookup::Missing
    }
}

const B64: &[u8; 64] = b"ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";

pub(crate) fn base64_encode(data: &[u8]) -> String {
    let mut out = String::with_capacity(data.len().div_ceil(3) * 4);
    for c in data.chunks(3) {
        let n = (u32::from(c[0]) << 16)
            | (u32::from(*c.get(1).unwrap_or(&0)) << 8)
            | u32::from(*c.get(2).unwrap_or(&0));
        out.push(B64[(n >> 18) as usize & 63] as char);
        out.push(B64[(n >> 12) as usize & 63] as char);
        out.push(if c.len() > 1 {
            B64[(n >> 6) as usize & 63] as char
        } else {
            '='
        });
        out.push(if c.len() > 2 {
            B64[n as usize & 63] as char
        } else {
            '='
        });
    }
    out
}

pub(crate) fn base64_decode(text: &str) -> Option<Vec<u8>> {
    let t = text.trim_end_matches('=');
    let mut out = Vec::with_capacity(t.len() * 3 / 4);
    let (mut acc, mut bits) = (0u32, 0u32);
    for b in t.bytes() {
        let v = match b {
            b'A'..=b'Z' => b - b'A',
            b'a'..=b'z' => b - b'a' + 26,
            b'0'..=b'9' => b - b'0' + 52,
            b'+' | b'-' => 62,
            b'/' | b'_' => 63,
            _ => return None,
        };
        acc = (acc << 6) | u32::from(v);
        bits += 6;
        if bits >= 8 {
            bits -= 8;
            out.push((acc >> bits) as u8);
            acc &= (1 << bits) - 1;
        }
    }
    Some(out)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn base64_round_trip_and_known_values() {
        assert_eq!(base64_encode(b"user:pass"), "dXNlcjpwYXNz");
        assert_eq!(base64_encode(b"a"), "YQ==");
        assert_eq!(base64_decode("dXNlcjpwYXNz").unwrap(), b"user:pass");
        assert_eq!(base64_decode("YQ==").unwrap(), b"a");
        assert!(base64_decode("a$b").is_none());
        for n in 0..20u8 {
            let d: Vec<u8> = (0..n).collect();
            assert_eq!(base64_decode(&base64_encode(&d)).unwrap(), d);
        }
    }

    #[test]
    fn debug_never_shows_the_secret() {
        let c = Credentials::new("alice", "hunter2").unwrap();
        let shown = format!("{c:?}");
        assert!(
            !shown.contains("alice") && !shown.contains("hunter2"),
            "{shown}"
        );
        assert_eq!(
            c.basic_header(),
            format!("Basic {}", base64_encode(b"alice:hunter2"))
        );
        assert!(Credentials::new("", "x").is_none());
        assert!(Credentials::new("a", "x\ny").is_none());
    }

    #[test]
    fn env_needs_both_variables() {
        let both = |k: &str| match k {
            "BELLU_SCAN_REGISTRY_USER" => Some("u".to_owned()),
            "BELLU_SCAN_REGISTRY_PASSWORD" => Some("p".to_owned()),
            _ => None,
        };
        assert!(from_env(both).is_some());
        assert!(from_env(|k| (k == "BELLU_SCAN_REGISTRY_USER").then(|| "u".to_owned())).is_none());
    }

    #[test]
    fn docker_config_auth_entries_and_helpers() {
        let d = std::env::temp_dir().join(format!("bs-creds-{}", std::process::id()));
        let _ = std::fs::remove_dir_all(&d);
        std::fs::create_dir_all(&d).unwrap();
        assert_eq!(from_docker_config(&d, "ghcr.io"), ConfigLookup::Missing);
        let auth = base64_encode(b"bob:s3cret");
        std::fs::write(
            d.join("config.json"),
            format!(
                r#"{{"auths":{{"https://index.docker.io/v1/":{{"auth":"{auth}"}},"ghcr.io":{{"username":"gh","password":"tok"}},"other.io":{{}}}},"credHelpers":{{"ecr.example.com":"ecr-login"}}}}"#
            ),
        )
        .unwrap();
        let hub = from_docker_config(&d, "docker.io");
        assert!(
            matches!(&hub, ConfigLookup::Found(c) if c.basic_header() == format!("Basic {auth}"))
        );
        let gh = from_docker_config(&d, "ghcr.io");
        assert!(
            matches!(&gh, ConfigLookup::Found(c) if *c == Credentials::new("gh", "tok").unwrap())
        );
        assert_eq!(
            from_docker_config(&d, "ecr.example.com"),
            ConfigLookup::HelperNotSupported
        );
        assert_eq!(from_docker_config(&d, "quay.io"), ConfigLookup::Missing);
        std::fs::write(d.join("config.json"), "{ not json").unwrap();
        assert!(matches!(
            from_docker_config(&d, "ghcr.io"),
            ConfigLookup::Unusable(_)
        ));
        let _ = std::fs::remove_dir_all(&d);
    }
}
