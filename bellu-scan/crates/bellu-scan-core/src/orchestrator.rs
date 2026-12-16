//! The Orchestrator: validation, scheduling, post-processing and exit code
//! (design "Run phases" and "Orchestrator").
//!
//! Phases: validate (no Engine runs; any error exits 2), walk and scan each
//! file with every interested Engine, `finish` per Engine in dependency
//! order, then severity normalization, dedupe, suppression, severity
//! threshold, sort and report assembly.

use std::collections::{BTreeMap, BTreeSet};
use std::fmt;
use std::num::NonZeroUsize;
use std::panic::{AssertUnwindSafe, catch_unwind};
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::{Arc, Mutex};
use std::time::Duration;

use bellu_scan_cache::{Cache, FileKey, FileResult};
use bellu_scan_config::{
    IgnoreDate, IgnoreEntry, IgnoreFile, InlineIndex, Settings, apply_suppressions,
    scan_inline_suppressions,
};
use bellu_scan_finding::{
    Baseline, Engine as EngineName, EngineState, EngineStatus, Finding, Report, Severity,
    SkipReason, Skipped, Tool, Warning, dedupe, output_order, severity_from_cvss, sha256_hex,
};
use bellu_scan_rules::{RulePack, SelectError, Selection};
use bellu_scan_walker::{
    FileInput, GitError, GitMode, GitSelection, WalkError, WalkEvent, WalkOptions,
};

use crate::engine::{
    Artifact, ArtifactStore, Budget, BufferSink, Engine, EngineError, Interest, NetPolicy,
    PrepareError, RawFinding, ScanContext,
};
use crate::exit::{ExitCode, exit_code};
use crate::plan::{Plan, plan};
use crate::progress::{EngineEndStatus, ProgressSink};
use crate::vex::{VexSource, apply_vex};

/// Time one file may use across all Engines (design "Budgets").
pub const PER_FILE_BUDGET: Duration = Duration::from_secs(30);

/// Warning code: an Engine panicked on a file (Req 40.9).
pub const WARN_PARSER_PANIC: &str = "parser_panic";
/// Warning code: an Engine returned an error for one file.
pub const WARN_ENGINE_ERROR: &str = "engine_error";
/// Warning code: Findings omitted because their Stable_ID is in the
/// Baseline_File (Req 6.7). Written only when at least one was omitted.
pub const WARN_BASELINE_SUPPRESSED: &str = "baseline_suppressed";
/// Warning code: the per-file budget ran out before every Engine ran.
pub const WARN_FILE_TIMEOUT: &str = "file_timeout";

/// Everything one scan needs. Argument parsing and config loading happen
/// before this: see [`crate::parse_engines`] and `bellu-scan-config`.
pub struct ScanRequest {
    pub target: PathBuf,
    /// Resolved settings: Engines, severity threshold, limits, rule
    /// enable/disable lists.
    pub settings: Settings,
    pub threads: Option<NonZeroUsize>,
    /// `--fail-on`.
    pub fail_on: Option<Severity>,
    pub rules: Arc<RulePack>,
    pub ignore_file: Option<IgnoreFile>,
    pub cache: Option<Arc<Cache>>,
    /// Version string for `tool.version` in the report.
    pub tool_version: String,
    /// Current UTC date for ignore expiry.
    pub today: IgnoreDate,
}

/// A run that stopped before any Engine scanned. Exit code 2.
#[derive(Debug)]
pub enum ScanError {
    /// The Target does not exist or is not readable (Req 1.4).
    Target { path: PathBuf, message: String },
    /// `--rules` or `--exclude-rules` names an unknown rule (Req 1.14).
    Rules(SelectError),
    /// An Engine rejected its rules or inputs.
    Prepare {
        engine: EngineName,
        error: PrepareError,
    },
    /// The walker could not start.
    Walk(WalkError),
    /// `--diff` or `--staged` could not select files (Req 6.13, 6.14).
    Git(GitError),
    /// `--incremental` needs the cache (Req 7.17).
    IncrementalNeedsCache,
}

impl ScanError {
    /// Always [`ExitCode::Usage`].
    pub fn exit_code(&self) -> ExitCode {
        ExitCode::Usage
    }
}

