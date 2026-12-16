//! The IaC_Engine (Requirements 23, 26; design "IaC_Engine").
//!
//! `prepare` compiles every selected Rego rule of the pack (a compile error
//! stops the run, Req 23.9). `scan_file` loads Dockerfiles, Kubernetes
//! manifests, CloudFormation templates and CI pipeline files one file at a time. Terraform is
//! module based, so `finish` loads every directory that holds `*.tf` files
//! and evaluates each root module once.
use std::collections::{BTreeMap, BTreeSet, HashMap};
use std::path::{Path, PathBuf};
use std::sync::OnceLock;

use bellu_scan_core::{
    Artifact, Budget, Engine, EngineError, EngineOutcome, Interest, PrepareError, RawFinding,
    ScanContext, Sink,
};
use bellu_scan_finding::{
    Details, Engine as EngineName, Finding, FingerprintSource, Kind, LineRange,
    MisconfigurationDetails, NewFinding, RelPath, Warning,
};
use bellu_scan_rules::Rule;
use bellu_scan_walker::{Exclusions, FileInput, FileMeta};

use crate::bicep::BicepCompiler;
use crate::discover::{Flow, TreeLimits, is_excluded, walk_tree};
use crate::eval::CompiledRule;
use crate::render::Renderer;
use crate::run::{Match, Problem, evaluate_doc};
use crate::{IacDoc, detect, is_dockerfile_name, load_file, load_terraform_files};

/// Part of the file-cache key. Bump it when output for the same input changes.
const VERSION: &str = "iac-3";

pub const WARN_PARSE: &str = "iac_parse_error";
pub const WARN_RULE_TIMEOUT: &str = "rego_timeout";
pub const WARN_RULE_ERROR: &str = "rego_error";
pub const WARN_TERRAFORM: &str = "terraform_warning";
pub use crate::render::{WARN_ERROR as WARN_RENDER_ERROR, WARN_LIMITED as WARN_RENDER_LIMITED};

/// Longest evidence line kept.
const MAX_EVIDENCE: usize = 200;
/// Directory walk limits for Terraform discovery.
const MAX_TF_DIRS: usize = 5_000;
const MAX_TF_DEPTH: usize = 32;

struct Prepared {
    rules: Vec<CompiledRule>,
}

/// The IaC_Engine.
#[derive(Default)]
pub struct IacEngine {
    prepared: OnceLock<Prepared>,
}

impl IacEngine {
    pub fn new() -> Self {
        IacEngine::default()
    }
}

fn lower_name(meta: &FileMeta) -> String {
    meta.path.as_str().to_ascii_lowercase()
}

impl Engine for IacEngine {
    fn name(&self) -> EngineName {
        EngineName::Iac
    }

