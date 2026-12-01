//! Local OSV range matching (Requirement 15.2 to 15.6, 15.12).
//!
//! The advisory source never decides whether a version is affected. This module
//! evaluates `affected[].ranges[].events` and `affected[].versions` with the
//! ecosystem comparers. Events are sorted by version before the walk, so file
//! order does not matter.

use std::cmp::Ordering;
use std::fmt;

use crate::osv::{Advisory, Affected, Range};
use crate::version::{Scheme, Version, base_ecosystem, normalize_name};

/// The installed package.
#[derive(Clone, Copy, Debug)]
pub struct PackageRef<'a> {
    /// OSV ecosystem name.
    pub ecosystem: &'a str,
    /// Package name.
    pub name: &'a str,
    /// Installed version text.
    pub version: &'a str,
}

/// A range or version that was skipped. It is never read as "not affected".
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct MatchWarning {
    /// Advisory id.
    pub advisory_id: String,
    /// Package name.
    pub package: String,
    /// The bound or version text that caused the skip.
    pub bound: String,
    /// What went wrong.
    pub reason: String,
}

impl fmt::Display for MatchWarning {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(
            f,
            "advisory {} for {}: skipped `{}`: {}",
            self.advisory_id, self.package, self.bound, self.reason
        )
    }
}

/// Result of matching one package against one advisory.
#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct MatchResult {
    /// The installed version falls inside an affected range or list.
    pub affected: bool,
    /// Lowest `fixed` bound above the installed version among the matched entries.
    /// `None` when no such bound exists (Requirement 15.5).
    pub fixed: Option<String>,
    /// Ranges or versions skipped because they could not be evaluated.
    pub warnings: Vec<MatchWarning>,
}

/// Why a package cannot be matched at all.
#[derive(Clone, Debug, PartialEq, Eq)]
pub enum MatchError {
    /// No comparer for the ecosystem. The caller warns and reports it as unresolved.
    UnsupportedEcosystem(String),
    /// The installed version cannot be parsed (Requirement 15.12): warn and skip the package.
    UnparseableVersion {
        /// Package name.
        package: String,
        /// Version text.
        version: String,
        /// Parser message.
        reason: String,
    },
}

impl fmt::Display for MatchError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            MatchError::UnsupportedEcosystem(e) => {
                write!(f, "no version comparer for ecosystem `{e}`")
            }
            MatchError::UnparseableVersion {
                package,
                version,
                reason,
            } => write!(
                f,
                "package {package}: version `{version}` is unparseable: {reason}"
            ),
        }
    }
}

impl std::error::Error for MatchError {}

#[derive(Clone, Copy, PartialEq, Eq, PartialOrd, Ord)]
enum Kind {
    // Order at equal versions: introduced first, so `introduced X, fixed X` is empty.
    Introduced,
    Fixed,
    LastAffected,
}

/// A bound in an event list. `Min` is `introduced: "0"`.
#[derive(Clone, PartialEq, Eq, PartialOrd, Ord)]
enum Bound {
    Min,
    At(Version),
}

struct Ev {
    kind: Kind,
    bound: Bound,
    text: String,
}

/// Matches `pkg` against `advisory`.
///
/// # Errors
/// [`MatchError`] when the ecosystem has no comparer or the installed version does not parse.
pub fn match_advisory(
    pkg: &PackageRef<'_>,
    advisory: &Advisory,
) -> Result<MatchResult, MatchError> {
    let scheme = Scheme::for_ecosystem(pkg.ecosystem)
        .ok_or_else(|| MatchError::UnsupportedEcosystem(pkg.ecosystem.to_string()))?;
    let installed = scheme
        .parse(pkg.version)
        .map_err(|e| MatchError::UnparseableVersion {
            package: pkg.name.to_string(),
            version: pkg.version.to_string(),
            reason: e.reason,
        })?;
    let mut out = MatchResult::default();
    if advisory.withdrawn.is_some() {
        return Ok(out);
    }
    let want_eco = base_ecosystem(pkg.ecosystem).to_ascii_lowercase();
    let want_name = normalize_name(pkg.ecosystem, pkg.name);
    let mut fixed: Option<(Version, String)> = None;
    for entry in &advisory.affected {
        let Some(p) = &entry.package else { continue };
        if base_ecosystem(&p.ecosystem).to_ascii_lowercase() != want_eco
            || normalize_name(&p.ecosystem, &p.name) != want_name
        {
            continue;
        }
        let mut ctx = Ctx {
            advisory_id: &advisory.id,
            package: pkg.name,
            warnings: &mut out.warnings,
        };
        let (hit, candidates) = match_entry(&mut ctx, scheme, &installed, pkg.version, entry);
        if hit {
            out.affected = true;
            for (v, text) in candidates {
                if installed.cmp_to_bound(&v) == Ordering::Less
                    && fixed.as_ref().is_none_or(|(best, _)| v < *best)
                {
                    fixed = Some((v, text));
                }
            }
        }
    }
    out.fixed = fixed.map(|(_, text)| text).filter(|_| out.affected);
    Ok(out)
}

