//! The base-image update finding (Requirement 27.8, task 21.48).
//!
//! What is read, and what is shown:
//! - The base image is the one the image says it was built on, in the config
//!   labels `org.opencontainers.image.base.name` (a reference, normally with a
//!   tag) and `org.opencontainers.image.base.digest`. Nothing else names a base:
//!   the Docker history records the build steps, not the `FROM` line, so it is
//!   not used to guess one.
//! - A newer tag is one the registry lists for that repository that has the
//!   same form as the base tag (same text around the numbers, same count of
//!   numbers) and larger numbers: `12-slim` is followed by `13-slim`, `3.18`
//!   by `3.19`, `bookworm-20240101` by `bookworm-20240201`. A tag without a
//!   number (`latest`, `bookworm`) has no order, so no newer tag is claimed.
//!
//! The finding exists only when both are known. The lookup itself (a call to
//! the registry) is done by the caller, which passes the tags found.
use bellu_scan_finding::{
    Details, Engine, Finding, FingerprintSource, LineRange, MisconfigurationDetails, NewFinding,
    RelPath, Severity,
};
use serde_json::Value;

use super::reference::Reference;

/// Rule ID of the finding.
pub const RULE_BASE_IMAGE_UPDATE: &str = "vuln.base-image-update";
/// Warning code: the base image is known but a newer tag could not be
/// determined (offline, lookup failed, or the tag has no order).
pub const WARN_BASE_IMAGE_UNKNOWN: &str = "base_image_update_unknown";
/// The label that names the base image.
pub const LABEL_BASE_NAME: &str = "org.opencontainers.image.base.name";
/// The label that holds the digest of the base image.
pub const LABEL_BASE_DIGEST: &str = "org.opencontainers.image.base.digest";
/// The `file` of the finding. It is not a file of the image: the finding is
/// about the image config.
pub const BASE_FINDING_FILE: &str = "image-config";

/// The base image an image declares.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct BaseImage {
    pub reference: Reference,
    /// The `org.opencontainers.image.base.digest` label, when present.
    pub digest: Option<String>,
}

fn label<'a>(cfg: &'a Value, key: &str) -> Option<&'a str> {
    let s = cfg["config"]["Labels"][key].as_str()?.trim();
    (!s.is_empty() && s.len() <= 512 && !s.chars().any(char::is_control)).then_some(s)
}

/// The base image declared in an image config document, if any.
/// `scratch` and an unparsable name give `None`.
pub fn base_from_config(cfg: &Value) -> Option<BaseImage> {
    let name = label(cfg, LABEL_BASE_NAME)?;
    if name == "scratch" {
        return None;
    }
    let reference = Reference::parse(name).ok()?;
    let digest = label(cfg, LABEL_BASE_DIGEST)
        .filter(|d| Reference::parse(&format!("x@{d}")).is_ok())
        .map(str::to_owned);
    Some(BaseImage { reference, digest })
}

/// Whether the registry of a base image named by an image's own labels may be
/// asked for tags. The label is data of the scanned image, so the lookup is
/// limited to what cannot reach a private network by name: https on port 443
/// to a DNS host name that is not `localhost` or an address literal.
pub fn lookup_allowed(r: &Reference) -> bool {
    let host = r.registry.as_str();
    !host.contains(':')
        && host.contains('.')
        && host != "localhost"
        && !host.ends_with(".localhost")
        && !host.ends_with(".local")
        && !host.ends_with(".internal")
        && host.parse::<std::net::IpAddr>().is_err()
        && !host.bytes().all(|b| b.is_ascii_digit() || b == b'.')
}

/// Splits a tag into the text between its numbers and the numbers.
fn split_tag(tag: &str) -> Option<(Vec<&str>, Vec<u64>)> {
    let mut shape = Vec::new();
    let mut nums = Vec::new();
    let mut start = 0;
    let bytes = tag.as_bytes();
    let mut i = 0;
    while i < bytes.len() {
        if bytes[i].is_ascii_digit() {
            let mut j = i;
            while j < bytes.len() && bytes[j].is_ascii_digit() {
                j += 1;
            }
            // Longer runs are hashes or timestamps with no order we can show.
            if j - i > 15 {
                return None;
            }
            shape.push(&tag[start..i]);
            nums.push(tag[i..j].parse::<u64>().ok()?);
            start = j;
            i = j;
        } else {
            i += 1;
        }
    }
    shape.push(&tag[start..]);
    (!nums.is_empty()).then_some((shape, nums))
}

/// Whether `tag` has numbers to order by (`12-slim` does, `latest` does not).
pub fn tag_has_order(tag: &str) -> bool {
    split_tag(tag).is_some()
}

/// The greatest tag in `tags` that has the form of `current` and larger
/// numbers; `None` when there is none or `current` has no number.
pub fn newer_tag<'a>(current: &str, tags: &'a [String]) -> Option<&'a str> {
    let (shape, nums) = split_tag(current)?;
    tags.iter()
        .filter_map(|t| {
            let (s, n) = split_tag(t)?;
            (s == shape && n.len() == nums.len() && n > nums).then_some((n, t.as_str()))
        })
        .max_by(|a, b| a.0.cmp(&b.0))
        .map(|(_, t)| t)
}