impl fmt::Display for ScanError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            ScanError::Target { path, message } => {
                write!(f, "cannot read target {}: {message}", path.display())
            }
            ScanError::Rules(e) => e.fmt(f),
            ScanError::Prepare { engine, error } => write!(f, "engine {engine}: {error}"),
            ScanError::Walk(e) => e.fmt(f),
            ScanError::Git(e) => e.fmt(f),
            ScanError::IncrementalNeedsCache => f.write_str(
                "--incremental needs the file cache; remove --no-cache or fix the cache directory",
            ),
        }
    }
}

impl std::error::Error for ScanError {}

/// The result of a completed scan.
#[derive(Debug)]
pub struct ScanOutcome {
    pub report: Report,
    /// Written by the caller after the report (Req 6.2: exit after output).
    pub exit: ExitCode,
    /// The Stable_IDs of all non-suppressed Findings at or above the severity
    /// threshold, including those a `--baseline` omitted. `Some` only when
    /// [`Orchestrator::capture_baseline`] was set (Req 6.9).
    pub baseline: Option<Baseline>,
    /// Messages for standard error; non-empty exactly when `exit` is
    /// [`ExitCode::Internal`].
    pub internal_errors: Vec<String>,
    /// File counts of an `--incremental` scan; `None` without the flag.
    pub incremental: Option<IncrementalStats>,
}

/// What an `--incremental` scan did (Req 7.17).
#[derive(Debug, Clone, Copy, PartialEq, Eq, Default)]
pub struct IncrementalStats {
    /// Files at least one Engine had to run on.
    pub rescanned: usize,
    /// Files served entirely from cached results of an unchanged file.
    pub reused: usize,
    /// No record of an earlier scan of this Target existed.
    pub first_run: bool,
}

/// Runs the registered Engines.
pub struct Orchestrator {
    engines: Vec<Arc<dyn Engine>>,
    baseline: Option<Arc<Baseline>>,
    stream: Option<Arc<StreamSink>>,
    progress: Option<Arc<ProgressSink>>,
    capture_baseline: bool,
    no_walk: bool,
    root_filesystem: bool,
    git: Option<GitMode>,
    incremental: bool,
    vex: Option<Arc<dyn VexSource>>,
    extra_findings: Vec<Finding>,
}
/// Receives each Finding as an Engine produces it (`--stream`, Req 1.16).
pub type StreamSink = dyn Fn(&Finding) + Send + Sync;
/// What `--stream` emits: Findings of reported Engines at or above the
/// severity threshold and not in the baseline.
struct Streamer<'a> {
    sink: &'a StreamSink,
    threshold: Severity,
    baseline: Option<&'a Baseline>,
}
impl Streamer<'_> {
    fn emit(&self, f: &Finding) {
        if f.severity() >= self.threshold
            && !self.baseline.is_some_and(|b| b.contains(f.stable_id()))
        {
            (self.sink)(f);
        }
    }
}

#[derive(Default)]
struct Collected {
    findings: Vec<Finding>,
    warnings: Vec<Warning>,
    skipped: Vec<Skipped>,
    artifacts: Vec<Artifact>,
    inline: InlineIndex,
    incremental: Option<IncrementalStats>,
}

/// State of an `--incremental` scan shared by the walker threads.
struct Incremental {
    /// Digests of the last scan of the Target; empty on the first run.
    prev: BTreeMap<String, String>,
    /// Digests of this scan.
    seen: Mutex<BTreeMap<String, String>>,
    rescanned: AtomicUsize,
    reused: AtomicUsize,
}

struct FileScan<'a> {
    ctx: &'a ScanContext,
    engines: &'a [Arc<dyn Engine>],
    order: &'a [usize],
    reported: &'a BTreeSet<EngineName>,
    cache: Option<bellu_scan_cache::FileCache<'a>>,
    stream: Option<&'a Streamer<'a>>,
    progress: Option<&'a ProgressSink>,
    rule_pack_version: &'a str,
    rules_hash: &'a str,
    incremental: Option<&'a Incremental>,
}

fn lock<T>(m: &Mutex<T>) -> std::sync::MutexGuard<'_, T> {
    m.lock().unwrap_or_else(|p| p.into_inner())
}

fn normalize(raw: RawFinding, warnings: &mut Vec<Warning>) -> Finding {
    let RawFinding { mut finding, cvss } = raw;
    if cvss.is_some() {
        let (sev, warn) = severity_from_cvss(cvss, finding.severity(), finding.rule_id());
        finding.set_severity(sev);
        warnings.extend(warn);
    }
    finding
}

