//! The SAST_Engine: pattern rules (task 13.3) and intra-file taint rules
//! (task 13.4) produce Findings.
//!
//! Per file: pick the candidate rules (language, selection, literal
//! prefilter), parse once, walk once ([`FileCtx`]), evaluate each candidate
//! rule, check the deadline between rules (Req 18.6, 18.7).
use std::collections::BTreeSet;
use std::path::Path;
use std::sync::OnceLock;

use bellu_scan_core::{Budget, Engine, EngineError, Interest, PrepareError, ScanContext, Sink};
use bellu_scan_finding::{
    CodeDetails, Details, Engine as EngineName, Finding, FingerprintSource, LineRange, NewFinding,
    TraceStep, TraceStepKind, Warning, context_window,
};
use bellu_scan_rules::{Rule, SastRule};
use bellu_scan_walker::{FileInput, FileMeta};

use crate::algebra::{Bindings, Match};
use crate::budget::{self, DeadlineGuard};
use crate::lang::Language;
use crate::matcher::{FileCtx, PatternRule};
use crate::parse::{ParseError, budget_warning, parse, parse_error_warning};
use crate::prefilter::{Prefilter, Required};
use crate::taint::{TaintHit, TaintRule};

/// Part of the file-cache key. Bump it when output for the same input changes.
const VERSION: &str = "sast-2";

/// Byte offsets of line starts, for byte-to-line conversion.
struct LineIndex(Vec<usize>);

impl LineIndex {
    fn new(src: &[u8]) -> Self {
        let mut starts = vec![0];
        starts.extend(
            src.iter()
                .enumerate()
                .filter(|(_, b)| **b == b'\n')
                .map(|(i, _)| i + 1),
        );
        LineIndex(starts)
    }

    /// 1-based line of a byte offset.
    fn line_of(&self, offset: usize) -> u32 {
        let i = self.0.partition_point(|s| *s <= offset);
        u32::try_from(i.max(1)).unwrap_or(u32::MAX)
    }

    /// Byte range of a 1-based line, without its newline.
    fn span(&self, line: u32, len: usize) -> (usize, usize) {
        let i = (line as usize).saturating_sub(1);
        let s = self.0.get(i).copied().unwrap_or(len);
        let e = self.0.get(i + 1).map_or(len, |n| n - 1);
        (s, e.max(s))
    }
}

/// A rule match with line numbers (1-based) and the matched text.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct RuleMatch {
    pub start_line: u32,
    pub end_line: u32,
    pub start: usize,
    pub end: usize,
    pub bindings: Bindings,
    pub text: String,
}

/// The sast `Language` values a rule's `languages:` list selects.
pub fn rule_languages(rule: &SastRule) -> Vec<Language> {
    let mut out: Vec<Language> = rule
        .languages
        .iter()
        .filter_map(|l| Language::from_rule_name(l.as_str()))
        .flatten()
        .copied()
        .collect();
    out.sort();
    out.dedup();
    out
}

struct Compiled {
    rule: SastRule,
    languages: Vec<Language>,
    body: Body,
}

enum Body {
    Pattern(PatternRule),
    Taint(TaintRule),
}

impl Compiled {
    fn new(rule: &SastRule) -> Result<Option<Compiled>, String> {
        let body = match (&rule.pattern, &rule.taint) {
            (Some(p), _) => Body::Pattern(PatternRule::compile(p)?),
            (None, Some(t)) => Body::Taint(TaintRule::compile(t)?),
            (None, None) => return Ok(None),
        };
        Ok(Some(Compiled {
            rule: rule.clone(),
            languages: rule_languages(rule),
            body,
        }))
    }

    fn required(&self) -> &Required {
        match &self.body {
            Body::Pattern(p) => p.required(),
            Body::Taint(t) => t.required(),
        }
    }

    fn needs_exprs(&self) -> bool {
        match &self.body {
            Body::Pattern(p) => p.needs_exprs(),
            Body::Taint(t) => t.needs_exprs(),
        }
    }
}

/// Sink matches of a taint rule as rule matches, with line numbers.
fn taint_matches(src: &[u8], hits: &[TaintHit]) -> Vec<RuleMatch> {
    hits.iter()
        .map(|h| RuleMatch {
            start_line: h.sink_line,
            end_line: h.sink_end_line,
            start: h.start,
            end: h.end,
            bindings: Bindings::new(),
            text: String::from_utf8_lossy(src.get(h.start..h.end).unwrap_or_default()).into_owned(),
        })
        .collect()
}

/// Dedupes by span (keeping the first binding set, in sorted order) and adds
/// line numbers.
fn to_rule_matches(src: &[u8], matches: Vec<Match>) -> Vec<RuleMatch> {
    let lines = LineIndex::new(src);
    let mut seen: BTreeSet<(usize, usize)> = BTreeSet::new();
    let mut out = Vec::new();
    for m in matches {
        if !seen.insert((m.start, m.end)) {
            continue;
        }
        let end = m.end.saturating_sub(1).max(m.start);
        out.push(RuleMatch {
            start_line: lines.line_of(m.start),
            end_line: lines.line_of(end),
            start: m.start,
            end: m.end,
            text: String::from_utf8_lossy(src.get(m.start..m.end).unwrap_or_default()).into_owned(),
            bindings: m.bindings,
        });
    }
    out
}