    fn version(&self) -> &'static str {
        VERSION
    }

    fn wants(&self, meta: &FileMeta) -> Interest {
        let n = lower_name(meta);
        let yaml_or_json = n.ends_with(".yaml") || n.ends_with(".yml") || n.ends_with(".json");
        if meta.binary {
            return Interest::Skip;
        }
        if is_dockerfile_name(&n) || yaml_or_json || n.ends_with(".proto") {
            Interest::Text
        } else {
            Interest::Skip
        }
    }

    fn prepare(&self, ctx: &ScanContext) -> Result<(), PrepareError> {
        let limit = ctx.settings.limits.rego_budget;
        let mut rules = Vec::new();
        for loaded in ctx.rules.rules() {
            let Rule::Rego(rego) = &loaded.rule else {
                continue;
            };
            if !ctx.selected_rules.contains(&rego.meta.id) {
                continue;
            }
            rules
                .push(CompiledRule::compile(rego, &loaded.path, limit).map_err(PrepareError::new)?);
        }
        // A second `prepare` keeps the first result.
        let _ = self.prepared.set(Prepared { rules });
        Ok(())
    }

    fn scan_file(
        &self,
        _ctx: &ScanContext,
        file: &FileInput,
        budget: &Budget,
        sink: &mut dyn Sink,
    ) -> Result<(), EngineError> {
        let Some(p) = self.prepared.get() else {
            return Err(EngineError::new("iac engine used before prepare"));
        };
        if p.rules.is_empty() {
            return Ok(());
        }
        let name = file.meta.path.as_str();
        // Chart templates are not YAML until rendered (see `finish`).
        if crate::render::is_helm_template(name, &String::from_utf8_lossy(&file.content)) {
            return Ok(());
        }
        let head = &file.content[..file.content.len().min(crate::SNIFF_BYTES)];
        if detect(name, head).is_empty() {
            return Ok(());
        }
        let text = String::from_utf8_lossy(&file.content);
        let out = load_file(name, &text);
        for w in out.warnings {
            sink.warning(
                Warning::new(
                    WARN_PARSE,
                    format!("cannot parse {}: {}", w.file, w.message),
                )
                .with_file(file.meta.path.clone()),
            );
        }
        for doc in &out.docs {
            evaluate_and_emit(
                p,
                doc,
                budget,
                Source::Text(&text),
                Some(&file.meta.path),
                sink,
            );
        }
        Ok(())
    }

    fn finish(&self, ctx: &ScanContext, sink: &mut dyn Sink) -> Result<EngineOutcome, EngineError> {
        let Some(p) = self.prepared.get() else {
            return Err(EngineError::new("iac engine used before prepare"));
        };
        let excl = Exclusions::new(&ctx.target_root, &ctx.walk)
            .map_err(|e| EngineError::new(format!("iac discovery: {e}")))?;
        let root = excl.root().to_path_buf();
        let mut guard = GuardSink {
            inner: sink,
            excl: &excl,
        };
        let sink: &mut dyn Sink = &mut guard;
        if p.rules
            .iter()
            .any(|r| r.applies(crate::IacFormat::Terraform))
        {
            let files = terraform_files(&root, &excl);
            if !files.is_empty() {
                let budget = Budget::new(ctx.settings.limits.rego_budget.saturating_mul(100));
                let mut out = load_terraform_files(&ctx.target_root, &files);
                reattribute_terraform(&mut out, &root, &files, &excl);
                for w in out.warnings {
                    let mut warning = Warning::new(WARN_TERRAFORM, w.message);
                    if let Ok(f) = RelPath::parse(&w.file) {
                        warning = warning.with_file(f);
                    }
                    sink.warning(warning);
                }
                for doc in &out.docs {
                    // A resource span names its own file; the directory is
                    // only a fallback and is empty for the Target root.
                    let fallback = RelPath::parse(&doc.file).ok();
                    evaluate_and_emit(
                        p,
                        doc,
                        &budget,
                        Source::Disk(&ctx.target_root),
                        fallback.as_ref(),
                        sink,
                    );
                }
            }
        }
        if p.rules
            .iter()
            .any(|r| r.applies(crate::IacFormat::Kubernetes))
        {
            let budget = Budget::new(ctx.settings.limits.rego_budget.saturating_mul(100));
            let out = Renderer::from_env().render(&root, &excl);
            for w in out.warnings {
                let mut warning = Warning::new(w.code, w.message);
                if let Ok(f) = RelPath::parse(&w.file) {
                    warning = warning.with_file(f);
                }
                sink.warning(warning);
            }
            for doc in &out.docs {
                let fallback = RelPath::parse(&doc.file).ok();
                evaluate_and_emit(
                    p,
                    doc,
                    &budget,
                    Source::Disk(&ctx.target_root),
                    fallback.as_ref(),
                    sink,
                );
            }
        }
        if p.rules.iter().any(|r| r.applies(crate::IacFormat::Arm)) {
            let budget = Budget::new(ctx.settings.limits.rego_budget.saturating_mul(100));
            let out = BicepCompiler::from_env().compile(&root, &excl);
            for w in out.warnings {
                let mut warning = Warning::new(w.code, w.message);
                if let Ok(f) = RelPath::parse(&w.file) {
                    warning = warning.with_file(f);
                }
                sink.warning(warning);
            }
            for doc in &out.docs {
                // The compiled template has no lines of the Bicep source.
                let fallback = RelPath::parse(&doc.file).ok();
                evaluate_and_emit(p, doc, &budget, Source::None, fallback.as_ref(), sink);
            }
        }
        Ok(EngineOutcome::ran())
    }
}
/// Kept `*.tf` files below `root`, from at most [`MAX_TF_DIRS`] dirs.
pub(crate) fn terraform_files(root: &Path, excl: &Exclusions) -> Vec<PathBuf> {
    let mut out = Vec::new();
    let mut dirs = 0;
    let limits = TreeLimits {
        max_depth: MAX_TF_DEPTH,
        max_dirs: usize::MAX,
        max_files: usize::MAX,
    };
    walk_tree(root, excl, limits, &mut |_, files| {
        let before = out.len();
        out.extend(
            files
                .iter()
                .filter(|f| f.extension().is_some_and(|e| e == "tf"))
                .cloned(),
        );
        if out.len() > before {
            dirs += 1;
        }
        if dirs >= MAX_TF_DIRS {
            Flow::Stop
        } else {
            Flow::Descend
        }
    });
    out
}

