//! The License_Engine: runs after the SBOM engine and reports packages whose
//! license is on `licenses.deny` (high) or not on `licenses.allow` (medium).
//! Its Findings carry the engine name `sbom` (Req 28.1).
use crate::classify::{MAX_TEXT_BYTES, Match, classify, is_license_file_name};
use crate::normalize::{NOASSERTION, normalize_all};
use crate::policy::{Policy, Verdict};
use bellu_scan_core::{
    Budget, Engine, EngineError, EngineOutcome, Interest, PrepareError, RawFinding, ScanContext,
    Sink,
};
use bellu_scan_finding::{
    Details, Engine as EngineName, Finding, FingerprintSource, Kind, LineRange, NewFinding,
    Package, Relationship, SbomDetails, Severity,
};
use bellu_scan_walker::{FileInput, FileMeta};
use std::collections::BTreeSet;

/// Part of the cache key; change it when output for the same input changes.
pub const ENGINE_VERSION: &str = "license-2";
/// Rule ID of a package whose license is on `licenses.deny`.
pub const RULE_DENIED: &str = "license.denied";
/// Rule ID of a package whose license is not on `licenses.allow`.
pub const RULE_NOT_ALLOWED: &str = "license.not-allowed";

/// Rule ID of the info Finding for a license text file that matches an SPDX
/// license text (Req 28.9).
pub const RULE_TEXT: &str = "license.text";
/// Metadata of the checks, which have no rule file, for
/// `RulePack::register_checks` so `--rules` and `--exclude-rules` accept them.
pub fn builtin_checks() -> Vec<bellu_scan_rules::RuleMeta> {
    let meta = |id: &str, title: &str, severity: Severity| bellu_scan_rules::RuleMeta {
        id: id.to_owned(),
        title: Some(title.to_owned()),
        message: title.to_owned(),
        severity,
        cwe: Vec::new(),
        owasp: Vec::new(),
        tags: vec!["license".to_owned()],
        languages: Vec::new(),
        author: "bellu-scan-maintainers".to_owned(),
        source: bellu_scan_rules::RULE_SOURCE.to_owned(),
        resolution: None,
        engine: EngineName::Sbom,
        kind: Kind::Sbom,
    };
    vec![
        meta(
            RULE_DENIED,
            "Package license is on licenses.deny",
            Severity::High,
        ),
        meta(
            RULE_NOT_ALLOWED,
            "Package license is not on licenses.allow",
            Severity::Medium,
        ),
        meta(
            RULE_TEXT,
            "License file matches an SPDX license text",
            Severity::Info,
        ),
    ]
}

/// The info Finding for a license text file classified as `m`.
pub fn license_text_finding(file: &bellu_scan_finding::RelPath, m: &Match) -> Option<Finding> {
    let pct = format!("{:.1}", m.similarity * 100.0);
    let mut description = format!(
        "The text of {file} matches the SPDX license {} with a similarity of {pct} percent.",
        m.id
    );
    if !m.same_text.is_empty() {
        description.push_str(&format!(
            " The SPDX list has the same text under {}; the file text cannot tell them apart.",
            m.same_text.join(", ")
        ));
    }
    Finding::new(NewFinding {
        rule_id: RULE_TEXT.to_owned(),
        title: format!("License file {file} is {}", m.id),
        description,
        severity: Severity::Info,
        file: file.clone(),
        lines: LineRange::whole_file(),
        evidence: format!("{} ({pct}%)", m.id),
        fingerprint: FingerprintSource::Snippet(m.id),
        tags: vec!["license".to_owned()],
        engines: vec![EngineName::Sbom],
        resolution: None,
        details: Details::Sbom(SbomDetails {
            name: m.id.to_owned(),
            version: String::new(),
            ecosystem: "license-text".to_owned(),
            purl: String::new(),
            cpe: None,
            relationship: Relationship::Unknown,
            source_file: file.clone(),
            licenses: vec![m.id.to_owned()],
        }),
    })
    .ok()
}