/// Why an example could not be run.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum ExampleError {
    /// The rule has neither `pattern` nor `taint`.
    NoPattern,
    /// The pattern or the example could not be processed.
    Failed(String),
}

/// Runs a rule's pattern or taint section on example source in each language the rule lists
/// and returns the matches (used by `bellu-scan rules test`, Req 17.13).
pub fn run_example(rule: &SastRule, src: &str) -> Result<Vec<RuleMatch>, ExampleError> {
    let Some(c) = Compiled::new(rule).map_err(ExampleError::Failed)? else {
        return Err(ExampleError::NoPattern);
    };
    let _guard = DeadlineGuard::new(std::time::Duration::from_secs(5));
    let bytes = src.as_bytes();
    let mut out = Vec::new();
    for lang in &c.languages {
        let file = parse(*lang, bytes).map_err(|e| ExampleError::Failed(e.to_string()))?;
        let ctx = FileCtx::new(&file, bytes, c.needs_exprs());
        match &c.body {
            Body::Pattern(p) => out.extend(to_rule_matches(bytes, p.find(&ctx))),
            Body::Taint(t) => {
                let r = t.analyze(&ctx, file.root(), DEFAULT_DEPTH);
                out.extend(taint_matches(bytes, &r.hits));
            }
        }
    }
    out.sort_by_key(|m| (m.start, m.end));
    out.dedup_by_key(|m| (m.start, m.end));
    Ok(out)
}

/// `$VAR` in `message` replaced by its bound text, longest names first.
fn render_message(message: &str, b: &Bindings) -> String {
    let mut names: Vec<&String> = b.keys().collect();
    names.sort_by_key(|n| std::cmp::Reverse(n.len()));
    let mut out = message.to_owned();
    for n in names {
        out = out.replace(n.as_str(), &b[n]);
    }
    out
}

/// Call depth used for rule examples (the configured default, Req 18.6).
const DEFAULT_DEPTH: u32 = 5;

struct Prepared {
    rules: Vec<Compiled>,
    prefilter: Prefilter,
    needs_exprs: bool,
}

/// The SAST_Engine (pattern and intra-file taint rules).
#[derive(Default)]
pub struct SastEngine {
    prepared: OnceLock<Prepared>,
}

impl SastEngine {
    pub fn new() -> Self {
        SastEngine::default()
    }
}

impl Engine for SastEngine {
    fn name(&self) -> EngineName {
        EngineName::Code
    }

    fn version(&self) -> &'static str {
        VERSION
    }

    fn wants(&self, meta: &FileMeta) -> Interest {
        // Minified files are skipped silently (design: Walker, minified).
        if meta.minified
            || meta.binary
            || Language::from_path(Path::new(meta.path.as_str())).is_none()
        {
            Interest::Skip
        } else {
            Interest::Text
        }
    }

    fn prepare(&self, ctx: &ScanContext) -> Result<(), PrepareError> {
        let mut rules = Vec::new();
        for loaded in ctx.rules.rules() {
            let Rule::Sast(rule) = &loaded.rule else {
                continue;
            };
            if loaded.meta.engine != EngineName::Code || !ctx.selected_rules.contains(&rule.id) {
                continue;
            }
            let compiled = Compiled::new(rule).map_err(|e| {
                PrepareError::new(format!(
                    "rule `{}` ({}): {e}",
                    rule.id,
                    loaded.path.display()
                ))
            })?;
            rules.extend(compiled);
        }
        let formulas: Vec<_> = rules.iter().map(Compiled::required).collect();
        let prefilter = Prefilter::new(&formulas).map_err(PrepareError::new)?;
        let needs_exprs = rules.iter().any(Compiled::needs_exprs);
        // A second `prepare` keeps the first result.
        let _ = self.prepared.set(Prepared {
            rules,
            prefilter,
            needs_exprs,
        });
        Ok(())
    }

    fn scan_file(
        &self,
        ctx: &ScanContext,
        file: &FileInput,
        engine_budget: &Budget,
        sink: &mut dyn Sink,
    ) -> Result<(), EngineError> {
        let Some(p) = self.prepared.get() else {
            return Err(EngineError::new("sast engine used before prepare"));
        };
        let path = file.meta.path.as_str();
        let Some(language) = Language::from_path(Path::new(path)) else {
            return Ok(());
        };
        let src: &[u8] = &file.content;
        let present = p.prefilter.present(src);
        let candidates: Vec<&Compiled> = p
            .rules
            .iter()
            .filter(|r| r.languages.contains(&language) && r.required().satisfied(&present))
            .collect();
        if candidates.is_empty() {
            return Ok(());
        }
        let limit = ctx.settings.limits.taint_budget;
        let _guard = DeadlineGuard::new(limit);
        let parsed = match parse(language, src) {
            Ok(f) => f,
            Err(ParseError::BudgetExceeded) => {
                sink.warning_opt(budget_warning(path, limit));
                return Ok(());
            }
            Err(e) => return Err(EngineError::new(format!("{path}: {e}"))),
        };
        if parsed.has_error() {
            sink.warning_opt(parse_error_warning(path));
        }
        let fctx = FileCtx::new(
            &parsed,
            src,
            p.needs_exprs && candidates.iter().any(|r| r.needs_exprs()),
        );
        if !fctx.complete() {
            sink.warning_opt(budget_warning(path, limit));
            return Ok(());
        }
        let mut capped_warned = false;
        for rule in candidates {
            if engine_budget.expired() || budget::expired() {
                sink.warning_opt(budget_warning(path, limit));
                break;
            }
            match &rule.body {
                Body::Pattern(p) => {
                    let found = p.find(&fctx);
                    // Results of a rule cut short by the deadline are dropped: a
                    // truncated `not` set could let false positives through.
                    if budget::expired() {
                        sink.warning_opt(budget_warning(path, limit));
                        break;
                    }
                    for m in to_rule_matches(src, found) {
                        emit(&rule.rule, language, &m, src, file, sink, Vec::new());
                    }
                }
                Body::Taint(t) => {
                    let out = t.analyze(&fctx, parsed.root(), ctx.settings.limits.taint_depth);
                    // Hits found before the deadline are real findings: keep them.
                    let rel = &file.meta.path;
                    for (h, m) in out.hits.iter().zip(taint_matches(src, &out.hits)) {
                        emit(&rule.rule, language, &m, src, file, sink, trace_of(h, rel));
                    }
                    if out.capped && !capped_warned {
                        capped_warned = true;
                        sink.warning_opt(cap_warning(path));
                    }
                    if out.timed_out {
                        sink.warning_opt(budget_warning(path, limit));
                        break;
                    }
                }
            }
        }
        Ok(())
    }
}