fn panic_text(p: &(dyn std::any::Any + Send)) -> String {
    p.downcast_ref::<&str>()
        .map(|s| (*s).to_owned())
        .or_else(|| p.downcast_ref::<String>().cloned())
        .unwrap_or_else(|| "panic".to_owned())
}

impl FileScan<'_> {
    fn emit(&self, findings: &[Finding]) {
        if let Some(s) = self.stream {
            findings.iter().for_each(|f| s.emit(f));
        }
    }
    /// Runs every interested Engine on one file.
    fn scan(&self, file: &FileInput, out: &mut Collected) {
        if let Some(p) = self.progress {
            p.file(file.meta.path.as_str());
        }
        let budget = Budget::new(PER_FILE_BUDGET);
        let digest = std::cell::OnceCell::new();
        let mut produced = false;
        // Under --incremental a changed file is rescanned: its cached
        // results, if any, belong to other content.
        let unchanged = self.incremental.map(|inc| {
            let d = digest.get_or_init(|| sha256_hex(&file.content));
            lock(&inc.seen).insert(file.meta.path.as_str().to_owned(), d.clone());
            inc.prev.get(file.meta.path.as_str()) == Some(d)
        });
        let (mut ran, mut any_hit) = (false, false);
        for &i in self.order {
            let engine = &self.engines[i];
            match engine.wants(&file.meta) {
                Interest::Skip => continue,
                Interest::Text if file.meta.binary => continue,
                Interest::Text | Interest::Binary => {}
            }
            if budget.expired() {
                out.warnings.push(
                    Warning::new(WARN_FILE_TIMEOUT, "per-file time budget exhausted")
                        .with_file(file.meta.path.clone()),
                );
                break;
            }
            let keep = self.reported.contains(&engine.selection_name());
            let key_digest = || digest.get_or_init(|| sha256_hex(&file.content)).as_str();
            let key = self
                .cache
                .as_ref()
                .filter(|_| engine.cacheable())
                .map(|_| FileKey {
                    file_digest: key_digest(),
                    engine: engine.name(),
                    engine_version: engine.version(),
                    rule_pack_version: self.rule_pack_version,
                    rules_hash: self.rules_hash,
                });
            if let (Some(cache), Some(key)) = (&self.cache, &key)
                && unchanged != Some(false)
                && let Some(cached) = cache.get(&file.meta.path, key)
            {
                any_hit = true;
                produced |= !cached.findings.is_empty();
                if keep {
                    self.emit(&cached.findings);
                    out.findings.extend(cached.findings);
                }
                out.warnings.extend(cached.warnings);
                continue;
            }
            ran = true;
            let mut sink = BufferSink::default();
            let run = catch_unwind(AssertUnwindSafe(|| {
                engine.scan_file(self.ctx, file, &budget, &mut sink)
            }));
            let path = file.meta.path.clone();
            match run {
                Err(p) => out.warnings.push(
                    Warning::new(
                        WARN_PARSER_PANIC,
                        format!("engine {} panicked: {}", engine.name(), panic_text(&*p)),
                    )
                    .with_file(path),
                ),
                Ok(Err(e)) => out.warnings.push(
                    Warning::new(WARN_ENGINE_ERROR, format!("engine {}: {e}", engine.name()))
                        .with_file(path),
                ),
                Ok(Ok(())) => {
                    let mut warnings = sink.warnings;
                    let findings: Vec<Finding> = sink
                        .findings
                        .into_iter()
                        .map(|r| normalize(r, &mut warnings))
                        .collect();
                    if let (Some(cache), Some(key)) = (&self.cache, &key)
                        && sink.artifacts.is_empty()
                    {
                        cache.put(
                            &file.meta.path,
                            key,
                            &FileResult {
                                findings: findings.clone(),
                                warnings: warnings.clone(),
                            },
                        );
                    }
                    produced |= !findings.is_empty();
                    if keep {
                        self.emit(&findings);
                        out.findings.extend(findings);
                    }
                    out.warnings.extend(warnings);
                    out.artifacts.extend(sink.artifacts);
                }
            }
        }
        if let Some(inc) = self.incremental {
            if ran {
                inc.rescanned.fetch_add(1, Ordering::Relaxed);
            } else if any_hit {
                inc.reused.fetch_add(1, Ordering::Relaxed);
            }
        }
        if produced
            && !file.meta.binary
            && let Ok(text) = std::str::from_utf8(&file.content)
        {
            let inline = scan_inline_suppressions(text);
            if !inline.is_empty() {
                out.inline
                    .insert(file.meta.path.as_str().to_owned(), inline);
            }
        }
    }
}

