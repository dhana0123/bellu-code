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

#[cfg(test)]
mod tests {
    use super::query_purl;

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
}
