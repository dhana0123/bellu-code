//! The Vuln_Engine: packages from the SBOM Engine in, vulnerability Findings
//! out (Req 14, 15, 16).
//!
//! The work happens in `finish`, after the SBOM Engine has published its
//! packages. Steps: look up every distinct query purl ([`VulnClient`]), match
//! each package against each advisory locally ([`match_advisory`]), group
//! matching advisories by alias, pick severity, and emit one Finding per
//! (package, file, group) (Req 15.13).
use std::collections::{BTreeMap, BTreeSet};
use std::sync::Arc;
use std::time::Duration;

use bellu_scan_cache::Cache;
use bellu_scan_core::{
    Budget, Engine, EngineError, EngineOutcome, Interest, PrepareError, RawFinding, ScanContext,
    Sink,
};
use bellu_scan_finding::{
    AdvisorySource, Details, Engine as EngineName, Finding, FingerprintSource, LineRange,
    NewFinding, Package, Reachable, VulnerabilityDetails, Warning,
};
use bellu_scan_walker::{FileInput, FileMeta};

use crate::client::{ApiKey, ClientConfig, Lookup, Source, VulnClient};
use crate::group::group_records;
use crate::os::OsRelease;
use crate::purl::{qualifier, query_purl, with_name};
use crate::range::{MatchError, PackageRef, match_advisory};
use crate::reach::{self, Analyzer, Symbols, Verdict};
use crate::severity::{TAG_MALICIOUS, assess};
use crate::transport::{HttpRequest, HttpResponse, Transport, TransportError};
use crate::version::Scheme;

/// Part of the cache key; change it when Findings for the same input change.
pub const ENGINE_VERSION: &str = "vuln-3";
/// Rule ID of every vulnerability Finding.
pub const RULE_ID: &str = "vuln.advisory";
/// Rule IDs and tags of deprecated and end-of-life package Findings.
pub const RULE_DEPRECATED: &str = "vuln.deprecated";
pub const RULE_END_OF_LIFE: &str = "vuln.end-of-life";
pub const TAG_DEPRECATED: &str = "deprecated";
pub const TAG_END_OF_LIFE: &str = "end-of-life";
/// Warning codes.
pub const WARN_UNPARSEABLE_VERSION: &str = "vuln_unparseable_version";
pub const WARN_RANGE_SKIPPED: &str = "vuln_range_skipped";
pub const WARN_UNSUPPORTED_ECOSYSTEM: &str = "vuln_unsupported_ecosystem";
pub const WARN_FINDING_INVALID: &str = "vuln_finding_invalid";
/// An OS package whose distribution release is unknown (Req 27.7).
pub const WARN_OS_RELEASE_UNKNOWN: &str = "vuln_os_release_unknown";
/// Reachability analysis used up its time budget (Req 16.10).
pub const WARN_REACHABILITY_TIMEOUT: &str = "vuln_reachability_timeout";

/// The OSV ecosystem name for the purl type the SBOM Engine records, or
/// `None` when there is no comparer for it.
pub fn osv_ecosystem(purl_type: &str) -> Option<&'static str> {
    Some(match purl_type.to_ascii_lowercase().as_str() {
        "npm" => "npm",
        "cargo" => "crates.io",
        "pypi" => "PyPI",
        "golang" => "Go",
        "maven" => "Maven",
        "gem" => "RubyGems",
        "nuget" => "NuGet",
        "composer" => "Packagist",
        _ => return None,
    })
}

/// Why an OS package cannot be matched.
pub(crate) enum OsSkip {
    /// The release is unknown (no `distro` qualifier, or no version in it).
    NoRelease,
    /// A distribution without a comparer; holds its id.
    Unsupported(String),
}