/// Adds inline suppressions for files that have findings but no index entry
/// yet. `scan_file` indexes files it saw findings for; findings emitted from
/// `finish` (IaC Terraform, crypto material, oversized model files) have no
/// such entry, so their files are read here. Files over the size limit,
/// unreadable and non-UTF-8 files are left out.
fn complete_inline_index(inline: &mut InlineIndex, findings: &[Finding], ctx: &ScanContext) {
    let max = ctx.settings.limits.file_size;
    for f in findings {
        let rel = f.file().as_str();
        if inline.contains_key(rel) {
            continue;
        }
        let path = if ctx.target_root.is_file() {
            ctx.target_root.clone()
        } else {
            ctx.target_root.join(rel)
        };
        let Ok(meta) = std::fs::metadata(&path) else {
            continue;
        };
        if !meta.is_file() || meta.len() > max {
            continue;
        }
        let Ok(text) = std::fs::read_to_string(&path) else {
            continue;
        };
        let index = scan_inline_suppressions(&text);
        // An empty entry also marks the file as checked.
        inline.insert(rel.to_owned(), index);
    }
}

fn check_target(target: &Path) -> Result<(), ScanError> {
    let err = |e: std::io::Error| ScanError::Target {
        path: target.to_path_buf(),
        message: e.to_string(),
    };
    let meta = std::fs::metadata(target).map_err(err)?;
    if meta.is_dir() {
        std::fs::read_dir(target).map(drop).map_err(err)
    } else {
        std::fs::File::open(target).map(drop).map_err(err)
    }
}

fn walk_options(
    settings: &Settings,
    threads: Option<NonZeroUsize>,
    ig: Option<&IgnoreFile>,
) -> WalkOptions {
    let mut ignore_globs = settings.exclude.clone();
    if let Some(ig) = ig {
        for e in ig.entries() {
            if let IgnoreEntry::Path(g) = e {
                ignore_globs.push(g.as_str().to_owned());
            }
        }
    }
    WalkOptions {
        threads,
        max_file_size: settings.limits.file_size,
        max_files: usize::try_from(settings.limits.file_count).unwrap_or(usize::MAX),
        max_depth: None,
        include_dirs: settings.include_dirs.clone(),
        ignore_globs,
        include_globs: settings.include.clone(),
        select: None,
        root_filesystem: false,
        skip_tests: !settings.include_tests,
    }
}

fn convert_skip(r: bellu_scan_walker::SkipReason) -> SkipReason {
    use bellu_scan_walker::SkipReason as W;
    match r {
        W::TooLarge => SkipReason::TooLarge,
        W::Unreadable => SkipReason::Unreadable,
        W::SymlinkOutsideTarget => SkipReason::SymlinkOutsideTarget,
        W::Binary => SkipReason::Binary,
    }
}

/// Hash of everything about the selected rules that can change a result.
fn rules_hash(pack: &RulePack, selected: &BTreeSet<String>, checks: &[String]) -> String {
    let mut text = String::new();
    for id in checks {
        text.push_str(&format!("check:{id}\n"));
    }
    for id in selected {
        if let Some(r) = pack.get(id) {
            text.push_str(&format!("{r:?}\n"));
        }
    }
    sha256_hex(text.as_bytes())
}

/// Status of one selected name: `failed` beats `ran` beats `skipped`.
fn merge_status(name: EngineName, parts: Vec<EngineStatus>) -> EngineStatus {
    let pick = |s: EngineState| parts.iter().find(|p| p.status == s).cloned();
    pick(EngineState::Failed)
        .or_else(|| pick(EngineState::Ran))
        .or_else(|| parts.first().cloned())
        .unwrap_or_else(|| EngineStatus::skipped(name, "engine not available in this build"))
}

