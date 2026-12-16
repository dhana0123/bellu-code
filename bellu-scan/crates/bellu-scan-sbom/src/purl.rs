//! Package URL builder and parser (Req 12.4, 12.9).
//!
//! A [`Purl`] is built from an ecosystem (purl type), a package name as the
//! ecosystem writes it (`@babel/core`, `org.apache:commons-lang3`,
//! `github.com/pkg/errors`) and an optional version. Parsing the printed form
//! returns the same type, name and version.
use std::collections::BTreeMap;
use std::fmt;

/// A parsed or built Package URL.
#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Hash)]
pub struct Purl {
    ty: String,
    namespace: Option<String>,
    name: String,
    version: Option<String>,
    qualifiers: BTreeMap<String, String>,
    subpath: Option<String>,
}

/// Why a string is not a valid Package URL.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum PurlError {
    MissingScheme,
    EmptyType,
    BadType(String),
    EmptyName,
    BadEscape(String),
    NotUtf8,
}

impl fmt::Display for PurlError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            PurlError::MissingScheme => f.write_str("purl does not start with `pkg:`"),
            PurlError::EmptyType => f.write_str("purl has no type"),
            PurlError::BadType(t) => write!(f, "purl type {t:?} has invalid characters"),
            PurlError::EmptyName => f.write_str("purl has no name"),
            PurlError::BadEscape(s) => write!(f, "invalid percent escape in {s:?}"),
            PurlError::NotUtf8 => f.write_str("percent-decoded purl part is not UTF-8"),
        }
    }
}

impl std::error::Error for PurlError {}

/// Types whose name is `namespace/name` with the last `/` as separator.
fn splits_on_slash(ty: &str) -> bool {
    matches!(
        ty,
        "npm"
            | "golang"
            | "composer"
            | "github"
            | "bitbucket"
            | "swift"
            | "docker"
            | "huggingface"
            | "generic"
            | "portage"
    )
}

/// Type-specific normalization of the name (purl spec, "pypi").
fn normalize_name(ty: &str, name: &str) -> String {
    if ty == "pypi" {
        name.to_ascii_lowercase().replace('_', "-")
    } else {
        name.to_owned()
    }
}

impl Purl {
    /// Builds a Purl from the type, the package name as the ecosystem writes
    /// it and an optional version (`None` or an empty string: no version).
    ///
    /// Returns `None` when the name is empty.
    pub fn new(ty: &str, full_name: &str, version: Option<&str>) -> Option<Purl> {
        let ty = ty.to_ascii_lowercase();
        let full_name = full_name.trim();
        let (namespace, name) = if ty == "maven" {
            match full_name.split_once(':') {
                Some((g, a)) => (Some(g.to_owned()), a.to_owned()),
                None => (None, full_name.to_owned()),
            }
        } else if splits_on_slash(&ty) {
            match full_name.rsplit_once('/') {
                Some((ns, n)) if !ns.is_empty() => (Some(ns.to_owned()), n.to_owned()),
                _ => (None, full_name.to_owned()),
            }
        } else {
            (None, full_name.to_owned())
        };
        if name.is_empty() {
            return None;
        }
        let name = normalize_name(&ty, &name);
        let version = version.filter(|v| !v.is_empty()).map(str::to_owned);
        Some(Purl {
            ty,
            namespace,
            name,
            version,
            qualifiers: BTreeMap::new(),
            subpath: None,
        })
    }

    /// Adds a qualifier (key lower-cased; an empty value is dropped).
    #[must_use]
    pub fn with_qualifier(mut self, key: &str, value: &str) -> Purl {
        if !value.is_empty() {
            self.qualifiers
                .insert(key.to_ascii_lowercase(), value.to_owned());
        }
        self
    }

    /// Sets the subpath (`#a/b`); an empty value is dropped.
    #[must_use]
    pub fn with_subpath(mut self, sub: &str) -> Purl {
        let sub = sub.trim_matches('/');
        self.subpath = (!sub.is_empty()).then(|| sub.to_owned());
        self
    }

    /// Sets the version (an empty value removes it).
    #[must_use]
    pub fn with_version(mut self, version: &str) -> Purl {
        self.version = (!version.is_empty()).then(|| version.to_owned());
        self
    }
    pub fn ty(&self) -> &str {
        &self.ty
    }

    pub fn version(&self) -> Option<&str> {
        self.version.as_deref()
    }

    pub fn qualifiers(&self) -> &BTreeMap<String, String> {
        &self.qualifiers
    }

    /// The package name the way the ecosystem writes it: `ns/name`, or
    /// `group:artifact` for Maven.
    pub fn full_name(&self) -> String {
        match &self.namespace {
            None => self.name.clone(),
            Some(ns) if self.ty == "maven" => format!("{ns}:{}", self.name),
            Some(ns) => format!("{ns}/{}", self.name),
        }
    }

