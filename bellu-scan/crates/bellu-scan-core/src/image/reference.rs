//! Image references: `[registry/]repository[:tag][@digest]` (task 21.48).
//!
//! The rules follow what registries and the Docker CLI accept, in a strict
//! form: the text is limited to a small character set so it can be placed in
//! a URL path or a daemon API path without escaping. A reference is parsed
//! once and never rebuilt from pieces that could carry other characters.
use std::fmt;

/// Longest reference accepted.
const MAX_REFERENCE: usize = 512;
/// The registry host a short name without a registry resolves to.
pub const DOCKER_HUB: &str = "docker.io";
/// The API host of Docker Hub.
const DOCKER_HUB_API: &str = "registry-1.docker.io";

/// A parsed image reference.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Reference {
    /// The registry as named (lower case, may include `:port`);
    /// `docker.io` for a short name.
    pub registry: String,
    /// The repository path, `library/` added on Docker Hub when it was a
    /// single name.
    pub repository: String,
    /// The tag; `latest` when neither a tag nor a digest was given.
    pub tag: Option<String>,
    /// The digest (`algorithm:hex`).
    pub digest: Option<String>,
}

fn is_host_char(c: char) -> bool {
    c.is_ascii_alphanumeric() || c == '.' || c == '-'
}

fn valid_host(host: &str) -> bool {
    let (name, port) = match host.rsplit_once(':') {
        Some((n, p)) => (n, Some(p)),
        None => (host, None),
    };
    let port_ok = port.is_none_or(|p| {
        !p.is_empty() && p.len() <= 5 && p.bytes().all(|b| b.is_ascii_digit()) && p != "0"
    });
    port_ok
        && !name.is_empty()
        && name.len() <= 253
        && name.chars().all(is_host_char)
        && !name.starts_with(['.', '-'])
        && !name.ends_with(['.', '-'])
        && !name.contains("..")
}

fn valid_component(c: &str) -> bool {
    !c.is_empty()
        && c.bytes().all(|b| {
            b.is_ascii_lowercase() || b.is_ascii_digit() || matches!(b, b'.' | b'_' | b'-')
        })
        && !c.starts_with(['.', '_', '-'])
        && !c.ends_with(['.', '_', '-'])
}

fn valid_tag(t: &str) -> bool {
    let mut it = t.bytes();
    t.len() <= 128
        && it
            .next()
            .is_some_and(|b| b.is_ascii_alphanumeric() || b == b'_')
        && it.all(|b| b.is_ascii_alphanumeric() || matches!(b, b'_' | b'.' | b'-'))
}

fn valid_digest(d: &str) -> bool {
    d.split_once(':').is_some_and(|(a, h)| {
        !a.is_empty()
            && a.bytes()
                .all(|b| b.is_ascii_lowercase() || b.is_ascii_digit())
            && h.len() >= 32
            && h.len() <= 128
            && h.bytes()
                .all(|b| b.is_ascii_digit() || (b'a'..=b'f').contains(&b))
    })
}

/// Whether `t` is a valid image tag.
pub fn is_valid_tag(t: &str) -> bool {
    valid_tag(t)
}