impl Orchestrator {
    /// An Orchestrator over the given Engines. Selected names without a
    /// registered Engine are reported as `skipped`.
    pub fn new(engines: Vec<Arc<dyn Engine>>) -> Self {
        Orchestrator {
            engines,
            baseline: None,
            stream: None,
            progress: None,
            capture_baseline: false,
            no_walk: false,
            root_filesystem: false,
            git: None,
            incremental: false,
            vex: None,
            extra_findings: Vec::new(),
        }
    }
    /// Findings made by the caller from something outside the walked files
    /// (the base-image update finding of an image, task 21.48). They go
    /// through the same suppression, severity, baseline, VEX and exit code
    /// rules as Engine findings.
    #[must_use]
    pub fn extra_findings(mut self, findings: Vec<Finding>) -> Self {
        self.extra_findings = findings;
        self
    }
    /// Applies a VEX document to the vulnerability Findings left after the
    /// Ignore_File (`--vex`, Req 16.2, 16.3).
    #[must_use]
    pub fn vex(mut self, vex: Arc<dyn VexSource>) -> Self {
        self.vex = Some(vex);
        self
    }
    /// Scans only the files `mode` selects (`--diff`, `--staged`, Req 6.11
    /// to 6.16). An unusable repository or ref is a [`ScanError::Git`].
    #[must_use]
    pub fn git_selection(mut self, mode: GitMode) -> Self {
        self.git = Some(mode);
        self
    }
    /// Reuses cached results for files whose digest did not change since the
    /// last scan of the Target and rescans the others (Req 7.17).
    #[must_use]
    pub fn incremental(mut self) -> Self {
        self.incremental = true;
        self
    }
    /// Omits Findings whose Stable_ID is in `baseline` from the report, the
    /// stream and the `--fail-on` evaluation (Req 6.7).
    #[must_use]
    pub fn baseline(mut self, baseline: Baseline) -> Self {
        self.baseline = Some(Arc::new(baseline));
        self
    }
    /// Calls `sink` for each Finding as soon as an Engine produces it
    /// (Req 1.16). Dedupe and suppression need the whole result, so the
    /// stream can hold a Finding the final report later merges or suppresses.
    #[must_use]
    pub fn stream(mut self, sink: Arc<StreamSink>) -> Self {
        self.stream = Some(sink);
        self
    }

    /// Reports engine start/end events, file events and completion percent
    /// to `sink` (`--progress`). Never changes the scan result.
    #[must_use]
    pub fn stream_progress(mut self, sink: Arc<ProgressSink>) -> Self {
        self.progress = Some(sink);
        self
    }
    /// Reads no file of the Target: only the Engines' `finish` phase runs
    /// (`--sbom` without a Target, Req 12.10).
    #[must_use]
    pub fn no_walk(mut self) -> Self {
        self.no_walk = true;
        self
    }
    /// The Target is an unpacked image or a root file system: the walk reads
    /// no ignore files from it, walks `node_modules`-like directories and does
    /// not leave the Target's file system, and inline suppression comments in it
    /// are ignored (Req 27.1, 27.9, 27.11). See
    /// [`bellu_scan_walker::WalkOptions::root_filesystem`].
    #[must_use]
    pub fn root_filesystem(mut self) -> Self {
        self.root_filesystem = true;
        self
    }
    /// Fills [`ScanOutcome::baseline`] (Req 6.9).
    #[must_use]
    pub fn capture_baseline(mut self) -> Self {
        self.capture_baseline = true;
        self
    }