/// The OSV ecosystem (with the release for OS packages) and the package name to
/// look up. For `deb`, `rpm` and `apk` packages the release comes from the `distro`
/// qualifier and the name is the source package from `upstream` when there is one,
/// because OS advisories are filed under source packages (Req 27.6, 15.18).
pub(crate) fn package_target(p: &Package) -> Result<(String, String), OsSkip> {
    if let Some(eco) = osv_ecosystem(&p.ecosystem) {
        return Ok((eco.to_owned(), p.name.clone()));
    }
    if !matches!(
        p.ecosystem.to_ascii_lowercase().as_str(),
        "deb" | "rpm" | "apk"
    ) {
        return Err(OsSkip::Unsupported(p.ecosystem.clone()));
    }
    let release = qualifier(&p.purl, "distro")
        .and_then(|d| OsRelease::from_distro(&d))
        .ok_or(OsSkip::NoRelease)?;
    let Some(eco) = release.ecosystem() else {
        return Err(if crate::os::is_supported_distro(&release.id) {
            OsSkip::NoRelease
        } else {
            OsSkip::Unsupported(release.id)
        });
    };
    let name = qualifier(&p.purl, "upstream")
        .map(|u| u.split(" (").next().unwrap_or("").trim().to_owned())
        .filter(|n| !n.is_empty())
        .unwrap_or_else(|| p.name.clone());
    Ok((eco, name))
}

/// A transport for runs that must not touch the network (`--offline`).
struct NoNetwork;

impl Transport for NoNetwork {
    fn send(&self, _: &HttpRequest) -> Result<HttpResponse, TransportError> {
        Err(TransportError::Unreachable("offline".to_owned()))
    }
}

#[cfg(not(feature = "https"))]
struct NotBuilt;

#[cfg(not(feature = "https"))]
impl Transport for NotBuilt {
    fn send(&self, _: &HttpRequest) -> Result<HttpResponse, TransportError> {
        Err(TransportError::Unreachable(
            "built without the `https` feature".to_owned(),
        ))
    }
}

fn default_transport(ctx: &ScanContext) -> Arc<dyn Transport> {
    if ctx.net.offline {
        return Arc::new(NoNetwork);
    }
    #[cfg(feature = "https")]
    {
        Arc::new(crate::https::HttpsTransport::new(
            ctx.net.proxy_unix.clone(),
        ))
    }
    #[cfg(not(feature = "https"))]
    {
        Arc::new(NotBuilt)
    }
}

/// One finding-to-be for a package, independent of the file.
struct Hit {
    kind: HitKind,
    id: String,
    aliases: Vec<String>,
    severity: bellu_scan_finding::Severity,
    score: Option<f64>,
    vector: Option<String>,
    kev: Option<bool>,
    epss: Option<f64>,
    malicious: bool,
    fixed: String,
    summary: String,
    /// CPEs BSKG matched the package by, for display only (Req 15.17).
    cpe_matches: Vec<String>,
    source: AdvisorySource,
    /// Vulnerable symbols of each record of the group (Req 16.8); `None`
    /// for a record that lists none.
    symbols: Vec<Option<Symbols>>,
}

/// What a [`Hit`] reports.
#[derive(Clone, Copy, PartialEq, Eq)]
enum HitKind {
    Advisory,
    /// `bskg.deprecated` is true (Req 16.6).
    Deprecated,
    /// `bskg.end_of_life` is true (Req 16.7).
    EndOfLife,
}
/// CPE matches named in a description at most.
const MAX_CPES_SHOWN: usize = 5;

/// The Vulnerability Engine.
#[derive(Default)]
pub struct VulnEngine {
    transport: Option<Arc<dyn Transport>>,
    /// Time budget of the reachability analysis; `None` leaves it off.
    reachability: Option<Duration>,
}

impl VulnEngine {
    /// An Engine that builds the HTTPS transport from the run's settings.
    pub fn new() -> Self {
        VulnEngine::default()
    }

    /// An Engine that sends every request through `transport` (tests).
    pub fn with_transport(transport: Arc<dyn Transport>) -> Self {
        VulnEngine {
            transport: Some(transport),
            reachability: None,
        }
    }
    /// Turns symbol-level reachability on (Req 16.8-16.10). Each vulnerability
    /// Finding then carries `reachable`: `true` or `false` for a Go or Rust
    /// advisory that lists symbols and whose source could be analyzed within
    /// `budget`, `"unknown"` otherwise. The analysis reads and parses source
    /// files only; it never runs project code or a build.
    #[must_use]
    pub fn with_reachability(mut self, budget: Duration) -> Self {
        self.reachability = Some(budget);
        self
    }
}

