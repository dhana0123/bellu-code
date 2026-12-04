//! Per-ecosystem version parsing and ordering (Requirement 15.1, 15.14, 15.15).
//!
//! Every [`Scheme`] parses into a [`Version`]. Two versions of the same scheme are
//! totally ordered. There is no constraint-expression parser and no fuzzy fallback:
//! OSV and BSKG give range events, so only a total order is needed (Study_Note vuln.md).

mod apk;
mod composer;
mod deb;
mod maven;
mod num;
mod pep440;
mod rpm;
mod rubygems;
mod semver;

use std::cmp::Ordering;
use std::fmt;

use apk::Apk;
use composer::Composer;
use deb::Deb;
use maven::Maven;
use pep440::Pep440;
use rpm::Rpm;
use rubygems::Gem;
use semver::{Options, Semver};

const SEMVER: Options = Options {
    max_parts: 3,
    fold_case: false,
    order_build: false,
};
const PUB: Options = Options {
    max_parts: 3,
    fold_case: false,
    order_build: true,
};
const FOUR_PART: Options = Options {
    max_parts: 4,
    fold_case: true,
    order_build: false,
};

/// A version ordering rule.
#[derive(Clone, Copy, Debug, PartialEq, Eq, Hash)]
pub enum Scheme {
    /// npm, Cargo and Hex (Elixir `Version` ignores build metadata too).
    Semver,
    /// Dart Pub (`pub_semver`): semver that also orders by build metadata.
    Pub,
    /// Go modules (semver with Go fixups).
    Go,
    /// PEP 440.
    Pep440,
    /// Maven.
    Maven,
    /// RubyGems.
    RubyGems,
    /// NuGet (up to four parts, case-insensitive labels).
    NuGet,
    /// Composer: four-part normalization and PHP `version_compare` order.
    Packagist,
    /// Debian and Ubuntu (dpkg order, epoch, upstream and revision).
    Deb,
    /// RPM family: Red Hat, AlmaLinux, Rocky Linux (`rpmvercmp`, epoch, release).
    Rpm,
    /// Alpine and the other apk distributions (Wolfi, Chainguard).
    Apk,
}

/// Why a version string could not be parsed.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct VersionError {
    /// The scheme that rejected the text.
    pub scheme: Scheme,
    /// The rejected text.
    pub input: String,
    /// Short reason.
    pub reason: String,
}

impl fmt::Display for VersionError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(
            f,
            "`{}` is not a valid {:?} version: {}",
            self.input, self.scheme, self.reason
        )
    }
}

impl std::error::Error for VersionError {}

/// A parsed version. Compare only versions of the same scheme.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct Version(Inner);

#[derive(Clone, Debug, PartialEq, Eq)]
enum Inner {
    Semver(Semver),
    Pep440(Pep440),
    Maven(Maven),
    Gem(Gem),
    Composer(Composer),
    Deb(Deb),
    Rpm(Rpm),
    Apk(Apk),
}

impl Scheme {
    /// The scheme for an OSV ecosystem name. Text after `:` is ignored and the match
    /// is case-insensitive. `None` means this crate has no comparer for the ecosystem.
    pub fn for_ecosystem(ecosystem: &str) -> Option<Scheme> {
        let base = base_ecosystem(ecosystem).to_ascii_lowercase();
        Some(match base.as_str() {
            "npm" | "crates.io" | "hex" => Scheme::Semver,
            "pub" => Scheme::Pub,
            "go" => Scheme::Go,
            "pypi" => Scheme::Pep440,
            "maven" => Scheme::Maven,
            "rubygems" => Scheme::RubyGems,
            "nuget" => Scheme::NuGet,
            "packagist" => Scheme::Packagist,
            "debian" | "ubuntu" => Scheme::Deb,
            "red hat" | "almalinux" | "rocky linux" => Scheme::Rpm,
            "alpine" | "wolfi" | "chainguard" | "minimos" => Scheme::Apk,
            _ => return None,
        })
    }