    /// Validates, scans and post-processes. `Err` means no Engine scanned
    /// anything (exit code 2).
    pub fn run(&self, req: ScanRequest) -> Result<ScanOutcome, ScanError> {
        // Phase 1: validate.
        check_target(&req.target)?;
        if self.incremental && !req.cache.as_ref().is_some_and(|c| c.is_enabled()) {
            return Err(ScanError::IncrementalNeedsCache);
        }
        let git_sel = match &self.git {
            Some(mode) => Some(GitSelection::resolve(&req.target, mode).map_err(ScanError::Git)?),
            None => None,
        };
        let selection = Selection {
            enable: req.settings.rules.enable.clone(),
            disable: req.settings.rules.disable.clone(),
            ..Selection::default()
        };
        let selected_rules: BTreeSet<String> = req
            .rules
            .select(&selection)
            .map_err(ScanError::Rules)?
            .into_iter()
            .map(|r| r.meta.id.clone())
            .collect();
        let plan = plan(&self.engines, &req.settings.engines);
        let target_root = std::fs::canonicalize(&req.target).map_err(|e| ScanError::Target {
            path: req.target.clone(),
            message: e.to_string(),
        })?;
        // Checks without a rule file are part of the hash too, so turning
        // one off never serves cached Findings of an earlier run.
        let selected_checks: Vec<String> = req
            .rules
            .select_checks(&selection)
            .map_err(ScanError::Rules)?
            .into_iter()
            .map(|c| c.id.clone())
            .collect();
        let rules_hash = rules_hash(&req.rules, &selected_rules, &selected_checks);
        let mut walk = walk_options(&req.settings, req.threads, req.ignore_file.as_ref());
        walk.root_filesystem = self.root_filesystem;
        let ctx = ScanContext {
            net: NetPolicy {
                offline: req.settings.offline,
                proxy_unix: req.settings.proxy_unix.clone(),
            },
            settings: Arc::new(req.settings.clone()),
            rules: Arc::clone(&req.rules),
            selected_rules: Arc::new(selected_rules),
            cache: req.cache.clone(),
            artifacts: Arc::new(ArtifactStore::default()),
            target_root,
            walk: Arc::new(walk),
            progress: self.progress.clone(),
        };
        for &i in &plan.order {
            let e = &self.engines[i];
            e.prepare(&ctx).map_err(|error| ScanError::Prepare {
                engine: e.name(),
                error,
            })?;
        }

        // Phase 2: walk and scan.
        let streamer = self.stream.as_deref().map(|sink| Streamer {
            sink,
            threshold: req.settings.severity,
            baseline: self.baseline.as_deref(),
        });
        if let Some(p) = &self.progress {
            p.set_engine_total(plan.order.len() + plan.blocked.len());
            for &i in &plan.order {
                p.engine_start(&self.engines[i].name().to_string());
            }
        }
        let mut collected = if self.no_walk {
            Collected::default()
        } else {
            self.scan_files(&req, &ctx, &plan, &rules_hash, streamer.as_ref(), git_sel)?
        };
        for a in std::mem::take(&mut collected.artifacts) {
            ctx.artifacts.add(a);
        }

        for f in &self.extra_findings {
            if let Some(s) = streamer.as_ref() {
                s.emit(f);
            }
            collected.findings.push(f.clone());
        }
        // Phase 3: finish in dependency order.
        let mut internal_errors = Vec::new();
        let statuses = self.finish(
            &ctx,
            &plan,
            &mut collected,
            &mut internal_errors,
            streamer.as_ref(),
        );

        // Phase 4: post-process.
        if let Some(p) = &self.progress {
            p.finish();
        }
        let incremental = collected.incremental.take();
        let mut outcome = self.assemble(&req, &ctx, &plan, collected, statuses, internal_errors);
        outcome.incremental = incremental;
        Ok(outcome)
    }

    fn scan_files(
        &self,
        req: &ScanRequest,
        ctx: &ScanContext,
        plan: &Plan,
        rules_hash: &str,
        stream: Option<&Streamer<'_>>,
        selection: Option<GitSelection>,
    ) -> Result<Collected, ScanError> {
        let partial = selection.is_some();
        let file_cache = req
            .cache
            .as_deref()
            .filter(|c| c.is_enabled())
            .map(|c| c.files(&ctx.target_root));
        let incremental = self.incremental.then(|| {
            let prev = file_cache.as_ref().and_then(|c| c.load_index());
            (
                prev.is_none(),
                Incremental {
                    prev: prev.unwrap_or_default(),
                    seen: Mutex::new(BTreeMap::new()),
                    rescanned: AtomicUsize::new(0),
                    reused: AtomicUsize::new(0),
                },
            )
        });
        let scan = FileScan {
            ctx,
            engines: &self.engines,
            order: &plan.order,
            reported: &plan.reported,
            cache: file_cache.clone(),
            rule_pack_version: req.rules.version(),
            rules_hash,
            stream,
            progress: self.progress.as_deref(),
            incremental: incremental.as_ref().map(|(_, i)| i),
        };
        let shared = Mutex::new(Collected::default());
        let mut opts = WalkOptions::clone(&ctx.walk);
        opts.select = selection;
        bellu_scan_walker::walk(&req.target, &opts, |ev| match ev {
            WalkEvent::File(file) => {
                let mut local = Collected::default();
                scan.scan(&file, &mut local);
                let mut all = lock(&shared);
                all.findings.append(&mut local.findings);
                all.warnings.append(&mut local.warnings);
                all.artifacts.append(&mut local.artifacts);
                all.inline.append(&mut local.inline);
            }
            WalkEvent::Skipped(s) => lock(&shared).skipped.push(Skipped {
                file: s.file,
                reason: convert_skip(s.reason),
            }),
            WalkEvent::Warning(w) => {
                let mut warning = Warning::new(w.code, w.message);
                warning.file = w.file;
                lock(&shared).warnings.push(warning);
            }
        })
        .map_err(ScanError::Walk)?;
        let mut collected = shared.into_inner().unwrap_or_else(|p| p.into_inner());
        if let (Some((first_run, inc)), Some(files)) = (incremental, &file_cache) {
            let mut index = if partial { inc.prev } else { BTreeMap::new() };
            index.extend(inc.seen.into_inner().unwrap_or_else(|p| p.into_inner()));
            files.store_index(&index);
            collected.incremental = Some(IncrementalStats {
                rescanned: inc.rescanned.into_inner(),
                reused: inc.reused.into_inner(),
                first_run,
            });
        }
        Ok(collected)
    }

