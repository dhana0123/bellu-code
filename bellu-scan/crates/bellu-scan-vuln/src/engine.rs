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

use bellu_scan_cache::Cache;
use bellu_scan_core::{
    Budget, Engine, EngineError, EngineOutcome, Interest, PrepareError, RawFinding, ScanContext,
    Sink,
};
use bellu_scan_finding::{
    AdvisorySource, Details, Engine as EngineName, Finding, FingerprintSource, LineRange,
    NewFinding, Package, VulnerabilityDetails, Warning,
};
use bellu_scan_walker::{FileInput, FileMeta};

use crate::client::{ApiKey, ClientConfig, Lookup, Source, VulnClient};
use crate::group::group_records;
use crate::purl::query_purl;
use crate::range::{MatchError, PackageRef, match_advisory};
use crate::severity::{TAG_MALICIOUS, assess};
use crate::transport::{HttpRequest, HttpResponse, Transport, TransportError};
use crate::version::Scheme;

/// Part of the cache key; change it when Findings for the same input change.
pub const ENGINE_VERSION: &str = "vuln-1";
/// Rule ID of every vulnerability Finding.
pub const RULE_ID: &str = "vuln.advisory";
/// Warning codes.
pub const WARN_UNPARSEABLE_VERSION: &str = "vuln_unparseable_version";
pub const WARN_RANGE_SKIPPED: &str = "vuln_range_skipped";
pub const WARN_UNSUPPORTED_ECOSYSTEM: &str = "vuln_unsupported_ecosystem";
pub const WARN_FINDING_INVALID: &str = "vuln_finding_invalid";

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
    source: AdvisorySource,
}

/// The Vulnerability Engine.
#[derive(Default)]
pub struct VulnEngine {
    transport: Option<Arc<dyn Transport>>,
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
        }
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
        ..ClientConfig::default()
    }
}

/// Matches one package against its advisories. `Err(())` means the package
/// was skipped (a warning is already in `warnings`).
fn hits_for(
    p: &Package,
    osv_eco: &str,
    advisories: &[crate::record::Record],
    source: Source,
    warnings: &mut BTreeSet<(String, String)>,
) -> Result<Vec<Hit>, ()> {
    let pkg = PackageRef {
        ecosystem: osv_eco,
        name: &p.name,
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
        out.push(Hit {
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
            source: match source {
                Source::Bskg => AdvisorySource::Bskg,
                Source::Osv => AdvisorySource::Osv,
            },
        });
    }
    Ok(out)
}

fn build_finding(p: &Package, h: &Hit) -> Result<Finding, String> {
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
        }),
    })
    .map_err(|e| format!("{}: {e}", h.id))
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
        let mut candidates: Vec<(&Package, &'static str)> = Vec::new();
        for p in &packages {
            if p.version.is_empty() || p.tags.iter().any(|t| t == "unpinned") {
                continue;
            }
            match osv_ecosystem(&p.ecosystem) {
                Some(eco) => candidates.push((p, eco)),
                None => {
                    unsupported.insert(p.purl.clone());
                    unsupported_types.insert(p.ecosystem.clone());
                }
            }
        }
        if candidates.is_empty() && unsupported.is_empty() {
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
        let lookup = client.lookup(candidates.iter().map(|(p, _)| p.purl.as_str()));
        for w in lookup.warnings.iter().cloned() {
            sink.warning(w);
        }

        let mut warnings: BTreeSet<(String, String)> = BTreeSet::new();
        let mut memo: BTreeMap<String, Option<Vec<Hit>>> = BTreeMap::new();
        for (p, eco) in &candidates {
            let Some(q) = query_purl(&p.purl) else {
                continue;
            };
            let Some(resolved) = lookup.resolved.get(&q) else {
                continue;
            };
            let key = format!("{eco}\u{0}{}\u{0}{q}", p.name);
            let hits = memo.entry(key).or_insert_with(|| {
                hits_for(p, eco, &resolved.advisories, resolved.source, &mut warnings).ok()
            });
            let Some(hits) = hits else { continue };
            for h in hits.iter() {
                match build_finding(p, h) {
                    Ok(f) => sink.finding(RawFinding::from(f)),
                    Err(e) => {
                        warnings.insert((WARN_FINDING_INVALID.to_owned(), e));
                    }
                }
            }
        }
        for (code, message) in warnings {
            sink.warning(Warning::new(code, message));
        }

        let unresolved = (lookup.unresolved.len() + unsupported.len()) as u64;
        let mut outcome = match &lookup.failure {
            Some(reason) => EngineOutcome::failed(reason.clone()),
            None => EngineOutcome::ran(),
        };
        outcome.data_source = data_source(&lookup);
        outcome.unresolved_purls = Some(unresolved);
        Ok(outcome)
    }
}