/// The info finding for `base` and its newer tag `newer`.
pub fn base_update_finding(base: &BaseImage, newer: &str) -> Option<Finding> {
    let r = &base.reference;
    let current = r.tag.as_deref()?;
    let repo = format!("{}/{}", r.registry, r.repository);
    let digest_note = base
        .digest
        .as_deref()
        .map(|d| format!(" (base digest label: {d})"))
        .unwrap_or_default();
    let description = format!(
        "The image declares {repo}:{current} as its base image in the label {LABEL_BASE_NAME}{digest_note}. The registry lists the newer tag {newer} of the same form. Whether it contains fixes for this image's packages is not checked."
    );
    Finding::new(NewFinding {
        rule_id: RULE_BASE_IMAGE_UPDATE.to_owned(),
        title: format!("Newer base image tag available: {repo}:{newer}"),
        description,
        severity: Severity::Info,
        file: RelPath::parse(BASE_FINDING_FILE).ok()?,
        lines: LineRange::new(1, 1).ok()?,
        evidence: format!("{LABEL_BASE_NAME}={repo}:{current}; newer tag {newer}"),
        fingerprint: FingerprintSource::Snippet(&format!("{repo}:{current}")),
        tags: vec!["base-image".to_owned()],
        engines: vec![Engine::Vuln],
        resolution: Some(format!("Rebuild the image on {repo}:{newer}.")),
        details: Details::Posture(MisconfigurationDetails {
            resource: Some(format!("{repo}:{current}")),
            resolution: format!("Rebuild the image on {repo}:{newer}."),
        }),
    })
    .ok()
}

#[cfg(test)]
mod tests {
    use super::*;

    fn tags(v: &[&str]) -> Vec<String> {
        v.iter().map(|s| (*s).to_owned()).collect()
    }

    #[test]
    fn newer_tag_has_the_same_form_and_larger_numbers() {
        let t = tags(&[
            "12-slim",
            "13-slim",
            "14-slim",
            "14",
            "14.1-slim",
            "15-rc-slim",
            "latest",
            "11-slim",
            "bookworm-slim",
        ]);
        assert_eq!(newer_tag("12-slim", &t), Some("14-slim"));
        assert_eq!(newer_tag("14-slim", &t), None);
        assert_eq!(newer_tag("latest", &t), None);
        assert_eq!(newer_tag("bookworm", &t), None);
        let t = tags(&["3.9", "3.10", "3.18", "3.19", "3.18.4"]);
        assert_eq!(newer_tag("3.9", &t), Some("3.19"));
        assert_eq!(newer_tag("3.18", &t), Some("3.19"));
        let t = tags(&[
            "bookworm-20240101",
            "bookworm-20240201",
            "bullseye-20250101",
        ]);
        assert_eq!(
            newer_tag("bookworm-20240101", &t),
            Some("bookworm-20240201")
        );
    }

    #[test]
    fn lookup_is_limited_to_public_dns_names() {
        let ok = |s: &str| lookup_allowed(&Reference::parse(s).unwrap());
        assert!(ok("debian:12"));
        assert!(ok("ghcr.io/o/r:1"));
        for bad in [
            "localhost/x:1",
            "localhost:5000/x:1",
            "127.0.0.1/x:1",
            "10.0.0.5/x:1",
            "reg.example:8443/x:1",
            "svc.internal/x:1",
            "reg.local/x:1",
        ] {
            assert!(!ok(bad), "{bad}");
        }
    }

    #[test]
    fn base_comes_from_the_labels_only() {
        let cfg = serde_json::json!({"config": {"Labels": {
            LABEL_BASE_NAME: "docker.io/library/debian:12-slim",
            LABEL_BASE_DIGEST: format!("sha256:{}", "b".repeat(64)),
        }}});
        let b = base_from_config(&cfg).unwrap();
        assert_eq!(b.reference.repository, "library/debian");
        assert_eq!(b.reference.tag.as_deref(), Some("12-slim"));
        assert!(b.digest.is_some());
        assert!(base_from_config(&serde_json::json!({"config": {}})).is_none());
        let scratch = serde_json::json!({"config": {"Labels": {LABEL_BASE_NAME: "scratch"}}});
        assert!(base_from_config(&scratch).is_none());
        let bad = serde_json::json!({"config": {"Labels": {LABEL_BASE_NAME: "a b"}}});
        assert!(base_from_config(&bad).is_none());
    }

    #[test]
    fn the_finding_is_info_and_names_both_tags() {
        let cfg = serde_json::json!({"config": {"Labels": {LABEL_BASE_NAME: "debian:12-slim"}}});
        let f = base_update_finding(&base_from_config(&cfg).unwrap(), "13-slim").unwrap();
        assert_eq!(f.severity(), Severity::Info);
        assert!(f.title().contains("13-slim"));
        assert!(f.description().contains("docker.io/library/debian:12-slim"));
        assert_eq!(f.rule_id(), RULE_BASE_IMAGE_UPDATE);
    }
}