    /// Runs `finish` for each planned Engine and returns the status of every
    /// registered Engine that was selected or required.
    fn finish(
        &self,
        ctx: &ScanContext,
        plan: &Plan,
        collected: &mut Collected,
        internal_errors: &mut Vec<String>,
        stream: Option<&Streamer<'_>>,
    ) -> Vec<(EngineName, EngineStatus)> {
        let mut statuses: Vec<(EngineName, EngineStatus)> = Vec::new();
        let mut failed: BTreeSet<EngineName> = BTreeSet::new();
        for (&i, reason) in &plan.blocked {
            let e = &self.engines[i];
            if let Some(p) = &self.progress {
                let n = e.name().to_string();
                p.engine_start(&n);
                p.engine_end(&n, EngineEndStatus::Skipped);
            }
            statuses.push((
                e.selection_name(),
                EngineStatus::skipped(e.name(), reason.clone()),
            ));
        }
        for &i in &plan.order {
            let e = &self.engines[i];
            let name = e.name();
            if let Some(dep) = e.requires().iter().find(|r| failed.contains(r)) {
                failed.insert(name);
                if let Some(p) = &self.progress {
                    p.engine_end(&name.to_string(), EngineEndStatus::Skipped);
                }
                statuses.push((
                    e.selection_name(),
                    EngineStatus::skipped(name, format!("required engine {dep} failed")),
                ));
                continue;
            }
            let mut sink = BufferSink::default();
            let run = catch_unwind(AssertUnwindSafe(|| e.finish(ctx, &mut sink)));
            let result: Result<_, EngineError> = match run {
                Ok(r) => r,
                Err(p) => Err(EngineError::new(format!("panic: {}", panic_text(&*p)))),
            };
            let status = match result {
                Ok(outcome) => {
                    let mut warnings = sink.warnings;
                    let keep = plan.reported.contains(&e.selection_name());
                    for raw in sink.findings {
                        let f = normalize(raw, &mut warnings);
                        if keep {
                            if let Some(s) = stream {
                                s.emit(&f);
                            }
                            collected.findings.push(f);
                        }
                    }
                    collected.warnings.extend(warnings);
                    for a in sink.artifacts {
                        ctx.artifacts.add(a);
                    }
                    if outcome.state == EngineState::Failed {
                        failed.insert(name);
                    }
                    outcome.into_status(name)
                }
                Err(err) => {
                    internal_errors.push(format!("engine {name}: {err}"));
                    failed.insert(name);
                    EngineStatus::failed(name, err.to_string())
                }
            };
            if let Some(p) = &self.progress {
                let end = match status.status {
                    EngineState::Ran => EngineEndStatus::Ran,
                    EngineState::Skipped => EngineEndStatus::Skipped,
                    EngineState::Failed => EngineEndStatus::Failed,
                };
                p.engine_end(&name.to_string(), end);
            }
            statuses.push((e.selection_name(), status));
        }
        statuses
    }