/// Small helper so an invalid path (never produced by the Walker) is skipped.
trait SinkExt {
    fn warning_opt(&mut self, w: Option<Warning>);
}

impl SinkExt for dyn Sink + '_ {
    fn warning_opt(&mut self, w: Option<Warning>) {
        if let Some(w) = w {
            self.warning(w);
        }
    }
}

fn emit(
    rule: &SastRule,
    language: Language,
    m: &RuleMatch,
    src: &[u8],
    file: &FileInput,
    sink: &mut dyn Sink,
    trace: Vec<TraceStep>,
) {
    let Ok(range) = LineRange::new(m.start_line, m.end_line) else {
        return;
    };
    let lines = LineIndex::new(src);
    let (ls, le) = lines.span(m.start_line, src.len());
    let evidence = String::from_utf8_lossy(&src[ls..le]).trim().to_owned();
    let mut tags: Vec<String> = rule.cwe.iter().map(|c| c.as_str().to_owned()).collect();
    tags.extend(rule.owasp.iter().map(|o| o.as_str().to_owned()));
    tags.extend(rule.tags.iter().cloned());
    let finding = NewFinding {
        rule_id: rule.id.clone(),
        title: rule.title.clone().unwrap_or_else(|| rule.id.clone()),
        description: render_message(&rule.message, &m.bindings),
        severity: rule.severity,
        file: file.meta.path.clone(),
        lines: range,
        evidence,
        fingerprint: FingerprintSource::Snippet(&m.text),
        tags,
        engines: vec![EngineName::Code],
        resolution: rule.resolution.clone(),
        details: Details::Code(CodeDetails {
            language: language.rule_name().to_owned(),
            cwe: rule
                .cwe
                .first()
                .map(|c| c.as_str().to_owned())
                .unwrap_or_default(),
            trace,
            context: context_window(src, m.start_line, m.end_line),
        }),
    };
    if let Ok(f) = Finding::new(finding) {
        sink.finding(f.into());
    }
}

/// Source, propagation steps in order, sink (Req 18.5).
fn trace_of(h: &TaintHit, file: &bellu_scan_finding::RelPath) -> Vec<TraceStep> {
    let step = |line, step| TraceStep {
        file: file.clone(),
        line,
        step,
    };
    let mut out = vec![step(h.source_line, TraceStepKind::Source)];
    out.extend(h.steps.iter().map(|l| step(*l, TraceStepKind::Propagate)));
    out.push(step(h.sink_line, TraceStepKind::Sink));
    out
}

/// Warning `taint_cap`: a tracking cap was hit in the file.
fn cap_warning(path: &str) -> Option<Warning> {
    let rel = bellu_scan_finding::RelPath::parse(path).ok()?;
    Some(
        Warning::new(
            "taint_cap",
            format!("taint tracking cap reached in {path}; lowest-priority entries were dropped"),
        )
        .with_file(rel),
    )
}