fn client_config(ctx: &ScanContext) -> ClientConfig {
    let v = &ctx.settings.vuln;
    ClientConfig {
        bskg_url: v.bskg_url.clone(),
        bskg_key: v
            .bskg_key
            .as_ref()
            .filter(|k| !k.is_empty())
            .map(|k| ApiKey::new(k.expose())),
        osv_fallback: v.osv_fallback,
        offline: ctx.net.offline,
        serve_stale: v.serve_stale,
        ..ClientConfig::default()
    }
}

/// Matches one package against its advisories. `Err(())` means the package
/// was skipped (a warning is already in `warnings`).
fn hits_for(
    p: &Package,
    name: &str,
    osv_eco: &str,
    advisories: &[crate::record::Record],
    source: Source,
    warnings: &mut BTreeSet<(String, String)>,
) -> Result<Vec<Hit>, ()> {
    let pkg = PackageRef {
        ecosystem: osv_eco,
        name,
        version: &p.version,
    };
    let mut affected = Vec::new();
    for rec in advisories {
        match match_advisory(&pkg, &rec.osv) {
            Ok(m) => {
                for w in &m.warnings {
                    warnings.insert((WARN_RANGE_SKIPPED.to_owned(), w.to_string()));
                }
                if m.affected {
                    affected.push((rec, m.fixed));
                }
            }
            Err(MatchError::UnparseableVersion {
                package,
                version,
                reason,
            }) => {
                warnings.insert((
                    WARN_UNPARSEABLE_VERSION.to_owned(),
                    format!("package {package} version `{version}` cannot be compared ({reason}); skipped"),
                ));
                return Err(());
            }
            Err(MatchError::UnsupportedEcosystem(e)) => {
                warnings.insert((
                    WARN_UNSUPPORTED_ECOSYSTEM.to_owned(),
                    format!("no version comparer for ecosystem `{e}`"),
                ));
                return Err(());
            }
        }
    }
    let records: Vec<&crate::record::Record> = affected.iter().map(|(r, _)| *r).collect();
    let scheme = Scheme::for_ecosystem(osv_eco);
    let mut out = Vec::new();
    for g in group_records(&records) {
        let a = assess(&g.members);
        // Lowest fixed version above the installed one among the members.
        let fixed = affected
            .iter()
            .filter(|(r, _)| g.members.iter().any(|m| std::ptr::eq(*m, *r)))
            .filter_map(|(_, f)| f.as_deref())
            .filter_map(|f| scheme.and_then(|s| s.parse(f).ok()).map(|v| (v, f)))
            .min_by(|a, b| a.0.cmp(&b.0))
            .map(|(_, f)| f.to_owned())
            .unwrap_or_default();
        let summary = g
            .members
            .iter()
            .map(|r| r.summary.trim())
            .find(|s| !s.is_empty())
            .unwrap_or("")
            .to_owned();
        // BSKG's CPE matches are reported as returned; no local CPE
        // matching happens (Req 15.17).
        let cpe_matches: Vec<String> = g
            .members
            .iter()
            .filter_map(|r| r.bskg.as_ref())
            .flat_map(|b| b.cpe_matches.iter())
            .map(|c| c.trim())
            .filter(|c| !c.is_empty())
            .map(str::to_owned)
            .collect::<BTreeSet<_>>()
            .into_iter()
            .collect();
        out.push(Hit {
            kind: HitKind::Advisory,
            id: g.id,
            aliases: g.aliases,
            severity: a.severity,
            score: a.score,
            vector: a.vector,
            kev: a.kev,
            epss: a.epss,
            malicious: a.malicious,
            fixed,
            summary,
            cpe_matches,
            source: match source {
                Source::Bskg => AdvisorySource::Bskg,
                Source::Osv => AdvisorySource::Osv,
            },
            symbols: reach::group_symbols(osv_eco, name, &g.members),
        });
    }
    // Package-level flags ride on the advisory records BSKG returned for the
    // purl. Only an explicit `true` counts; absent is unknown (Req 15.8).
    let flagged = |f: fn(&crate::record::BskgData) -> Option<bool>| {
        advisories
            .iter()
            .filter_map(|r| r.bskg.as_ref())
            .any(|b| f(b) == Some(true))
    };
    for (kind, set) in [
        (HitKind::Deprecated, flagged(|b| b.deprecated)),
        (HitKind::EndOfLife, flagged(|b| b.end_of_life)),
    ] {
        if set {
            out.push(Hit {
                kind,
                id: String::new(),
                aliases: Vec::new(),
                severity: bellu_scan_finding::Severity::Low,
                score: None,
                vector: None,
                kev: None,
                epss: None,
                malicious: false,
                fixed: String::new(),
                summary: String::new(),
                cpe_matches: Vec::new(),
                source: match source {
                    Source::Bskg => AdvisorySource::Bskg,
                    Source::Osv => AdvisorySource::Osv,
                },
                symbols: Vec::new(),
            });
        }
    }
    Ok(out)
}