impl Reference {
    /// Parses `text`. The error says what is wrong, without echoing more of
    /// the text than the reference itself.
    pub fn parse(text: &str) -> Result<Reference, String> {
        let text = text.trim();
        if text.is_empty() {
            return Err("the image reference is empty".to_owned());
        }
        if text.len() > MAX_REFERENCE {
            return Err("the image reference is too long".to_owned());
        }
        if !text
            .chars()
            .all(|c| c.is_ascii_alphanumeric() || matches!(c, '.' | '_' | '-' | '/' | ':' | '@'))
        {
            return Err(
                "the image reference has a character that is not allowed (letters, digits and . _ - / : @ only)"
                    .to_owned(),
            );
        }
        let (name_tag, digest) = match text.split_once('@') {
            Some((n, d)) => {
                if !valid_digest(d) {
                    return Err("the digest in the image reference is not valid".to_owned());
                }
                (n, Some(d.to_owned()))
            }
            None => (text, None),
        };
        // The tag follows the last colon of the last path component.
        let last_slash = name_tag.rfind('/').map_or(0, |i| i + 1);
        let (name, tag) = match name_tag[last_slash..].rfind(':') {
            Some(i) => {
                let at = last_slash + i;
                let t = &name_tag[at + 1..];
                if !valid_tag(t) {
                    return Err("the tag in the image reference is not valid".to_owned());
                }
                (&name_tag[..at], Some(t.to_owned()))
            }
            None => (name_tag, None),
        };
        let (registry, path) = match name.split_once('/') {
            Some((first, rest))
                if first.contains(['.', ':']) || first.eq_ignore_ascii_case("localhost") =>
            {
                (first.to_ascii_lowercase(), rest)
            }
            _ => (DOCKER_HUB.to_owned(), name),
        };
        if !valid_host(&registry) {
            return Err("the registry host in the image reference is not valid".to_owned());
        }
        let registry = if registry == "index.docker.io" || registry == "registry-1.docker.io" {
            DOCKER_HUB.to_owned()
        } else {
            registry
        };
        let mut repository = path.to_owned();
        if registry == DOCKER_HUB && !repository.contains('/') {
            repository = format!("library/{repository}");
        }
        if repository.is_empty() || !repository.split('/').all(valid_component) {
            return Err("the repository in the image reference is not valid".to_owned());
        }
        let tag = match (&tag, &digest) {
            (None, None) => Some("latest".to_owned()),
            _ => tag,
        };
        Ok(Reference {
            registry,
            repository,
            tag,
            digest,
        })
    }

    /// The host (and port) to connect to.
    pub fn api_host(&self) -> &str {
        if self.registry == DOCKER_HUB {
            DOCKER_HUB_API
        } else {
            &self.registry
        }
    }

    /// What to ask the manifest endpoint for: the digest when there is one.
    pub fn manifest_ref(&self) -> &str {
        self.digest
            .as_deref()
            .or(self.tag.as_deref())
            .unwrap_or("latest")
    }
}

impl fmt::Display for Reference {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(f, "{}/{}", self.registry, self.repository)?;
        if let Some(t) = &self.tag {
            write!(f, ":{t}")?;
        }
        if let Some(d) = &self.digest {
            write!(f, "@{d}")?;
        }
        Ok(())
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn p(s: &str) -> Reference {
        Reference::parse(s).unwrap_or_else(|e| panic!("{s}: {e}"))
    }

    #[test]
    fn short_names_resolve_to_docker_hub() {
        let r = p("nginx");
        assert_eq!(
            (r.registry.as_str(), r.repository.as_str(), r.tag.as_deref()),
            ("docker.io", "library/nginx", Some("latest"))
        );
        assert_eq!(r.api_host(), "registry-1.docker.io");
        assert_eq!(p("grafana/grafana:10.0").repository, "grafana/grafana");
        assert_eq!(p("index.docker.io/library/debian:12").registry, "docker.io");
    }

    #[test]
    fn registry_port_tag_and_digest() {
        let d = format!("sha256:{}", "a".repeat(64));
        let r = p(&format!("Localhost:5000/team/app:v1@{d}"));
        assert_eq!(r.registry, "localhost:5000");
        assert_eq!(r.repository, "team/app");
        assert_eq!(r.tag.as_deref(), Some("v1"));
        assert_eq!(r.manifest_ref(), d);
        let r = p(&format!("ghcr.io/o/r@{d}"));
        assert_eq!(r.tag, None);
        assert_eq!(r.to_string(), format!("ghcr.io/o/r@{d}"));
        // A colon in the registry is a port, not a tag.
        let r = p("registry.local:5000/app");
        assert_eq!(
            (r.registry.as_str(), r.tag.as_deref()),
            ("registry.local:5000", Some("latest"))
        );
    }

    #[test]
    fn rejects_what_cannot_be_a_reference() {
        for bad in [
            "",
            "a b",
            "UPPER/case",
            "x/../y",
            "x//y",
            "http://x/y",
            "user@host/x",
            "a:b:c",
            "a@sha256:zz",
            "a:",
            "-a",
            "host:0/x",
            "a/b?c=d",
            "a\nb",
        ] {
            assert!(Reference::parse(bad).is_err(), "{bad:?}");
        }
    }
}