struct Ctx<'a> {
    advisory_id: &'a str,
    package: &'a str,
    warnings: &'a mut Vec<MatchWarning>,
}

impl Ctx<'_> {
    fn warn(&mut self, bound: &str, reason: impl Into<String>) {
        self.warnings.push(MatchWarning {
            advisory_id: self.advisory_id.to_string(),
            package: self.package.to_string(),
            bound: bound.to_string(),
            reason: reason.into(),
        });
    }
}

/// Returns whether the entry matches and the `fixed` bounds of its usable ranges.
fn match_entry(
    ctx: &mut Ctx<'_>,
    scheme: Scheme,
    installed: &Version,
    installed_text: &str,
    entry: &Affected,
) -> (bool, Vec<(Version, String)>) {
    let mut hit = false;
    for v in &entry.versions {
        match scheme.parse(v) {
            Ok(p) => hit |= installed.cmp_to_bound(&p) == Ordering::Equal,
            Err(e) => ctx.warn(v, e.reason),
        }
    }
    let mut candidates = Vec::new();
    for range in &entry.ranges {
        let range_scheme = match range.kind.to_ascii_uppercase().as_str() {
            "GIT" => continue,
            "SEMVER" => scheme.for_semver_range(),
            "ECOSYSTEM" => scheme,
            other => {
                ctx.warn(&range.kind, format!("unknown range type `{other}`"));
                continue;
            }
        };
        let Some(events) = parse_events(ctx, range_scheme, range) else {
            continue;
        };
        let range_installed;
        let inst = if range_scheme == scheme {
            installed
        } else {
            match range_scheme.parse(installed_text) {
                Ok(v) => {
                    range_installed = v;
                    &range_installed
                }
                Err(e) => {
                    ctx.warn(installed_text, e.reason);
                    continue;
                }
            }
        };
        let (events, limit) = events;
        if walk(inst, &events, limit.as_ref()) {
            hit = true;
        }
        if range_scheme == scheme {
            for ev in &events {
                if let (Kind::Fixed, Bound::At(v)) = (ev.kind, &ev.bound) {
                    candidates.push((v.clone(), ev.text.clone()));
                }
            }
        }
    }
    (hit, candidates)
}

/// Parses and sorts the events of a range. `None` means the range is skipped.
fn parse_events(
    ctx: &mut Ctx<'_>,
    scheme: Scheme,
    range: &Range,
) -> Option<(Vec<Ev>, Option<Version>)> {
    let mut events = Vec::new();
    let mut limit: Option<Version> = None;
    for e in &range.events {
        let mut parse = |text: &str, kind: Kind| -> Option<Ev> {
            if kind == Kind::Introduced && text == "0" {
                return Some(Ev {
                    kind,
                    bound: Bound::Min,
                    text: text.to_string(),
                });
            }
            match scheme.parse(text) {
                Ok(v) => Some(Ev {
                    kind,
                    bound: Bound::At(v),
                    text: text.to_string(),
                }),
                Err(err) => {
                    ctx.warn(text, err.reason);
                    None
                }
            }
        };
        if let Some(t) = &e.introduced {
            events.push(parse(t, Kind::Introduced)?);
        }
        if let Some(t) = &e.fixed {
            events.push(parse(t, Kind::Fixed)?);
        }
        if let Some(t) = &e.last_affected {
            events.push(parse(t, Kind::LastAffected)?);
        }
        if let Some(t) = &e.limit {
            match scheme.parse(t) {
                Ok(v) => limit = Some(limit.map_or(v.clone(), |l| l.min(v))),
                Err(err) => {
                    ctx.warn(t, err.reason);
                    return None;
                }
            }
        }
    }
    events.sort_by(|a, b| a.bound.cmp(&b.bound).then(a.kind.cmp(&b.kind)));
    Some((events, limit))
}

/// Walks sorted events: `introduced` turns the state on, `fixed` and `last_affected` turn it off.
fn walk(installed: &Version, events: &[Ev], limit: Option<&Version>) -> bool {
    if limit.is_some_and(|l| installed.cmp_to_bound(l) != Ordering::Less) {
        return false;
    }
    let mut vulnerable = false;
    for ev in events {
        let ord = match &ev.bound {
            Bound::Min => Ordering::Greater,
            Bound::At(b) => installed.cmp_to_bound(b),
        };
        match ev.kind {
            Kind::Introduced => vulnerable |= ord != Ordering::Less,
            Kind::Fixed => {
                if ord != Ordering::Less {
                    vulnerable = false;
                }
            }
            Kind::LastAffected => {
                if ord == Ordering::Greater {
                    vulnerable = false;
                }
            }
        }
    }
    vulnerable
}
