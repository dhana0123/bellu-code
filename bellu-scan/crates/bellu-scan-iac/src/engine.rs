//! The IaC_Engine (Requirements 23, 26; design "IaC_Engine").
//!
//! `prepare` compiles every selected Rego rule of the pack (a compile error
//! stops the run, Req 23.9). `scan_file` loads Dockerfiles, Kubernetes
//! manifests, CloudFormation templates and CI pipeline files one file at a time. Terraform is
//! module based, so `finish` loads every directory that holds `*.tf` files
//! and evaluates each root module once.
use std::collections::{BTreeSet, HashMap};
use std::path::{Path, PathBuf};
use std::sync::OnceLock;

use bellu_scan_core::{
    Budget, Engine, EngineError, EngineOutcome, Interest, PrepareError, ScanContext, Sink,
};
use bellu_scan_finding::{
    Details, Engine as EngineName, Finding, FingerprintSource, Kind, LineRange,
    MisconfigurationDetails, NewFinding, RelPath, Warning,
};
use bellu_scan_rules::Rule;
use bellu_scan_walker::{FileInput, FileMeta};

use crate::bicep::BicepCompiler;
use crate::eval::CompiledRule;
use crate::render::Renderer;
use crate::run::{Match, Problem, evaluate_doc};
use crate::{IacDoc, detect, is_dockerfile_name, load_file, load_terraform};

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
const SKIP_DIRS: [&str; 5] = [".git", ".terraform", "node_modules", "vendor", "target"];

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
        if p.rules
            .iter()
            .any(|r| r.applies(crate::IacFormat::Terraform))
        {
            let dirs = terraform_dirs(&ctx.target_root);
            if !dirs.is_empty() {
                let budget = Budget::new(ctx.settings.limits.rego_budget.saturating_mul(100));
                let out = load_terraform(&ctx.target_root, &dirs);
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
            let out = Renderer::from_env().render(&ctx.target_root);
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
            let out = BicepCompiler::from_env().compile(&ctx.target_root);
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
/// Directories below `root` that directly hold `*.tf` files.
fn terraform_dirs(root: &Path) -> Vec<PathBuf> {
    fn walk(dir: &Path, depth: usize, out: &mut BTreeSet<PathBuf>) {
        if depth > MAX_TF_DEPTH || out.len() >= MAX_TF_DIRS {
            return;
        }
        let Ok(rd) = std::fs::read_dir(dir) else {
            return;
        };
        let mut subdirs = Vec::new();
        for e in rd.filter_map(Result::ok) {
            let name = e.file_name().to_string_lossy().into_owned();
            let Ok(ty) = e.file_type() else { continue };
            if ty.is_dir() {
                if !name.starts_with('.') && !SKIP_DIRS.contains(&name.as_str()) {
                    subdirs.push(e.path());
                }
            } else if ty.is_file() && name.ends_with(".tf") {
                out.insert(dir.to_path_buf());
            }
        }
        for d in subdirs {
            walk(&d, depth + 1, out);
        }
    }
    let mut set = BTreeSet::new();
    walk(root, 0, &mut set);
    set.into_iter().collect()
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
