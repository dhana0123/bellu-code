//! OS release to advisory ecosystem (Requirement 27.6, 15.18).
//!
//! OS package advisories are valid for one release of one distribution. OSV names that
//! pair in the ecosystem (`Debian:12`, `Alpine:v3.19`, `Ubuntu:22.04:LTS`). The release
//! of a package comes from the `distro` qualifier of its purl (`debian-12`) or from
//! `/etc/os-release` ([`OsRelease`]). A package whose release is unknown is not
//! matched: an advisory of another release would give a wrong answer either way.

use std::fmt;

use crate::version::{Scheme, base_ecosystem};

/// Largest `os-release` text read.
pub const MAX_OS_RELEASE_BYTES: usize = 64 * 1024;

/// How the release part of the ecosystem name is derived from `VERSION_ID`.
#[derive(Clone, Copy)]
enum Release {
    /// `12.5` becomes `12`.
    Major,
    /// `22.04.3` becomes `22.04`.
    MajorMinor,
    /// `3.19.1` becomes `v3.19`.
    Alpine,
    /// Rolling distribution: no release in the ecosystem name.
    None,
}

/// The OSV ecosystem name and release rule of a distribution `ID`.
fn family(id: &str) -> Option<(&'static str, Release)> {
    Some(match id {
        "debian" => ("Debian", Release::Major),
        "ubuntu" => ("Ubuntu", Release::MajorMinor),
        "alpine" => ("Alpine", Release::Alpine),
        "wolfi" => ("Wolfi", Release::None),
        "chainguard" => ("Chainguard", Release::None),
        "rhel" | "redhat" | "centos" => ("Red Hat", Release::Major),
        "almalinux" | "alma" => ("AlmaLinux", Release::Major),
        "rocky" => ("Rocky Linux", Release::Major),
        _ => return None,
    })
}

/// Whether `id` (an `os-release` `ID`) is a distribution this crate has advisories rules for.
pub fn is_supported_distro(id: &str) -> bool {
    family(&id.trim().to_ascii_lowercase()).is_some()
}

fn valid_release(v: &str) -> bool {
    !v.is_empty()
        && v.len() <= 64
        && v.bytes()
            .all(|b| b.is_ascii_alphanumeric() || matches!(b, b'.' | b'_' | b'-'))
}

/// The OSV ecosystem name for a distribution `ID` and `VERSION_ID`, for example
/// `("debian", Some("12.5"))` gives `Debian:12`. `None` when the distribution has no
/// comparer, or when it needs a release and there is none.
pub fn os_ecosystem(id: &str, version_id: Option<&str>) -> Option<String> {
    let (name, rule) = family(&id.trim().to_ascii_lowercase())?;
    let version = version_id.map(str::trim).filter(|v| valid_release(v));
    let release = match rule {
        Release::None => return Some(name.to_owned()),
        Release::Major => version?.split('.').next()?.to_owned(),
        Release::MajorMinor => {
            let v = version?;
            let mut it = v.split('.');
            match (it.next(), it.next()) {
                (Some(a), Some(b)) => format!("{a}.{b}"),
                _ => v.to_owned(),
            }
        }
        Release::Alpine => {
            let v = version?;
            if !v.starts_with(|c: char| c.is_ascii_digit()) {
                v.to_ascii_lowercase()
            } else {
                let mut it = v.split('.');
                match (it.next(), it.next()) {
                    (Some(a), Some(b)) => format!("v{a}.{b}"),
                    _ => format!("v{v}"),
                }
            }
        }
    };
    if release.is_empty() {
        return None;
    }
    Some(format!("{name}:{release}"))
}

/// The two fields of `os-release(5)` that select advisories.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct OsRelease {
    /// `ID`, lower case.
    pub id: String,
    /// `VERSION_ID`.
    pub version_id: Option<String>,
}

/// Why `os-release` text was rejected.
#[derive(Clone, Debug, PartialEq, Eq)]
pub enum OsReleaseError {
    /// The text is larger than [`MAX_OS_RELEASE_BYTES`].
    TooLarge,
    /// There is no `ID` line.
    MissingId,
}