/// Finding for a deprecated or end-of-life package.
fn build_status_finding(
    p: &Package,
    h: &Hit,
    reachable: Option<Reachable>,
) -> Result<Finding, String> {
    let (rule_id, tag, id, what) = match h.kind {
        HitKind::EndOfLife => (
            RULE_END_OF_LIFE,
            TAG_END_OF_LIFE,
            "END-OF-LIFE",
            "is past end-of-life",
        ),
        _ => (
            RULE_DEPRECATED,
            TAG_DEPRECATED,
            "DEPRECATED",
            "is deprecated",
        ),
    };
    Finding::new(NewFinding {
        rule_id: rule_id.to_owned(),
        title: format!("{} {} {what}", p.name, p.version),
        description: format!(
            "{} {} {what}, according to the advisory data.",
            p.name, p.version
        ),
        severity: bellu_scan_finding::Severity::Low,
        file: p.source_file.clone(),
        lines: LineRange::whole_file(),
        evidence: format!("{}@{}", p.name, p.version),
        fingerprint: FingerprintSource::Package {
            purl: &p.purl,
            advisory_group: Some(id),
        },
        tags: vec![tag.to_owned()],
        engines: vec![EngineName::Vuln],
        resolution: None,
        details: Details::Vulnerability(VulnerabilityDetails {
            advisory_id: id.to_owned(),
            aliases: Vec::new(),
            purl: p.purl.clone(),
            installed_version: p.version.clone(),
            fixed_version: String::new(),
            cvss: None,
            cvss_vector: None,
            kev: None,
            epss: None,
            source: h.source,
            ignore_expired: None,
            reachable,
        }),
    })
    .map_err(|e| format!("{id}: {e}"))
}

