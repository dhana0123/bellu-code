//! The Engine contract: trait, sink, budget, context (design "Rust core
//! traits").

use std::collections::BTreeSet;
use std::fmt;
use std::path::PathBuf;
use std::sync::atomic::{AtomicU32, Ordering};
use std::sync::{Arc, Mutex, MutexGuard};
use std::time::{Duration, Instant};

use bellu_scan_cache::Cache;
use bellu_scan_config::Settings;
use bellu_scan_finding::{
    CryptoAsset, Dependency, Engine as EngineName, EngineState, EngineStatus, Finding, Package,
    Warning,
};
use bellu_scan_rules::RulePack;
use bellu_scan_walker::{FileInput, FileMeta, WalkOptions};

/// What an Engine wants to do with a file (Req 7.5).
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Interest {
    /// Do not call `scan_file`.
    Skip,
    /// Scan text files; binary files are not passed to this Engine.
    Text,
    /// Scan the file whether it is text or binary.
    Binary,
}

/// A Finding before severity normalization.
#[derive(Debug, Clone, PartialEq)]
pub struct RawFinding {
    /// The Finding with the Engine's own severity (the label).
    pub finding: Finding,
    /// A CVSS base score for the Core to map to a severity band
    /// (Req 3.1 to 3.3). `None` keeps the label.
    pub cvss: Option<f64>,
}

impl From<Finding> for RawFinding {
    fn from(finding: Finding) -> Self {
        RawFinding {
            finding,
            cvss: None,
        }
    }
}

/// Project-level data an Engine hands over besides Findings.
#[derive(Debug, Clone, PartialEq)]
pub enum Artifact {
    Packages(Vec<Package>),
    Dependencies(Vec<Dependency>),
    CryptoAssets(Vec<CryptoAsset>),
}

/// Where an Engine writes its results. Implementations are per thread and
/// merged by the Orchestrator.
pub trait Sink: Send {
    fn finding(&mut self, f: RawFinding);
    fn warning(&mut self, w: Warning);
    fn artifact(&mut self, a: Artifact);
}

/// A [`Sink`] that keeps everything in memory.
#[derive(Debug, Default)]
pub struct BufferSink {
    pub findings: Vec<RawFinding>,
    pub warnings: Vec<Warning>,
    pub artifacts: Vec<Artifact>,
}

impl Sink for BufferSink {
    fn finding(&mut self, f: RawFinding) {
        self.findings.push(f);
    }
    fn warning(&mut self, w: Warning) {
        self.warnings.push(w);
    }
    fn artifact(&mut self, a: Artifact) {
        self.artifacts.push(a);
    }
}

/// Cooperative time budget. Engines call [`Budget::expired`] in parsing
/// loops and between rules; nothing is interrupted from outside.
#[derive(Debug)]
pub struct Budget {
    deadline: Instant,
    checks: AtomicU32,
}

impl Budget {
    /// A budget that expires `limit` from now.
    pub fn new(limit: Duration) -> Self {
        let now = Instant::now();
        Budget {
            deadline: now
                .checked_add(limit)
                .unwrap_or(now + Duration::from_secs(86_400)),
            checks: AtomicU32::new(0),
        }
    }

    /// True once the deadline has passed. Counts the call.
    pub fn expired(&self) -> bool {
        self.checks.fetch_add(1, Ordering::Relaxed);
        Instant::now() >= self.deadline
    }

    /// How many times [`Budget::expired`] was called.
    pub fn checks(&self) -> u32 {
        self.checks.load(Ordering::Relaxed)
    }
}

/// Packages and dependency edges collected from the per-file phase, readable
/// by `finish` of later Engines (vuln reads what sbom produced).
#[derive(Debug, Default)]
pub struct ArtifactStore {
    packages: Mutex<Vec<Package>>,
    dependencies: Mutex<Vec<Dependency>>,
    crypto_assets: Mutex<Vec<CryptoAsset>>,
}

fn lock<T>(m: &Mutex<T>) -> MutexGuard<'_, T> {
    m.lock().unwrap_or_else(|p| p.into_inner())
}

impl ArtifactStore {
    pub fn add(&self, a: Artifact) {
        match a {
            Artifact::Packages(p) => lock(&self.packages).extend(p),
            Artifact::Dependencies(d) => lock(&self.dependencies).extend(d),
            Artifact::CryptoAssets(c) => lock(&self.crypto_assets).extend(c),
        }
    }

    /// A snapshot of all packages added so far, in insertion order.
    pub fn packages(&self) -> Vec<Package> {
        lock(&self.packages).clone()
    }

    /// A snapshot of all crypto assets added so far.
    pub fn crypto_assets(&self) -> Vec<CryptoAsset> {
        lock(&self.crypto_assets).clone()
    }
    /// A snapshot of all dependency edges added so far.
    pub fn dependencies(&self) -> Vec<Dependency> {
        lock(&self.dependencies).clone()
    }
}

/// Network policy derived from Settings (Req 14, 35).
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct NetPolicy {
    pub offline: bool,
    pub proxy_unix: Option<PathBuf>,
}