impl fmt::Display for OsReleaseError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            OsReleaseError::TooLarge => write!(f, "os-release is larger than 64 KiB"),
            OsReleaseError::MissingId => write!(f, "os-release has no ID"),
        }
    }
}

impl std::error::Error for OsReleaseError {}

fn unquote(v: &str) -> &str {
    let v = v.trim();
    for q in ['"', '\''] {
        if let Some(inner) = v.strip_prefix(q).and_then(|r| r.strip_suffix(q)) {
            return inner;
        }
    }
    v
}

impl OsRelease {
    /// Parses `KEY=value` lines. Comments and unknown keys are ignored; the last
    /// assignment of a key wins, as in a shell.
    ///
    /// # Errors
    /// [`OsReleaseError`] for oversized text or a missing `ID`.
    pub fn parse(text: &str) -> Result<OsRelease, OsReleaseError> {
        if text.len() > MAX_OS_RELEASE_BYTES {
            return Err(OsReleaseError::TooLarge);
        }
        let (mut id, mut version_id) = (None, None);
        for line in text.lines() {
            let line = line.trim();
            if line.starts_with('#') {
                continue;
            }
            let Some((k, v)) = line.split_once('=') else {
                continue;
            };
            match k.trim() {
                "ID" => id = Some(unquote(v).to_ascii_lowercase()),
                "VERSION_ID" => version_id = Some(unquote(v).to_owned()),
                _ => {}
            }
        }
        match id.filter(|i| !i.is_empty()) {
            Some(id) => Ok(OsRelease {
                id,
                version_id: version_id.filter(|v| !v.is_empty()),
            }),
            None => Err(OsReleaseError::MissingId),
        }
    }

    /// The release named by a purl `distro` qualifier such as `debian-12` or
    /// `alpine-3.19.1`: the text after the last hyphen is the version.
    pub fn from_distro(distro: &str) -> Option<OsRelease> {
        let d = distro.trim();
        let (id, version) = d.rsplit_once('-').unwrap_or((d, ""));
        let (id, version) = if version.starts_with(|c: char| c.is_ascii_digit()) {
            (id, Some(version))
        } else {
            (d, None)
        };
        if id.is_empty() {
            return None;
        }
        Some(OsRelease {
            id: id.to_ascii_lowercase(),
            version_id: version.map(str::to_owned),
        })
    }

    /// The OSV ecosystem name, or `None` (see [`os_ecosystem`]).
    pub fn ecosystem(&self) -> Option<String> {
        os_ecosystem(&self.id, self.version_id.as_deref())
    }
}

fn release_of(ecosystem: &str) -> Option<&str> {
    ecosystem.split_once(':').map(|(_, r)| r.trim())
}

fn release_eq(a: &str, b: &str) -> bool {
    let a = a.strip_prefix(['v', 'V']).unwrap_or(a);
    let b = b.strip_prefix(['v', 'V']).unwrap_or(b);
    !a.is_empty() && a.eq_ignore_ascii_case(b)
}