fn build_finding(p: &Package, h: &Hit, reachable: Option<Reachable>) -> Result<Finding, String> {
    if h.kind != HitKind::Advisory {
        return build_status_finding(p, h, reachable);
    }
    let mut tags: BTreeSet<String> = std::iter::once(&h.id)
        .chain(&h.aliases)
        .filter(|i| i.starts_with("CVE-"))
        .cloned()
        .collect();
    if h.malicious {
        tags.insert(TAG_MALICIOUS.to_owned());
    }
    let mut description = format!("{} {} is affected by {}", p.name, p.version, h.id);
    if h.summary.is_empty() {
        description.push('.');
    } else {
        description.push_str(": ");
        description.push_str(&h.summary);
    }
    if !h.cpe_matches.is_empty() {
        let shown: Vec<&str> = h
            .cpe_matches
            .iter()
            .take(MAX_CPES_SHOWN)
            .map(String::as_str)
            .collect();
        description.push_str(" BSKG matched by CPE: ");
        description.push_str(&shown.join(", "));
        let more = h.cpe_matches.len().saturating_sub(MAX_CPES_SHOWN);
        if more > 0 {
            description.push_str(&format!(" and {more} more"));
        }
        description.push('.');
    }
    let resolution =
        (!h.fixed.is_empty()).then(|| format!("Upgrade {} to {} or later.", p.name, h.fixed));
    Finding::new(NewFinding {
        rule_id: RULE_ID.to_owned(),
        title: format!("{} in {} {}", h.id, p.name, p.version),
        description,
        severity: h.severity,
        file: p.source_file.clone(),
        lines: LineRange::whole_file(),
        evidence: format!("{}@{}", p.name, p.version),
        fingerprint: FingerprintSource::Package {
            purl: &p.purl,
            advisory_group: Some(&h.id),
        },
        tags: tags.into_iter().collect(),
        engines: vec![EngineName::Vuln],
        resolution,
        details: Details::Vulnerability(VulnerabilityDetails {
            advisory_id: h.id.clone(),
            aliases: h.aliases.clone(),
            purl: p.purl.clone(),
            installed_version: p.version.clone(),
            fixed_version: h.fixed.clone(),
            cvss: h.score,
            cvss_vector: h.vector.clone(),
            kev: h.kev,
            epss: h.epss,
            source: h.source,
            ignore_expired: None,
            reachable,
        }),
    })
    .map_err(|e| format!("{}: {e}", h.id))
}

/// The `reachable` value of one hit. Anything the analysis cannot decide is
/// `unknown` (Req 16.9).
fn reachability_of(analyzer: &mut Analyzer, h: &Hit) -> Reachable {
    if h.kind != HitKind::Advisory || h.symbols.is_empty() {
        return Reachable::Unknown;
    }
    let answers: Vec<Verdict> = h
        .symbols
        .iter()
        .map(|s| s.as_ref().map_or(Verdict::Unknown, |s| analyzer.verdict(s)))
        .collect();
    match reach::combine(&answers) {
        Verdict::Yes => Reachable::Yes,
        Verdict::No => Reachable::No,
        Verdict::Unknown => Reachable::Unknown,
    }
}

fn data_source(lookup: &Lookup) -> Option<String> {
    let used: BTreeSet<&str> = lookup
        .resolved
        .values()
        .map(|r| r.source.as_str())
        .collect();
    (!used.is_empty()).then(|| used.into_iter().collect::<Vec<_>>().join(","))
}

impl Engine for VulnEngine {
    fn name(&self) -> EngineName {
        EngineName::Vuln
    }