    /// Parses `input` under this scheme.
    pub fn parse(self, input: &str) -> Result<Version, VersionError> {
        let fail = |reason: String| VersionError {
            scheme: self,
            input: input.to_string(),
            reason,
        };
        let inner = match self {
            Scheme::Semver => Inner::Semver(Semver::parse(input, SEMVER).map_err(fail)?),
            Scheme::Go => {
                let text = semver::normalize_go(input).map_err(fail)?;
                Inner::Semver(Semver::parse(&text, SEMVER).map_err(|e| VersionError {
                    scheme: self,
                    input: input.to_string(),
                    reason: e,
                })?)
            }
            Scheme::Pub => Inner::Semver(Semver::parse(input, PUB).map_err(fail)?),
            Scheme::NuGet => Inner::Semver(Semver::parse(input, FOUR_PART).map_err(fail)?),
            Scheme::Packagist => Inner::Composer(Composer::parse(input).map_err(fail)?),
            Scheme::Pep440 => Inner::Pep440(Pep440::parse(input).map_err(fail)?),
            Scheme::Maven => Inner::Maven(Maven::parse(input).map_err(fail)?),
            Scheme::RubyGems => Inner::Gem(Gem::parse(input).map_err(fail)?),
            Scheme::Deb => Inner::Deb(Deb::parse(input).map_err(fail)?),
            Scheme::Rpm => Inner::Rpm(Rpm::parse(input).map_err(fail)?),
            Scheme::Apk => Inner::Apk(Apk::parse(input).map_err(fail)?),
        };
        Ok(Version(inner))
    }

    /// Whether this is an operating-system package scheme. Advisories for these are
    /// selected by OS release as well as by package name (see [`crate::os`]).
    pub fn is_os(self) -> bool {
        matches!(self, Scheme::Deb | Scheme::Rpm | Scheme::Apk)
    }

    /// The scheme used for a `SEMVER` range: the package's own scheme when it is
    /// semver-based, plain semver otherwise.
    pub(crate) fn for_semver_range(self) -> Scheme {
        match self {
            Scheme::Semver | Scheme::Go | Scheme::NuGet | Scheme::Pub | Scheme::Packagist => self,
            _ => Scheme::Semver,
        }
    }
}

impl Version {
    /// Compares an installed version with an advisory bound. Equal to [`Ord::cmp`]
    /// except for PEP 440, where the installed local part is ignored when the bound
    /// has none.
    pub fn cmp_to_bound(&self, bound: &Version) -> Ordering {
        match (&self.0, &bound.0) {
            (Inner::Pep440(a), Inner::Pep440(b)) => a.cmp_to_bound(b),
            _ => self.cmp(bound),
        }
    }
}

impl Ord for Version {
    fn cmp(&self, other: &Self) -> Ordering {
        match (&self.0, &other.0) {
            (Inner::Semver(a), Inner::Semver(b)) => a.cmp(b),
            (Inner::Pep440(a), Inner::Pep440(b)) => a.cmp(b),
            (Inner::Maven(a), Inner::Maven(b)) => a.cmp(b),
            (Inner::Gem(a), Inner::Gem(b)) => a.cmp(b),
            (Inner::Composer(a), Inner::Composer(b)) => a.cmp(b),
            (Inner::Deb(a), Inner::Deb(b)) => a.cmp(b),
            (Inner::Rpm(a), Inner::Rpm(b)) => a.cmp(b),
            (Inner::Apk(a), Inner::Apk(b)) => a.cmp(b),
            // Different schemes are never compared by the matcher; keep the order total.
            (a, b) => rank(a).cmp(&rank(b)),
        }
    }
}

impl PartialOrd for Version {
    fn partial_cmp(&self, other: &Self) -> Option<Ordering> {
        Some(self.cmp(other))
    }
}

fn rank(i: &Inner) -> u8 {
    match i {
        Inner::Semver(_) => 0,
        Inner::Pep440(_) => 1,
        Inner::Maven(_) => 2,
        Inner::Gem(_) => 3,
        Inner::Composer(_) => 4,
        Inner::Deb(_) => 5,
        Inner::Rpm(_) => 6,
        Inner::Apk(_) => 7,
    }
}

/// The ecosystem name without a `:release` suffix.
pub fn base_ecosystem(ecosystem: &str) -> &str {
    ecosystem.split(':').next().unwrap_or(ecosystem).trim()
}

/// Normalizes a package name for comparison within an ecosystem.
pub fn normalize_name(ecosystem: &str, name: &str) -> String {
    let eco = base_ecosystem(ecosystem).to_ascii_lowercase();
    let name = name.trim();
    match eco.as_str() {
        "pypi" => {
            let mut out = String::with_capacity(name.len());
            let mut sep = false;
            for c in name.chars() {
                if matches!(c, '-' | '_' | '.') {
                    if !sep {
                        out.push('-');
                    }
                    sep = true;
                } else {
                    out.extend(c.to_lowercase());
                    sep = false;
                }
            }
            out
        }
        "crates.io" => name.to_lowercase().replace('_', "-"),
        "npm" | "nuget" | "packagist" => name.to_lowercase(),
        _ => name.to_string(),
    }
}

#[cfg(test)]
mod tests;