    /// Parses a Package URL string.
    pub fn parse(s: &str) -> Result<Purl, PurlError> {
        let rest = s
            .strip_prefix("pkg:")
            .or_else(|| s.strip_prefix("PKG:"))
            .ok_or(PurlError::MissingScheme)?;
        let rest = rest.trim_start_matches('/');
        let (rest, subpath) = match rest.split_once('#') {
            Some((r, sp)) => (r, Some(sp)),
            None => (rest, None),
        };
        let (rest, query) = match rest.split_once('?') {
            Some((r, q)) => (r, Some(q)),
            None => (rest, None),
        };
        let (ty, path) = rest.split_once('/').ok_or(PurlError::EmptyType)?;
        let ty = ty.to_ascii_lowercase();
        if ty.is_empty() {
            return Err(PurlError::EmptyType);
        }
        if !ty.bytes().all(|b| {
            b.is_ascii_lowercase() || b.is_ascii_digit() || matches!(b, b'.' | b'+' | b'-')
        }) {
            return Err(PurlError::BadType(ty));
        }
        // The version separator is the last `@`; scope `@` is escaped as %40.
        let (path, version) = match path.rsplit_once('@') {
            Some((p, v)) => (p, Some(decode(v)?)),
            None => (path, None),
        };
        let mut segs: Vec<&str> = path.split('/').filter(|s| !s.is_empty()).collect();
        let name = segs.pop().ok_or(PurlError::EmptyName)?;
        let name = decode(name)?;
        let mut ns_parts = Vec::with_capacity(segs.len());
        for seg in segs {
            ns_parts.push(decode(seg)?);
        }
        let namespace = if ns_parts.is_empty() {
            None
        } else {
            Some(ns_parts.join("/"))
        };
        let mut qualifiers = BTreeMap::new();
        if let Some(q) = query {
            for pair in q.split('&') {
                if let Some((k, v)) = pair.split_once('=') {
                    let v = decode(v)?;
                    if !v.is_empty() {
                        qualifiers.insert(k.to_ascii_lowercase(), v);
                    }
                }
            }
        }
        let subpath = match subpath {
            Some(sp) => Some(decode(sp)?),
            None => None,
        };
        Ok(Purl {
            ty,
            namespace,
            name,
            version: version.filter(|v| !v.is_empty()),
            qualifiers,
            subpath,
        })
    }
}

impl fmt::Display for Purl {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(f, "pkg:{}/", self.ty)?;
        if let Some(ns) = &self.namespace {
            for seg in ns.split('/') {
                write!(f, "{}/", encode(seg))?;
            }
        }
        f.write_str(&encode(&self.name))?;
        if let Some(v) = &self.version {
            write!(f, "@{}", encode(v))?;
        }
        if !self.qualifiers.is_empty() {
            let q: Vec<String> = self
                .qualifiers
                .iter()
                .map(|(k, v)| format!("{k}={}", encode(v)))
                .collect();
            write!(f, "?{}", q.join("&"))?;
        }
        if let Some(sp) = &self.subpath {
            let enc: Vec<String> = sp.split('/').map(encode).collect();
            write!(f, "#{}", enc.join("/"))?;
        }
        Ok(())
    }
}

/// Percent-encodes everything except unreserved characters.
fn encode(s: &str) -> String {
    const HEX: &[u8; 16] = b"0123456789ABCDEF";
    let mut out = String::with_capacity(s.len());
    for b in s.bytes() {
        if b.is_ascii_alphanumeric() || matches!(b, b'.' | b'-' | b'_' | b'~') {
            out.push(char::from(b));
        } else {
            out.push('%');
            out.push(char::from(HEX[usize::from(b >> 4)]));
            out.push(char::from(HEX[usize::from(b & 0xf)]));
        }
    }
    out
}

fn decode(s: &str) -> Result<String, PurlError> {
    let bytes = s.as_bytes();
    let mut out = Vec::with_capacity(bytes.len());
    let mut i = 0;
    while i < bytes.len() {
        if bytes[i] == b'%' {
            let hex = bytes
                .get(i + 1..i + 3)
                .and_then(|h| std::str::from_utf8(h).ok())
                .and_then(|h| u8::from_str_radix(h, 16).ok())
                .ok_or_else(|| PurlError::BadEscape(s.to_owned()))?;
            out.push(hex);
            i += 3;
        } else {
            out.push(bytes[i]);
            i += 1;
        }
    }
    String::from_utf8(out).map_err(|_| PurlError::NotUtf8)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn builds_scoped_npm() {
        let p = Purl::new("npm", "@babel/core", Some("7.1.0")).unwrap();
        assert_eq!(p.to_string(), "pkg:npm/%40babel/core@7.1.0");
        assert_eq!(p.full_name(), "@babel/core");
    }

    #[test]
    fn builds_maven_and_golang() {
        let p = Purl::new("maven", "org.apache:commons-lang3", Some("3.12.0")).unwrap();
        assert_eq!(p.to_string(), "pkg:maven/org.apache/commons-lang3@3.12.0");
        let g = Purl::new("golang", "github.com/pkg/errors", Some("v0.9.1")).unwrap();
        assert_eq!(g.to_string(), "pkg:golang/github.com/pkg/errors@v0.9.1");
    }

    #[test]
    fn pypi_is_normalized() {
        let p = Purl::new("pypi", "Foo_Bar", Some("1.0")).unwrap();
        assert_eq!(p.full_name(), "foo-bar");
    }

    #[test]
    fn range_versions_round_trip() {
        let p = Purl::new("pypi", "foo", Some(">=1.0,<2 ")).unwrap();
        let q = Purl::parse(&p.to_string()).unwrap();
        assert_eq!(q.version(), Some(">=1.0,<2 "));
    }

    #[test]
    fn rejects_bad_input() {
        assert_eq!(Purl::parse("npm/foo"), Err(PurlError::MissingScheme));
        assert!(Purl::parse("pkg:npm/").is_err());
        assert!(Purl::parse("pkg:npm/a%zz").is_err());
        assert!(Purl::new("npm", "", None).is_none());
    }
}