/// Points spans and warnings that name a skipped file (a module in an
/// excluded dir) at the root module's first kept `*.tf` file. A warning goes
/// to the nearest root module above it, else to the first root module.
fn reattribute_terraform(
    out: &mut crate::LoadOutcome,
    root: &Path,
    files: &[PathBuf],
    excl: &Exclusions,
) {
    // Kept `*.tf` files by Target-relative dir, sorted.
    let mut by_dir: BTreeMap<String, Vec<String>> = BTreeMap::new();
    for f in files {
        let Some(r) = f.strip_prefix(root).ok().and_then(Path::to_str) else {
            continue;
        };
        let r = r.replace('\\', "/");
        let dir = r.rsplit_once('/').map_or("", |(d, _)| d).to_owned();
        by_dir.entry(dir).or_default().push(r);
    }
    for v in by_dir.values_mut() {
        v.sort();
    }
    let first_tf = |dir: &str| by_dir.get(dir).and_then(|v| v.first()).cloned();
    let mut seen: HashMap<String, bool> = HashMap::new();
    let mut check = |f: &str| {
        *seen
            .entry(f.to_owned())
            .or_insert_with(|| is_excluded(excl, f))
    };
    for doc in &mut out.docs {
        let Some(tf) = first_tf(&doc.file) else {
            continue;
        };
        for s in doc.spans.spans_mut() {
            if s.file.as_deref().is_some_and(&mut check) {
                *s = crate::Span {
                    file: Some(tf.clone()),
                    start: 1,
                    end: 1,
                };
            }
        }
    }
    let roots: Vec<&str> = out.docs.iter().map(|d| d.file.as_str()).collect();
    for w in &mut out.warnings {
        if !check(&w.file) {
            continue;
        }
        let nearest = roots
            .iter()
            .filter(|r| {
                r.is_empty() || w.file.strip_prefix(**r).is_some_and(|t| t.starts_with('/'))
            })
            .max_by_key(|r| r.len())
            .or_else(|| roots.first());
        if let Some(tf) = nearest.and_then(|r| first_tf(r)) {
            w.file = tf;
        }
    }
}

/// Wraps the Sink in `finish`. Drops a finding on a file the Walker skips
/// and drops the file of such a warning (Requirement 1.10). Re-attribution
/// runs first, so this should never fire; debug builds assert that.
struct GuardSink<'a> {
    inner: &'a mut dyn Sink,
    excl: &'a Exclusions,
}
impl Sink for GuardSink<'_> {
    fn finding(&mut self, f: RawFinding) {
        let file = f.finding.file().as_str();
        if is_excluded(self.excl, file) {
            debug_assert!(false, "iac finding names excluded file {file}");
            return;
        }
        self.inner.finding(f);
    }
    fn warning(&mut self, mut w: Warning) {
        if w.file
            .as_ref()
            .is_some_and(|f| is_excluded(self.excl, f.as_str()))
        {
            debug_assert!(false, "iac warning names excluded file {:?}", w.file);
            w.file = None;
        }
        self.inner.warning(w);
    }
    fn artifact(&mut self, a: Artifact) {
        self.inner.artifact(a);
    }
}

