//! Query purls: the only identifier that leaves the machine (Req 14.6).

/// The canonical query purl, `pkg:<type>/<namespace>/<name>@<version>`.
///
/// Qualifiers (which can name a private registry) and the subpath are
/// removed. Returns `None` for text that is not a versioned purl. The result
/// is the Advisory_Cache key.
pub fn query_purl(purl: &str) -> Option<String> {
    let rest = purl.trim().strip_prefix("pkg:")?;
    let rest = rest.split('#').next().unwrap_or(rest);
    let rest = rest.split('?').next().unwrap_or(rest);
    let (name, version) = rest.rsplit_once('@')?;
    if name.is_empty() || version.is_empty() || !name.contains('/') {
        return None;
    }
    if rest.chars().any(|c| c.is_control() || c.is_whitespace()) {
        return None;
    }
    Some(format!("pkg:{rest}"))
}

/// The percent-decoded value of qualifier `key` in `purl`, if present and non-empty.
pub(crate) fn qualifier(purl: &str, key: &str) -> Option<String> {
    let rest = purl.trim().split('#').next()?;
    let (_, query) = rest.split_once('?')?;
    query.split('&').find_map(|kv| {
        let (k, v) = kv.split_once('=')?;
        if !k.eq_ignore_ascii_case(key) {
            return None;
        }
        let v = decode(v);
        (!v.is_empty() && v.len() <= 256).then_some(v)
    })
}

fn decode(s: &str) -> String {
    let b = s.as_bytes();
    let mut out = Vec::with_capacity(b.len());
    let mut i = 0;
    while i < b.len() {
        let hex = |c: u8| (c as char).to_digit(16);
        if b[i] == b'%'
            && i + 2 < b.len()
            && let (Some(h), Some(l)) = (hex(b[i + 1]), hex(b[i + 2]))
        {
            out.push((h * 16 + l) as u8);
            i += 3;
        } else {
            out.push(b[i]);
            i += 1;
        }
    }
    String::from_utf8_lossy(&out).into_owned()
}

/// `purl` with its package name replaced by `name`, percent-encoded. `None` when the
/// purl has no `type/name@version` shape.
pub(crate) fn with_name(purl: &str, name: &str) -> Option<String> {
    let rest = purl.trim().strip_prefix("pkg:")?;
    let (path, tail) = match rest.find(['?', '#']) {
        Some(i) => rest.split_at(i),
        None => (rest, ""),
    };
    let (before_ver, version) = path.rsplit_once('@')?;
    let (prefix, _) = before_ver.rsplit_once('/')?;
    let mut enc = String::new();
    for b in name.bytes() {
        if b.is_ascii_alphanumeric() || matches!(b, b'.' | b'-' | b'_') {
            enc.push(b as char);
        } else {
            enc.push_str(&format!("%{b:02X}"));
        }
    }
    Some(format!("pkg:{prefix}/{enc}@{version}{tail}"))
}

#[cfg(test)]
mod tests {
    use super::{qualifier, query_purl, with_name};

    #[test]
    fn strips_qualifiers_and_subpath() {
        assert_eq!(
            query_purl("pkg:maven/org.x/y@1.0?repository_url=https://corp.example/m#sub/path"),
            Some("pkg:maven/org.x/y@1.0".to_owned())
        );
    }

    #[test]
    fn rejects_unversioned_and_foreign_text() {
        assert_eq!(query_purl("pkg:npm/lodash"), None);
        assert_eq!(query_purl("pkg:npm/lodash@"), None);
        assert_eq!(query_purl("/home/me/secret@1"), None);
        assert_eq!(query_purl("pkg:npm/a b@1"), None);
    }

    #[test]
    fn keeps_scoped_names() {
        assert_eq!(
            query_purl("pkg:npm/%40scope/n@1.2.3"),
            Some("pkg:npm/%40scope/n@1.2.3".to_owned())
        );
    }

    #[test]
    fn reads_qualifiers_and_swaps_the_name() {
        let p = "pkg:deb/debian/libssl3@3.0.11-1?arch=amd64&distro=debian-12&upstream=openssl%20(3.0.11-1)";
        assert_eq!(qualifier(p, "distro").as_deref(), Some("debian-12"));
        assert_eq!(
            qualifier(p, "upstream").as_deref(),
            Some("openssl (3.0.11-1)")
        );
        assert_eq!(qualifier(p, "epoch"), None);
        assert_eq!(qualifier("pkg:deb/debian/x@1", "distro"), None);
        assert_eq!(
            with_name(p, "g++").map(|s| query_purl(&s)),
            Some(Some("pkg:deb/debian/g%2B%2B@3.0.11-1".to_owned()))
        );
        assert_eq!(with_name("pkg:npm/x", "y"), None);
    }
}