/// The Finding for one package, `None` when the verdict is `Permitted` or the
/// Finding invariants fail.
pub fn license_finding(p: &Package, policy: &Policy) -> Option<Finding> {
    let expr = normalize_all(&p.licenses);
    let (rule, severity, what) = match policy.evaluate(expr.as_ref()) {
        Verdict::Permitted => return None,
        Verdict::Denied => (RULE_DENIED, Severity::High, "is on licenses.deny"),
        Verdict::NotAllowed => (
            RULE_NOT_ALLOWED,
            Severity::Medium,
            "is not on licenses.allow",
        ),
    };
    let license = expr.map_or_else(|| NOASSERTION.to_owned(), |e| e.to_string());
    Finding::new(NewFinding {
        rule_id: rule.to_owned(),
        title: format!("License {license} of {} {what}", p.name),
        description: format!(
            "Package {} declared in {} has the license {license}, which {what}.",
            p.purl, p.source_file
        ),
        severity,
        file: p.source_file.clone(),
        lines: LineRange::whole_file(),
        evidence: format!("{}@{}: {license}", p.name, p.version),
        fingerprint: FingerprintSource::Package {
            purl: &p.purl,
            advisory_group: Some(rule),
        },
        tags: vec!["license".to_owned()],
        engines: vec![EngineName::Sbom],
        resolution: None,
        details: Details::Sbom(SbomDetails {
            name: p.name.clone(),
            version: p.version.clone(),
            ecosystem: p.ecosystem.clone(),
            purl: p.purl.clone(),
            cpe: p.cpe.clone(),
            relationship: p.relationship,
            source_file: p.source_file.clone(),
            licenses: vec![license],
        }),
    })
    .ok()
}

/// The License_Engine.
#[derive(Debug, Default, Clone, Copy)]
pub struct LicenseEngine;

fn policy(ctx: &ScanContext) -> Result<Policy, String> {
    let l = &ctx.settings.licenses;
    Policy::new(&l.allow, &l.deny).map_err(|v| {
        format!("`{v}` in licenses.allow or licenses.deny is not a valid SPDX license id")
    })
}

impl Engine for LicenseEngine {
    fn name(&self) -> EngineName {
        EngineName::License
    }
    fn selection_name(&self) -> EngineName {
        EngineName::Sbom
    }
    fn version(&self) -> &'static str {
        ENGINE_VERSION
    }
    fn requires(&self) -> &'static [EngineName] {
        &[EngineName::Sbom]
    }
    fn wants(&self, meta: &FileMeta) -> Interest {
        if !meta.binary && is_license_file_name(meta.path.as_str()) {
            Interest::Text
        } else {
            Interest::Skip
        }
    }
    fn prepare(&self, ctx: &ScanContext) -> Result<(), PrepareError> {
        policy(ctx).map(|_| ()).map_err(PrepareError::new)
    }
    fn scan_file(
        &self,
        ctx: &ScanContext,
        file: &FileInput,
        _: &Budget,
        sink: &mut dyn Sink,
    ) -> Result<(), EngineError> {
        if file.content.len() > MAX_TEXT_BYTES
            || !is_license_file_name(file.meta.path.as_str())
            || !ctx.check_enabled(RULE_TEXT)
        {
            return Ok(());
        }
        let text = String::from_utf8_lossy(&file.content);
        if let Some(f) = classify(&text).and_then(|m| license_text_finding(&file.meta.path, &m)) {
            sink.finding(RawFinding::from(f));
        }
        Ok(())
    }
    fn finish(&self, ctx: &ScanContext, sink: &mut dyn Sink) -> Result<EngineOutcome, EngineError> {
        let policy = policy(ctx).map_err(EngineError::new)?;
        if policy.is_empty() {
            return Ok(EngineOutcome::ran());
        }
        let mut seen = BTreeSet::new();
        for p in ctx.artifacts.packages() {
            if !seen.insert((p.purl.clone(), p.source_file.clone())) {
                continue;
            }
            let Some(f) = license_finding(&p, &policy) else {
                continue;
            };
            if ctx.check_enabled(f.rule_id()) {
                sink.finding(RawFinding::from(f));
            }
        }
        Ok(EngineOutcome::ran())
    }
}