/// Whether an advisory's `affected[].package.ecosystem` applies to a package whose
/// ecosystem is `package`. The base names must be equal (case-insensitive). For an OS
/// ecosystem with a release, the advisory must name the same release in one of its
/// `:`-separated parts (`Ubuntu:22.04:LTS`, `Red Hat:enterprise_linux:9::appstream`) or
/// name no release. For every other ecosystem the release text is ignored.
pub fn same_ecosystem(package: &str, advisory: &str) -> bool {
    if !base_ecosystem(package).eq_ignore_ascii_case(base_ecosystem(advisory)) {
        return false;
    }
    let os = Scheme::for_ecosystem(package).is_some_and(Scheme::is_os);
    let Some(want) = release_of(package).filter(|r| os && !r.is_empty()) else {
        return true;
    };
    let Some(have) = release_of(advisory) else {
        return true;
    };
    let mut parts = have.split(':').filter(|p| !p.trim().is_empty()).peekable();
    parts.peek().is_none() || parts.any(|p| release_eq(p.trim(), want))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn ecosystem_names_follow_osv() {
        for (id, v, want) in [
            ("debian", Some("12.5"), Some("Debian:12")),
            ("debian", None, None),
            ("ubuntu", Some("22.04"), Some("Ubuntu:22.04")),
            ("ubuntu", Some("22.04.3"), Some("Ubuntu:22.04")),
            ("alpine", Some("3.19.1"), Some("Alpine:v3.19")),
            ("alpine", Some("edge"), Some("Alpine:edge")),
            ("wolfi", None, Some("Wolfi")),
            ("rhel", Some("9.3"), Some("Red Hat:9")),
            ("centos", Some("7"), Some("Red Hat:7")),
            ("rocky", Some("9.2"), Some("Rocky Linux:9")),
            ("almalinux", Some("8.9"), Some("AlmaLinux:8")),
            ("arch", None, None),
            ("debian", Some("12 ; rm"), None),
        ] {
            assert_eq!(os_ecosystem(id, v).as_deref(), want, "{id} {v:?}");
        }
    }

    #[test]
    fn parses_os_release_text() {
        let text = "# c\nNAME=\"Debian GNU/Linux\"\nVERSION_ID=\"11\"\nID=debian\nID_LIKE=x\n";
        let r = OsRelease::parse(text).unwrap();
        assert_eq!(r.ecosystem().as_deref(), Some("Debian:11"));
        assert_eq!(
            OsRelease::parse("ID='Alpine'\nVERSION_ID=3.18.4\n")
                .unwrap()
                .ecosystem()
                .as_deref(),
            Some("Alpine:v3.18")
        );
        assert_eq!(OsRelease::parse("NAME=x\n"), Err(OsReleaseError::MissingId));
        assert_eq!(
            OsRelease::parse(&"#".repeat(MAX_OS_RELEASE_BYTES + 1)),
            Err(OsReleaseError::TooLarge)
        );
    }

    #[test]
    fn distro_qualifier_splits_at_the_last_hyphen() {
        let r = OsRelease::from_distro("ubuntu-22.04").unwrap();
        assert_eq!(r.ecosystem().as_deref(), Some("Ubuntu:22.04"));
        let r = OsRelease::from_distro("wolfi").unwrap();
        assert_eq!(r.ecosystem().as_deref(), Some("Wolfi"));
        assert_eq!(OsRelease::from_distro("debian").unwrap().ecosystem(), None);
        assert_eq!(OsRelease::from_distro(""), None);
    }

    #[test]
    fn selection_requires_the_same_release() {
        assert!(same_ecosystem("Debian:12", "Debian:12"));
        assert!(!same_ecosystem("Debian:12", "Debian:11"));
        assert!(!same_ecosystem("Debian:12", "Ubuntu:12"));
        assert!(same_ecosystem("debian:12", "Debian"));
        assert!(same_ecosystem("Debian", "Debian:11"));
        assert!(same_ecosystem("Ubuntu:22.04", "Ubuntu:22.04:LTS"));
        assert!(same_ecosystem("Ubuntu:22.04", "Ubuntu:Pro:22.04:LTS"));
        assert!(!same_ecosystem("Ubuntu:22.04", "Ubuntu:20.04:LTS"));
        assert!(same_ecosystem(
            "Red Hat:9",
            "Red Hat:enterprise_linux:9::appstream"
        ));
        assert!(!same_ecosystem(
            "Red Hat:9",
            "Red Hat:enterprise_linux:8::appstream"
        ));
        assert!(same_ecosystem("Alpine:v3.19", "Alpine:3.19"));
        assert!(!same_ecosystem("Alpine:v3.19", "Alpine:v3.2"));
        // Other ecosystems keep ignoring the suffix.
        assert!(same_ecosystem("npm:x", "npm"));
    }
}