/// Read-only context shared by every Engine call.
pub struct ScanContext {
    pub settings: Arc<Settings>,
    pub rules: Arc<RulePack>,
    /// IDs of the rules that run: `(--rules or all) \ --exclude-rules`.
    pub selected_rules: Arc<BTreeSet<String>>,
    pub cache: Option<Arc<Cache>>,
    pub artifacts: Arc<ArtifactStore>,
    pub net: NetPolicy,
    pub target_root: PathBuf,
    /// The Walker options of this run (Ignore_File globs, `exclude`,
    /// `include`, `include_dirs`, `skip_tests`, `root_filesystem`), so
    /// engines that look at the tree themselves apply the same skip rules
    /// (Req 1.9). `select` is not set here.
    pub walk: Arc<WalkOptions>,
    /// Progress sink when `--progress` is on; engines may report through it.
    pub progress: Option<Arc<crate::progress::ProgressSink>>,
}

impl ScanContext {
    /// Whether a built-in check that runs in code (no rule file) is on:
    /// not in `rules.disable`, and listed in `rules.enable` when that list
    /// is not empty. Rule-file rules use `selected_rules` instead.
    pub fn check_enabled(&self, id: &str) -> bool {
        let r = &self.settings.rules;
        !r.disable.iter().any(|d| d == id)
            && (r.enable.is_empty() || r.enable.iter().any(|e| e == id))
    }
}

/// Error from `prepare`: a bad rule, regex or Rego module. The run exits
/// with code 2 before walking.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct PrepareError {
    pub message: String,
}

impl PrepareError {
    pub fn new(message: impl Into<String>) -> Self {
        PrepareError {
            message: message.into(),
        }
    }
}

impl fmt::Display for PrepareError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(&self.message)
    }
}

impl std::error::Error for PrepareError {}

/// Runtime error from `scan_file` or `finish`.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct EngineError {
    pub message: String,
}

impl EngineError {
    pub fn new(message: impl Into<String>) -> Self {
        EngineError {
            message: message.into(),
        }
    }
}

impl fmt::Display for EngineError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(&self.message)
    }
}

impl std::error::Error for EngineError {}

/// What an Engine reports when `finish` returns normally.
///
/// `Failed` here is an Engine-level result such as "both vulnerability
/// sources failed"; it is listed in `engines[]` but does not make the run
/// exit with code 3 (Req 5.9). An `Err` from `finish` does.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct EngineOutcome {
    pub state: EngineState,
    pub reason: Option<String>,
    pub data_source: Option<String>,
    pub unresolved_purls: Option<u64>,
}

impl EngineOutcome {
    pub fn ran() -> Self {
        EngineOutcome {
            state: EngineState::Ran,
            reason: None,
            data_source: None,
            unresolved_purls: None,
        }
    }

    pub fn skipped(reason: impl Into<String>) -> Self {
        EngineOutcome {
            state: EngineState::Skipped,
            reason: Some(reason.into()),
            ..EngineOutcome::ran()
        }
    }

    pub fn failed(reason: impl Into<String>) -> Self {
        EngineOutcome {
            state: EngineState::Failed,
            reason: Some(reason.into()),
            ..EngineOutcome::ran()
        }
    }

    pub(crate) fn into_status(self, name: EngineName) -> EngineStatus {
        EngineStatus {
            name,
            status: self.state,
            reason: self.reason,
            data_source: self.data_source,
            unresolved_purls: self.unresolved_purls,
        }
    }
}

/// One analysis Engine. The Orchestrator calls `prepare` once, `scan_file`
/// from several threads, then `finish` once.
pub trait Engine: Send + Sync {
    /// The Engine's own name, used for `requires` and the cache key.
    fn name(&self) -> EngineName;

    /// The name the user selects it by. Differs from `name` only for an
    /// Engine that runs under another one (`license` runs under `sbom`).
    fn selection_name(&self) -> EngineName {
        self.name()
    }

    /// Part of the file-cache key (Req 7.11, 7.12). Change it when output
    /// for the same input changes.
    fn version(&self) -> &'static str;

    /// Engines that must finish first. They are added to the run when not
    /// selected, and are not reported.
    fn requires(&self) -> &'static [EngineName] {
        &[]
    }

    /// Whether `scan_file` output may be stored in and served from the file
    /// cache. An Engine whose output depends on more than the file and the
    /// rules (for example live network answers) returns false.
    fn cacheable(&self) -> bool {
        true
    }

    fn wants(&self, meta: &FileMeta) -> Interest;

    /// Compiles rules and checks inputs. An error exits with code 2.
    fn prepare(&self, ctx: &ScanContext) -> Result<(), PrepareError>;

    /// Scans one file. `budget` is shared by all Engines on this file.
    /// Output that depends only on the file is cached; if the call emits an
    /// [`Artifact`], its result is not cached.
    fn scan_file(
        &self,
        ctx: &ScanContext,
        file: &FileInput,
        budget: &Budget,
        sink: &mut dyn Sink,
    ) -> Result<(), EngineError>;

    /// Project-level work after all files were scanned.
    fn finish(&self, ctx: &ScanContext, sink: &mut dyn Sink) -> Result<EngineOutcome, EngineError> {
        let _ = (ctx, sink);
        Ok(EngineOutcome::ran())
    }
}
