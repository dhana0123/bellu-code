//! The SBOM Engine: runs the parsers and hands packages and dependency edges
//! to the Core (Req 11, 12) and emits one `sbom.package` Finding per
//! (source file, purl) (Req 13). The CycloneDX writer merges the same
//! packages into one component per purl (Req 12.8).
use bellu_scan_core::{
    Artifact, Budget, Engine, EngineError, Interest, PrepareError, ScanContext, Sink,
};
use bellu_scan_finding::{
    Details, Engine as EngineName, Finding, FingerprintSource, LineRange, NewFinding, Package,
    SbomDetails, Severity, Warning,
};
use bellu_scan_walker::{FileInput, FileMeta};

use std::collections::HashSet;

use crate::detect::{self, Format, detect};
use crate::model::ParseCtx;
use crate::parse_file;

/// Part of the file-cache key; change it when parser output changes.
pub const ENGINE_VERSION: &str = "sbom-5";

/// Warning code for a malformed or truncated package file (Req 11.8).
pub const WARN_PARSE: &str = "sbom_parse_error";

/// Rule ID of every sbom Finding (Req 13.6).
pub const RULE_ID: &str = "sbom.package";

/// The Finding for one package of one source file (Req 13.1, 13.2, 13.5,
/// 13.6). `None` only when the Finding invariants fail, which a parsed
/// package cannot cause.
pub fn package_finding(p: &Package) -> Option<Finding> {
    let evidence = format!("{}@{}", p.name, p.version);
    Finding::new(NewFinding {
        rule_id: RULE_ID.to_owned(),
        title: format!("Package {} {}", p.name, p.version)
            .trim_end()
            .to_owned(),
        description: format!(
            "{} package {} declared in {} ({:?} dependency).",
            p.ecosystem, p.purl, p.source_file, p.relationship
        ),
        severity: Severity::Info,
        file: p.source_file.clone(),
        lines: LineRange::whole_file(),
        evidence,
        fingerprint: FingerprintSource::Package {
            purl: &p.purl,
            advisory_group: None,
        },
        tags: Vec::new(),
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
            licenses: p.licenses.clone(),
        }),
    })
    .ok()
}

/// The SBOM Engine.
#[derive(Debug, Default, Clone, Copy)]
pub struct SbomEngine;

impl Engine for SbomEngine {
    fn name(&self) -> EngineName {
        EngineName::Sbom
    }

    fn version(&self) -> &'static str {
        ENGINE_VERSION
    }

    fn wants(&self, meta: &FileMeta) -> Interest {
        match detect(meta.path.as_str(), meta.binary) {
            None => Interest::Skip,
            Some(f) if f.is_binary() => Interest::Binary,
            Some(_) => Interest::Text,
        }
    }

    fn prepare(&self, _ctx: &ScanContext) -> Result<(), PrepareError> {
        Ok(())
    }

    fn scan_file(
        &self,
        ctx: &ScanContext,
        file: &FileInput,
        budget: &Budget,
        sink: &mut dyn Sink,
    ) -> Result<(), EngineError> {
        if budget.expired() {
            return Ok(());
        }
        let path = file.meta.path.as_str();
        let Some(format) = detect(path, file.meta.binary) else {
            return Ok(());
        };
        if format == Format::Binary && !detect::looks_executable(&file.content) {
            return Ok(());
        }
        let pctx = ParseCtx {
            path,
            root: Some(&ctx.target_root),
            max_file_size: ctx.settings.limits.file_size,
        };
        let parsed = parse_file(format, &file.content, &pctx);
        let mut messages: Vec<String> = Vec::new();
        if let Some(e) = &parsed.error {
            messages.push(format!("{path}: {e}"));
        }
        messages.extend(parsed.warnings.iter().map(|w| format!("{path}: {w}")));
        for m in messages {
            sink.warning(Warning::new(WARN_PARSE, m).with_file(file.meta.path.clone()));
        }
        // One Finding per distinct purl in this file (Req 13.1, 13.3, 13.4).
        let mut seen: HashSet<&str> = HashSet::new();
        for p in &parsed.packages {
            if seen.insert(p.purl.as_str())
                && let Some(f) = package_finding(p)
            {
                sink.finding(f.into());
            }
        }
        if !parsed.packages.is_empty() {
            sink.artifact(Artifact::Packages(parsed.packages));
        }
        if !parsed.dependencies.is_empty() {
            sink.artifact(Artifact::Dependencies(parsed.dependencies));
        }
        Ok(())
    }
}
