//! The SBOM Engine with an imported inventory (`--sbom <file>`, Req 12.10).
//!
//! The imported packages and edges are handed to the Core in `finish`, so the
//! vuln Engine, which runs after the SBOM Engine, matches them like packages
//! read from lockfiles. By default the lockfile scan is off (the document is
//! the inventory); with `merge` both run.
use bellu_scan_core::{
    Artifact, Budget, Engine, EngineError, EngineOutcome, Interest, PrepareError, ScanContext, Sink,
};
use bellu_scan_finding::{Engine as EngineName, Warning};
use bellu_scan_walker::{FileInput, FileMeta};

use crate::engine::{ENGINE_VERSION, SbomEngine, package_finding};
use crate::import::{Imported, WARN_IMPORT};

/// [`SbomEngine`] plus an imported document.
#[derive(Debug, Clone)]
pub struct SbomImportEngine {
    imported: Imported,
    merge: bool,
}

impl SbomImportEngine {
    /// `merge`: also scan the Target's lockfiles.
    pub fn new(imported: Imported, merge: bool) -> Self {
        SbomImportEngine { imported, merge }
    }
}

impl Engine for SbomImportEngine {
    fn name(&self) -> EngineName {
        EngineName::Sbom
    }

    fn version(&self) -> &'static str {
        ENGINE_VERSION
    }

    fn wants(&self, meta: &FileMeta) -> Interest {
        if self.merge {
            SbomEngine.wants(meta)
        } else {
            Interest::Skip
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
        if self.merge {
            SbomEngine.scan_file(ctx, file, budget, sink)
        } else {
            Ok(())
        }
    }

    fn finish(
        &self,
        _ctx: &ScanContext,
        sink: &mut dyn Sink,
    ) -> Result<EngineOutcome, EngineError> {
        for w in &self.imported.warnings {
            sink.warning(Warning::new(WARN_IMPORT, w.clone()));
        }
        for p in &self.imported.packages {
            if let Some(f) = package_finding(p) {
                sink.finding(f.into());
            }
        }
        if !self.imported.packages.is_empty() {
            sink.artifact(Artifact::Packages(self.imported.packages.clone()));
        }
        if !self.imported.dependencies.is_empty() {
            sink.artifact(Artifact::Dependencies(self.imported.dependencies.clone()));
        }
        Ok(EngineOutcome::ran())
    }
}
