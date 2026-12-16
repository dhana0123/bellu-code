//! CPE 2.3 from a small curated vendor/product table (Req 12.5, 12.6).
//!
//! No NVD dictionary and no guessing: a package that is not in the table has
//! no CPE.

/// (purl type, package name, vendor, product)
const TABLE: &[(&str, &str, &str, &str)] = &[
    ("npm", "lodash", "lodash", "lodash"),
    ("npm", "express", "expressjs", "express"),
    ("npm", "jquery", "jquery", "jquery"),
    ("pypi", "django", "djangoproject", "django"),
    ("pypi", "flask", "palletsprojects", "flask"),
    ("pypi", "pillow", "python", "pillow"),
    ("pypi", "jinja2", "palletsprojects", "jinja"),
    (
        "maven",
        "org.apache.logging.log4j:log4j-core",
        "apache",
        "log4j",
    ),
    (
        "maven",
        "org.springframework:spring-core",
        "vmware",
        "spring_framework",
    ),
    (
        "maven",
        "org.springframework:spring-webmvc",
        "vmware",
        "spring_framework",
    ),
    ("gem", "rails", "rubyonrails", "rails"),
    ("composer", "symfony/symfony", "sensiolabs", "symfony"),
    ("composer", "laravel/framework", "laravel", "framework"),
    ("nuget", "newtonsoft.json", "newtonsoft", "json.net"),
];

/// Escapes the characters CPE 2.3 formatted strings treat specially.
fn escape(s: &str) -> String {
    let mut out = String::with_capacity(s.len());
    for c in s.chars() {
        if c.is_ascii_alphanumeric() || matches!(c, '_' | '-' | '.') {
            out.push(c);
        } else if c.is_ascii_graphic() {
            out.push('\\');
            out.push(c);
        } else {
            return String::new();
        }
    }
    out
}

/// The CPE 2.3 string for a pinned package, or `None` when the table has no
/// entry for it or the version is empty.
pub fn cpe_for(ty: &str, name: &str, version: &str) -> Option<String> {
    if version.is_empty() {
        return None;
    }
    let lname = name.to_ascii_lowercase();
    let (_, _, vendor, product) = TABLE.iter().find(|(t, n, _, _)| *t == ty && *n == lname)?;
    let v = escape(version);
    if v.is_empty() {
        return None;
    }
    Some(format!("cpe:2.3:a:{vendor}:{product}:{v}:*:*:*:*:*:*:*"))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn known_and_unknown() {
        assert_eq!(
            cpe_for("npm", "lodash", "4.17.20").as_deref(),
            Some("cpe:2.3:a:lodash:lodash:4.17.20:*:*:*:*:*:*:*")
        );
        assert_eq!(cpe_for("npm", "left-pad", "1.0.0"), None);
        assert_eq!(cpe_for("npm", "lodash", ""), None);
    }

    #[test]
    fn escapes_version() {
        let c = cpe_for("pypi", "django", "1.0+x").unwrap();
        assert!(c.contains("1.0\\+x"));
    }
}
