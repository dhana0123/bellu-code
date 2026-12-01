//! Semantic-version-like ordering shared by npm, Cargo, Go, NuGet, Pub and Hex.

use std::cmp::Ordering;

use super::num::Num;

/// Parsing options that differ between the semver-like ecosystems.
#[derive(Clone, Copy, Debug)]
pub(crate) struct Options {
    /// Maximum count of numeric core parts (3 for semver, 4 for NuGet).
    pub(crate) max_parts: usize,
    /// Compare prerelease labels without regard to case.
    pub(crate) fold_case: bool,
    /// Order by build metadata after the prerelease (Pub: `1.0.0 <
    /// 1.0.0+1 < 1.0.0+2`). Off, build metadata is dropped (semver 2.0).
    pub(crate) order_build: bool,
}

#[derive(Clone, Debug, PartialEq, Eq, PartialOrd, Ord)]
enum PreId {
    // Numeric identifiers sort below alphanumeric ones; variant order matters.
    Num(Num),
    Alpha(String),
}

/// A parsed semver-like version. Build metadata is dropped at parse time
/// unless [`Options::order_build`] is set.
#[derive(Clone, Debug, PartialEq, Eq)]
pub(crate) struct Semver {
    core: Vec<Num>,
    pre: Vec<PreId>,
    /// `None` without build metadata.
    build: Option<Vec<PreId>>,
}

fn identifiers(text: &str, fold_case: bool, what: &str) -> Result<Vec<PreId>, String> {
    let mut out = Vec::new();
    for id in text.split('.') {
        if id.is_empty() || !id.bytes().all(|b| b.is_ascii_alphanumeric() || b == b'-') {
            return Err(format!("invalid {what} identifier"));
        }
        out.push(match Num::parse(id) {
            Some(n) => PreId::Num(n),
            None if fold_case => PreId::Alpha(id.to_ascii_lowercase()),
            None => PreId::Alpha(id.to_string()),
        });
    }
    Ok(out)
}

impl Semver {
    pub(crate) fn parse(input: &str, opts: Options) -> Result<Semver, String> {
        let s = input.trim();
        let s = s.strip_prefix(['v', 'V', '=']).unwrap_or(s);
        let (s, build_text) = match s.split_once('+') {
            Some((head, tail)) => (head, Some(tail)),
            None => (s, None),
        };
        let (core_text, pre_text) = match s.split_once('-') {
            Some((c, p)) => (c, Some(p)),
            None => (s, None),
        };
        let mut core = Vec::new();
        for part in core_text.split('.') {
            core.push(Num::parse(part).ok_or_else(|| "core part is not a number".to_string())?);
        }
        if core.len() > opts.max_parts {
            return Err(format!("more than {} numeric parts", opts.max_parts));
        }
        let pre = match pre_text {
            Some(p) => identifiers(p, opts.fold_case, "prerelease")?,
            None => Vec::new(),
        };
        let build = match build_text {
            Some(b) if opts.order_build => Some(identifiers(b, false, "build")?),
            _ => None,
        };
        Ok(Semver { core, pre, build })
    }
}

impl Ord for Semver {
    fn cmp(&self, other: &Self) -> Ordering {
        let n = self.core.len().max(other.core.len());
        let zero = Num::zero();
        for i in 0..n {
            let a = self.core.get(i).unwrap_or(&zero);
            let b = other.core.get(i).unwrap_or(&zero);
            match a.cmp(b) {
                Ordering::Equal => {}
                o => return o,
            }
        }
        let pre = match (self.pre.is_empty(), other.pre.is_empty()) {
            (true, true) => Ordering::Equal,
            (true, false) => Ordering::Greater,
            (false, true) => Ordering::Less,
            // Vec ordering is lexicographic and a shorter prefix sorts first.
            (false, false) => self.pre.cmp(&other.pre),
        };
        // `None < Some`: a version without build metadata sorts first.
        pre.then_with(|| self.build.cmp(&other.build))
    }
}

impl PartialOrd for Semver {
    fn partial_cmp(&self, other: &Self) -> Option<Ordering> {
        Some(self.cmp(other))
    }
}

/// Go module versions: strips the `go` and `v` prefixes, drops every `+` suffix
/// (`+incompatible`, `+dirty`), and inserts the missing `-` in glued prereleases.
pub(crate) fn normalize_go(input: &str) -> Result<String, String> {
    let s = input.trim();
    if s == "(devel)" {
        return Err("(devel) is not a version".to_string());
    }
    let s = s.strip_prefix("go").unwrap_or(s);
    let s = s.strip_prefix('v').unwrap_or(s);
    let s = s.split_once('+').map_or(s, |(head, _)| head);
    let split = s
        .find(|c: char| !(c.is_ascii_digit() || c == '.'))
        .unwrap_or(s.len());
    let (core, rest) = s.split_at(split);
    if rest.starts_with(|c: char| c.is_ascii_alphabetic()) {
        Ok(format!("{core}-{rest}"))
    } else {
        Ok(s.to_string())
    }
}