    fn version(&self) -> &'static str {
        ENGINE_VERSION
    }

    fn requires(&self) -> &'static [EngineName] {
        &[EngineName::Sbom]
    }

    fn wants(&self, _meta: &FileMeta) -> Interest {
        Interest::Skip
    }

    fn prepare(&self, _ctx: &ScanContext) -> Result<(), PrepareError> {
        Ok(())
    }

    fn scan_file(
        &self,
        _ctx: &ScanContext,
        _file: &FileInput,
        _budget: &Budget,
        _sink: &mut dyn Sink,
    ) -> Result<(), EngineError> {
        Ok(())
    }

    fn finish(&self, ctx: &ScanContext, sink: &mut dyn Sink) -> Result<EngineOutcome, EngineError> {
        let packages = ctx.artifacts.packages();
        let mut unsupported: BTreeSet<String> = BTreeSet::new();
        let mut unsupported_types: BTreeSet<String> = BTreeSet::new();
        let mut no_release: BTreeSet<String> = BTreeSet::new();
        // (package, OSV ecosystem, name to match, purl to look up)
        let mut candidates: Vec<(&Package, String, String, String)> = Vec::new();
        for p in &packages {
            if p.version.is_empty() || p.tags.iter().any(|t| t == "unpinned") {
                continue;
            }
            match package_target(p) {
                Ok((eco, name)) => {
                    let purl = if name == p.name {
                        p.purl.clone()
                    } else {
                        with_name(&p.purl, &name).unwrap_or_else(|| p.purl.clone())
                    };
                    candidates.push((p, eco, name, purl));
                }
                Err(OsSkip::NoRelease) => {
                    no_release.insert(p.purl.clone());
                }
                Err(OsSkip::Unsupported(what)) => {
                    unsupported.insert(p.purl.clone());
                    unsupported_types.insert(what);
                }
            }
        }
        if candidates.is_empty() && unsupported.is_empty() && no_release.is_empty() {
            return Ok(EngineOutcome::ran());
        }
        if !unsupported.is_empty() {
            sink.warning(Warning::new(
                WARN_UNSUPPORTED_ECOSYSTEM,
                format!(
                    "{} package(s) of ecosystem(s) without version rules were not checked: {}",
                    unsupported.len(),
                    unsupported_types.into_iter().collect::<Vec<_>>().join(", ")
                ),
            ));
        }
        if !no_release.is_empty() {
            sink.warning(Warning::new(
                WARN_OS_RELEASE_UNKNOWN,
                format!(
                    "{} OS package(s) were not checked because the distribution release is unknown (no `distro` in the purl)",
                    no_release.len()
                ),
            ));
        }

        let cfg = client_config(ctx);
        let transport = self
            .transport
            .clone()
            .unwrap_or_else(|| default_transport(ctx));
        let disabled;
        let advisories = match &ctx.cache {
            Some(c) => c.advisories(),
            None => {
                disabled = Cache::disabled();
                disabled.advisories()
            }
        };
        let client = VulnClient::new(&cfg, transport.as_ref(), advisories);
        let lookup = client.lookup(candidates.iter().map(|(_, _, _, purl)| purl.as_str()));
        for w in lookup.warnings.iter().cloned() {
            sink.warning(w);
        }

        let mut warnings: BTreeSet<(String, String)> = BTreeSet::new();
        // The budget starts here, after the lookups (Req 16.10).
        let mut analyzer = self
            .reachability
            .map(|b| Analyzer::new(ctx.target_root.clone(), b));
        let mut reach_memo: BTreeMap<(String, String), Reachable> = BTreeMap::new();
        let mut memo: BTreeMap<String, Option<Vec<Hit>>> = BTreeMap::new();
        for (p, eco, name, purl) in &candidates {
            let Some(q) = query_purl(purl) else {
                continue;
            };
            let Some(resolved) = lookup.resolved.get(&q) else {
                continue;
            };
            let key = format!("{eco}\u{0}{name}\u{0}{}\u{0}{q}", p.version);
            let hits = memo.entry(key).or_insert_with(|| {
                hits_for(
                    p,
                    name,
                    eco,
                    &resolved.advisories,
                    resolved.source,
                    &mut warnings,
                )
                .ok()
            });
            let Some(hits) = hits else { continue };
            for h in hits.iter() {
                let reachable = analyzer.as_mut().map(|a| {
                    *reach_memo
                        .entry((p.purl.clone(), h.id.clone()))
                        .or_insert_with(|| reachability_of(a, h))
                });
                match build_finding(p, h, reachable) {
                    Ok(f) => sink.finding(RawFinding::from(f)),
                    Err(e) => {
                        warnings.insert((WARN_FINDING_INVALID.to_owned(), e));
                    }
                }
            }
        }
        if analyzer.as_ref().is_some_and(Analyzer::timed_out) {
            sink.warning(Warning::new(
                WARN_REACHABILITY_TIMEOUT,
                "reachability analysis used up its time budget; the remaining findings have reachable `unknown`",
            ));
        }
        for (code, message) in warnings {
            sink.warning(Warning::new(code, message));
        }

        let unresolved = (lookup.unresolved.len() + unsupported.len() + no_release.len()) as u64;
        let mut outcome = match &lookup.failure {
            Some(reason) => EngineOutcome::failed(reason.clone()),
            None => EngineOutcome::ran(),
        };
        outcome.data_source = data_source(&lookup);
        outcome.unresolved_purls = Some(unresolved);
        Ok(outcome)
    }
}
