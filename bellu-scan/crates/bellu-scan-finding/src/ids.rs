//! Line-independent fingerprint and Stable_ID (Requirement 2.11–2.13, 9.3).
//!
//! ```text
//! stable_id   = hex(sha256(kind ‖ 0x00 ‖ rule_id ‖ 0x00 ‖ file ‖ 0x00 ‖ fingerprint))
//! fingerprint = hex(sha256(rule_id ‖ 0x00 ‖ file ‖ 0x00 ‖ key ‖ 0x00 ‖ description))
//!   key = normalize_ws(snippet)            for ordinary evidence
//!   key = hex(sha256(secret_value))        for secrets, so the value never enters the id
//! fingerprint = hex(sha256(purl ‖ 0x00 ‖ advisory_group))  for sbom/vulnerability
//! ```
//!
//! Fields are separated by a NUL byte so that `("ab", "c")` and `("a", "bc")`
//! hash differently. No line number is hashed, so a Finding that moves to
//! another line with unchanged evidence keeps its Stable_ID.

use sha2::{Digest, Sha256};

use crate::kind::Kind;
use crate::location::RelPath;
use crate::text::normalize_ws;

/// What a Finding's fingerprint is computed from.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum FingerprintSource<'a> {
    /// Matched source text; whitespace is normalized before hashing.
    Snippet(&'a str),
    /// A secret value; only its SHA-256 digest is hashed.
    Secret(&'a str),
    /// A package (sbom) or a package/advisory pair (vulnerability). The
    /// advisory group is the id that groups aliases of one advisory.
    Package {
        purl: &'a str,
        advisory_group: Option<&'a str>,
    },
}

/// Lowercase hex encoding.
pub fn to_hex(bytes: &[u8]) -> String {
    const DIGITS: &[u8; 16] = b"0123456789abcdef";
    let mut s = String::with_capacity(bytes.len() * 2);
    for b in bytes {
        s.push(DIGITS[usize::from(b >> 4)] as char);
        s.push(DIGITS[usize::from(b & 0x0f)] as char);
    }
    s
}

/// `hex(sha256(data))`.
pub fn sha256_hex(data: &[u8]) -> String {
    to_hex(&Sha256::digest(data))
}

fn hash_fields(fields: &[&[u8]]) -> String {
    let mut h = Sha256::new();
    for (i, f) in fields.iter().enumerate() {
        if i > 0 {
            h.update([0u8]);
        }
        h.update(f);
    }
    to_hex(&h.finalize())
}

/// The line-independent evidence fingerprint (64 lowercase hex characters).
pub fn fingerprint(
    rule_id: &str,
    file: &RelPath,
    description: &str,
    source: FingerprintSource<'_>,
) -> String {
    match source {
        FingerprintSource::Snippet(snippet) => {
            let key = normalize_ws(snippet);
            hash_fields(&[
                rule_id.as_bytes(),
                file.as_str().as_bytes(),
                key.as_bytes(),
                description.as_bytes(),
            ])
        }
        FingerprintSource::Secret(value) => {
            let key = sha256_hex(value.as_bytes());
            hash_fields(&[
                rule_id.as_bytes(),
                file.as_str().as_bytes(),
                key.as_bytes(),
                description.as_bytes(),
            ])
        }
        FingerprintSource::Package {
            purl,
            advisory_group,
        } => hash_fields(&[purl.as_bytes(), advisory_group.unwrap_or("").as_bytes()]),
    }
}

/// The evidence fingerprint used as the dedupe key (Requirement 3.4): it
/// depends only on the evidence, not on the rule, file, description or
/// Engine, so two Engines (or rules) that report the same evidence get the
/// same value. A domain label keeps the three sources apart, so a snippet
/// that happens to equal a secret's digest does not collide with it.
///
/// ```text
/// snippet: hex(sha256("snippet" ‖ 0x00 ‖ normalize_ws(snippet)))
/// secret:  hex(sha256("secret"  ‖ 0x00 ‖ hex(sha256(value))))
/// package: hex(sha256("package" ‖ 0x00 ‖ purl ‖ 0x00 ‖ advisory_group))
/// ```
pub fn evidence_fingerprint(source: FingerprintSource<'_>) -> String {
    match source {
        FingerprintSource::Snippet(snippet) => {
            hash_fields(&[b"snippet", normalize_ws(snippet).as_bytes()])
        }
        FingerprintSource::Secret(value) => {
            hash_fields(&[b"secret", sha256_hex(value.as_bytes()).as_bytes()])
        }
        FingerprintSource::Package {
            purl,
            advisory_group,
        } => hash_fields(&[
            b"package",
            purl.as_bytes(),
            advisory_group.unwrap_or("").as_bytes(),
        ]),
    }
}

/// The Stable_ID (64 lowercase hex characters).
pub fn stable_id(kind: Kind, rule_id: &str, file: &RelPath, fingerprint: &str) -> String {
    hash_fields(&[
        kind.as_str().as_bytes(),
        rule_id.as_bytes(),
        file.as_str().as_bytes(),
        fingerprint.as_bytes(),
    ])
}

/// True when `s` has the Stable_ID form: 64 lowercase hex characters.
pub fn is_stable_id(s: &str) -> bool {
    s.len() == 64 && s.bytes().all(|b| matches!(b, b'0'..=b'9' | b'a'..=b'f'))
}

#[cfg(test)]
mod tests {
    use super::*;

    fn p(s: &str) -> RelPath {
        RelPath::parse(s).unwrap()
    }

    #[test]
    fn sha256_known_vector() {
        assert_eq!(
            sha256_hex(b"abc"),
            "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
        );
    }

    #[test]
    fn stable_id_matches_formula() {
        let file = p("src/a.py");
        let fp = fingerprint("r1", &file, "desc", FingerprintSource::Snippet("x  =  1"));
        let expected_fp = sha256_hex(b"r1\0src/a.py\0x = 1\0desc");
        assert_eq!(fp, expected_fp);
        let id = stable_id(Kind::Code, "r1", &file, &fp);
        assert_eq!(
            id,
            sha256_hex(format!("code\0r1\0src/a.py\0{fp}").as_bytes())
        );
        assert!(is_stable_id(&id));
    }

    #[test]
    fn whitespace_changes_keep_fingerprint() {
        let file = p("a.js");
        let a = fingerprint("r", &file, "d", FingerprintSource::Snippet("eval( x )"));
        let b = fingerprint(
            "r",
            &file,
            "d",
            FingerprintSource::Snippet("\teval(  x\n)  "),
        );
        assert_eq!(a, b);
        let c = fingerprint("r", &file, "d", FingerprintSource::Snippet("eval(x)"));
        assert_ne!(
            a, c,
            "removing whitespace inside a token boundary changes the snippet"
        );
    }

    #[test]
    fn each_input_changes_the_id() {
        let file = p("a");
        let base = fingerprint("r", &file, "d", FingerprintSource::Snippet("s"));
        assert_ne!(
            base,
            fingerprint("r2", &file, "d", FingerprintSource::Snippet("s"))
        );
        assert_ne!(
            base,
            fingerprint("r", &p("b"), "d", FingerprintSource::Snippet("s"))
        );
        assert_ne!(
            base,
            fingerprint("r", &file, "d2", FingerprintSource::Snippet("s"))
        );
        assert_ne!(
            base,
            fingerprint("r", &file, "d", FingerprintSource::Snippet("t"))
        );
        assert_ne!(
            stable_id(Kind::Code, "r", &file, &base),
            stable_id(Kind::Secret, "r", &file, &base)
        );
    }

    #[test]
    fn separator_prevents_field_shifting() {
        let a = fingerprint("ab", &p("c"), "d", FingerprintSource::Snippet("s"));
        let b = fingerprint("a", &p("bc"), "d", FingerprintSource::Snippet("s"));
        assert_ne!(a, b);
    }

    #[test]
    fn secret_fingerprint_uses_value_hash_only() {
        let file = p(".env");
        let value = "AKIAIOSFODNN7EXAMPLE";
        let fp = fingerprint("aws", &file, "d", FingerprintSource::Secret(value));
        let expected =
            sha256_hex(format!("aws\0.env\0{}\0d", sha256_hex(value.as_bytes())).as_bytes());
        assert_eq!(fp, expected);
        // Differs from hashing the value as a plain snippet.
        assert_ne!(
            fp,
            fingerprint("aws", &file, "d", FingerprintSource::Snippet(value))
        );
        let id = stable_id(Kind::Secret, "aws", &file, &fp);
        assert!(!id.contains(value) && !fp.contains(value));
    }

    #[test]
    fn package_fingerprint_uses_purl_and_group() {
        let file = p("package-lock.json");
        let a = fingerprint(
            "GHSA-x",
            &file,
            "one text",
            FingerprintSource::Package {
                purl: "pkg:npm/lodash@4.17.0",
                advisory_group: Some("CVE-1"),
            },
        );
        let b = fingerprint(
            "GHSA-x",
            &file,
            "other text",
            FingerprintSource::Package {
                purl: "pkg:npm/lodash@4.17.0",
                advisory_group: Some("CVE-1"),
            },
        );
        assert_eq!(
            a, b,
            "advisory text from another source does not change the id"
        );
        assert_eq!(a, sha256_hex(b"pkg:npm/lodash@4.17.0\0CVE-1"));
        let none = fingerprint(
            "r",
            &file,
            "",
            FingerprintSource::Package {
                purl: "pkg:npm/lodash@4.17.0",
                advisory_group: None,
            },
        );
        assert_eq!(none, sha256_hex(b"pkg:npm/lodash@4.17.0\0"));
    }

    #[test]
    fn evidence_fingerprint_ignores_rule_file_and_description() {
        let snip = evidence_fingerprint(FingerprintSource::Snippet("eval( x )"));
        assert_eq!(snip, sha256_hex(b"snippet\0eval( x )"));
        assert_eq!(
            snip,
            evidence_fingerprint(FingerprintSource::Snippet(" eval(\tx )\n"))
        );
        let value = "AKIAIOSFODNN7EXAMPLE";
        let sec = evidence_fingerprint(FingerprintSource::Secret(value));
        assert_eq!(
            sec,
            sha256_hex(format!("secret\0{}", sha256_hex(value.as_bytes())).as_bytes())
        );
        assert!(!sec.contains(value));
        // A snippet equal to the secret's digest stays distinct.
        let digest = sha256_hex(value.as_bytes());
        assert_ne!(
            sec,
            evidence_fingerprint(FingerprintSource::Snippet(&digest))
        );
        let pkg = evidence_fingerprint(FingerprintSource::Package {
            purl: "pkg:npm/a@1",
            advisory_group: Some("CVE-1"),
        });
        assert_eq!(pkg, sha256_hex(b"package\0pkg:npm/a@1\0CVE-1"));
        assert!(is_stable_id(&snip) && is_stable_id(&sec) && is_stable_id(&pkg));
    }

    #[test]
    fn is_stable_id_rejects_bad_forms() {
        assert!(!is_stable_id(""));
        assert!(!is_stable_id(&"A".repeat(64)));
        assert!(!is_stable_id(&"a".repeat(63)));
        assert!(!is_stable_id(&"g".repeat(64)));
        assert!(is_stable_id(&"0f".repeat(32)));
    }
}