    fn assemble(
        &self,
        req: &ScanRequest,
        ctx: &ScanContext,
        plan: &Plan,
        collected: Collected,
        statuses: Vec<(EngineName, EngineStatus)>,
        internal_errors: Vec<String>,
    ) -> ScanOutcome {
        let Collected {
            findings,
            mut warnings,
            mut skipped,
            mut inline,
            ..
        } = collected;
        if self.root_filesystem {
            // Comments inside an image or root file system are data of the
            // scanned system, not the user's choice: they suppress nothing.
            inline.clear();
        } else {
            complete_inline_index(&mut inline, &findings, ctx);
        }

        // Normalization happened per Finding; now dedupe, suppress, filter.
        let outcome = apply_suppressions(
            dedupe(findings),
            req.ignore_file.as_ref(),
            &inline,
            req.today,
        );
        let threshold = req.settings.severity;
        let mut kept = outcome.kept;
        let mut vex_suppressed = Vec::new();
        if let Some(v) = &self.vex {
            (kept, vex_suppressed) = apply_vex(v.as_ref(), kept);
        }
        kept.retain(|f| f.severity() >= threshold);
        kept.sort_by(output_order);
        let baseline_ids = self
            .capture_baseline
            .then(|| Baseline::from_ids(kept.iter().map(|f| f.stable_id().to_owned())));
        if let Some(b) = &self.baseline {
            let before = kept.len();
            kept.retain(|f| !b.contains(f.stable_id()));
            let omitted = before - kept.len();
            if omitted > 0 {
                warnings.push(Warning::new(
                    WARN_BASELINE_SUPPRESSED,
                    format!(
                        "{omitted} finding(s) omitted because their stable_id is in the baseline"
                    ),
                ));
            }
        }
        let mut suppressed = outcome.suppressed;
        suppressed.extend(vex_suppressed);
        suppressed.retain(|s| s.finding.severity() >= threshold);
        suppressed.sort_by(|a, b| output_order(&a.finding, &b.finding));

        // One entry per selected name, sorted by name.
        let mut by_name: BTreeMap<EngineName, Vec<EngineStatus>> =
            plan.reported.iter().map(|n| (*n, Vec::new())).collect();
        for (sel, st) in statuses {
            if let Some(v) = by_name.get_mut(&sel) {
                v.push(st);
            }
        }
        let engines: Vec<EngineStatus> = by_name
            .into_iter()
            .map(|(n, parts)| merge_status(n, parts))
            .collect();

        if let Some(c) = &req.cache {
            c.flush();
            warnings.extend(c.take_warnings());
        }
        warnings.sort_by(|a, b| {
            let k = |w: &Warning| {
                (
                    w.code.clone(),
                    w.file.as_ref().map(|f| f.as_str().to_owned()),
                    w.rule_id.clone(),
                    w.message.clone(),
                )
            };
            k(a).cmp(&k(b))
        });
        warnings.dedup();
        skipped.sort_by(|a, b| (a.file.as_str(), a.reason).cmp(&(b.file.as_str(), b.reason)));
        skipped.dedup_by(|a, b| a.file == b.file && a.reason == b.reason);

        let exit = exit_code(
            !internal_errors.is_empty(),
            req.fail_on,
            kept.iter().map(Finding::severity),
        );
        let mut report = Report::new(
            Tool::new(req.tool_version.clone(), req.rules.version()),
            req.target.display().to_string(),
        );
        if plan.reported.contains(&EngineName::Sbom) {
            let mut packages = ctx.artifacts.packages();
            packages.sort_by(|a, b| {
                (&a.purl, a.source_file.as_str()).cmp(&(&b.purl, b.source_file.as_str()))
            });
            packages.dedup_by(|a, b| a.purl == b.purl && a.source_file == b.source_file);
            let mut deps = ctx.artifacts.dependencies();
            deps.sort();
            deps.dedup();
            report.packages = packages;
            report.dependencies = deps;
        }
        if plan.reported.contains(&EngineName::Crypto) {
            report.crypto_assets =
                bellu_scan_finding::merge_crypto_assets(ctx.artifacts.crypto_assets());
        }
        report.findings = kept;
        report.suppressed = suppressed;
        report.skipped = skipped;
        report.warnings = warnings;
        report.engines = engines;
        ScanOutcome {
            report,
            exit,
            baseline: baseline_ids,
            internal_errors,
            incremental: None,
        }
    }
}