/// Where evidence lines come from.
#[derive(Clone, Copy)]
enum Source<'a> {
    /// The scanned file's text.
    Text(&'a str),
    /// Files below the Target root (Terraform spans several files).
    Disk(&'a Path),
    /// No source lines belong to the document (compiled Bicep).
    None,
}

fn evaluate_and_emit(
    p: &Prepared,
    doc: &IacDoc,
    budget: &Budget,
    source: Source<'_>,
    default_file: Option<&RelPath>,
    sink: &mut dyn Sink,
) {
    let shown = default_file.map_or("the target", RelPath::as_str);
    let mut matches = Vec::new();
    let mut problems = Vec::new();
    evaluate_doc(
        &p.rules,
        &|_| true,
        &|| budget.expired(),
        doc,
        &mut matches,
        &mut problems,
    );
    for pr in problems {
        let (rule, code, msg) = match pr {
            Problem::Timeout { rule } => (
                rule,
                WARN_RULE_TIMEOUT,
                format!(
                    "rule {} stopped after {} s on {}",
                    p.rules[rule].id,
                    p.rules[rule].limit().as_secs(),
                    shown
                ),
            ),
            Problem::Failed { rule, error } => (
                rule,
                WARN_RULE_ERROR,
                format!("rule {} failed on {shown}: {error}", p.rules[rule].id),
            ),
        };
        let mut w = Warning::new(code, msg).with_rule_id(p.rules[rule].id.clone());
        if let Some(f) = default_file {
            w = w.with_file(f.clone());
        }
        sink.warning(w);
    }
    let mut seen = BTreeSet::new();
    let mut disk: HashMap<RelPath, Option<String>> = HashMap::new();
    for m in matches {
        let rule = &p.rules[m.rule];
        let Some(file) = m
            .span
            .file
            .as_deref()
            .and_then(|f| RelPath::parse(f).ok())
            .or_else(|| default_file.cloned())
        else {
            continue;
        };
        if !seen.insert((
            m.rule,
            file.clone(),
            m.span.start,
            m.span.end,
            m.msg.clone(),
        )) {
            continue;
        }
        let text: Option<&str> = match source {
            Source::None => None,
            Source::Text(t) => Some(t),
            Source::Disk(root) => {
                if !disk.contains_key(&file) {
                    let t = std::fs::read_to_string(root.join(file.as_str())).ok();
                    disk.insert(file.clone(), t);
                }
                disk.get(&file).and_then(Option::as_deref)
            }
        };
        if let Some(f) = build_finding(rule, &m, file, text) {
            sink.finding(f.into());
        }
    }
}

fn build_finding(
    rule: &CompiledRule,
    m: &Match,
    file: RelPath,
    text: Option<&str>,
) -> Option<Finding> {
    let start = u32::try_from(m.span.start.max(1)).unwrap_or(u32::MAX);
    let end = u32::try_from(m.span.end.max(m.span.start).max(1)).unwrap_or(u32::MAX);
    let lines = LineRange::new(start, end).ok()?;
    let first = text
        .and_then(|t| t.lines().nth(start as usize - 1))
        .map(str::trim)
        .filter(|l| !l.is_empty());
    let evidence: String = first
        .map_or_else(|| m.msg.clone(), str::to_owned)
        .chars()
        .take(MAX_EVIDENCE)
        .collect();
    let details = MisconfigurationDetails {
        resource: m.resource.clone(),
        resolution: rule.meta.resolution.clone(),
    };
    let details = if rule.meta.kind == Kind::Posture {
        Details::Posture(details)
    } else {
        Details::Misconfiguration(details)
    };
    let description = if m.msg.is_empty() {
        rule.meta.description.clone()
    } else {
        format!("{} {}", rule.meta.description, m.msg)
    };
    Finding::new(NewFinding {
        rule_id: rule.id.clone(),
        title: rule.title.clone(),
        description,
        severity: rule.meta.severity,
        file,
        lines,
        evidence: evidence.clone(),
        fingerprint: FingerprintSource::Snippet(&evidence),
        tags: rule.meta.compliance.clone(),
        engines: vec![EngineName::Iac],
        resolution: Some(rule.meta.resolution.clone()),
        details,
    })
    .ok()
}
