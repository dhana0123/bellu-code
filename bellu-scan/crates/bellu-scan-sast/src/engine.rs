//! The SAST_Engine: pattern rules (task 13.3) and intra-file taint rules
//! (task 13.4) produce Findings.
//!
//! Per file: pick the candidate rules (language, selection, literal
//! prefilter), parse once, walk once ([`FileCtx`]), evaluate each candidate
//! rule, check the deadline between rules (Req 18.6, 18.7).
use std::collections::{BTreeMap, BTreeSet, HashMap, HashSet};

use serde::{Deserialize, Serialize};
use std::path::Path;
use std::sync::{Arc, Mutex, OnceLock};

use bellu_scan_cache::{FileCache, FileKey};
use bellu_scan_core::{
    Budget, Engine, EngineError, EngineOutcome, Interest, PrepareError, ScanContext, Sink,
};
use bellu_scan_finding::{
    CodeDetails, Details, Engine as EngineName, Finding, FingerprintSource, FixSuggestion,
    LineRange, NewFinding, TraceStep, TraceStepKind, Warning, content_digest, context_window,
};
use bellu_scan_rules::{GenericSpec, Rule, SastRule};
use bellu_scan_walker::{FileInput, FileMeta};

use crate::algebra::{Bindings, Match};
use crate::budget::{self, DeadlineGuard};
use crate::callgraph::{self, CallGraph, Outline};
use crate::cond::MetaCond;
use crate::cross::{CallSite, Cross, Linker, ReadSet, call_sites, supports_cross_file};
use crate::lang::Language;
use crate::matcher::{FileCtx, PatternRule};
use crate::parse::{ParseError, ParsedFile, budget_warning, parse, parse_error_warning};
use crate::prefilter::{Prefilter, Required};
use crate::scc;
use crate::taint::{
    FnResult, SumKey, Summary, SummaryLookup, Sums, TaintHit, TaintOutcome, TaintRule, fold_hits,
    function_name, merge_sums, stamp, sums_to_list,
};

/// Part of the file-cache key. Bump it when output for the same input changes.
const VERSION: &str = "sast-9";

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
            (Some(p), _) => Body::Pattern(
                PatternRule::compile(p)?.with_conditions(p, MetaCond::from_rule_all(rule))?,
            ),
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

/// A generic-mode rule (Req 20): line-based regular-expression matching on
/// files that have no tree-sitter grammar and match the rule's file globs.
struct GenericRule {
    rule: SastRule,
    files: globset::GlobSet,
    regex: regex::Regex,
    not_regex: Option<regex::Regex>,
}

impl GenericRule {
    fn new(rule: &SastRule) -> Result<Option<GenericRule>, String> {
        let Some(GenericSpec { regex, not_regex }) = &rule.generic else {
            return Ok(None);
        };
        Ok(Some(GenericRule {
            rule: rule.clone(),
            files: rule.file_globs()?,
            regex: regex.compile(),
            not_regex: not_regex.as_ref().map(|r| r.compile()),
        }))
    }

    /// One match per matching line, in line order.
    fn find(&self, src: &[u8]) -> Vec<RuleMatch> {
        let mut out = Vec::new();
        let mut offset = 0usize;
        for (i, raw) in src.split(|b| *b == b'\n').enumerate() {
            let start = offset;
            offset += raw.len() + 1;
            if i % 1024 == 1023 && budget::expired() {
                break;
            }
            let raw = raw.strip_suffix(b"\r").unwrap_or(raw);
            let line = String::from_utf8_lossy(raw);
            let Some(m) = self.regex.find(&line) else {
                continue;
            };
            if self.not_regex.as_ref().is_some_and(|n| n.is_match(&line)) {
                continue;
            }
            let n = u32::try_from(i + 1).unwrap_or(u32::MAX);
            out.push(RuleMatch {
                start_line: n,
                end_line: n,
                start,
                end: start + raw.len(),
                bindings: Bindings::new(),
                text: m.as_str().to_owned(),
            });
        }
        out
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
    if let Some(g) = GenericRule::new(rule).map_err(ExampleError::Failed)? {
        let _guard = DeadlineGuard::new(std::time::Duration::from_secs(5));
        return Ok(g.find(src.as_bytes()));
    }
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

/// A suggested edit of the source: the bytes `start..end` become `replacement`.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct FixEditText {
    pub start: usize,
    pub end: usize,
    pub replacement: String,
}
/// The edit a rule's `fix` or `fix_regex` gives for a match (Req 21.5).
///
/// `fix`: the whole matched text becomes the template with every `$VAR`
/// replaced by the text it is bound to, in one pass, so a bound text that
/// itself contains `$X` stays as it is. `fix_regex`: the first match of the
/// regex inside the matched text becomes the expanded replacement. `None` for
/// a rule without either, a taint or generic rule, a template that names a
/// variable this match does not bind, or a regex that finds nothing.
pub fn render_fix(rule: &SastRule, m: &RuleMatch) -> Option<FixEditText> {
    if rule.pattern.is_none() || rule.is_generic() {
        return None;
    }
    if let Some(f) = &rule.fix_regex {
        let c = f.regex.compile().captures(&m.text)?;
        let whole = c.get(0)?;
        let mut replacement = String::new();
        c.expand(&f.replacement, &mut replacement);
        return Some(FixEditText {
            start: m.start + whole.start(),
            end: m.start + whole.end(),
            replacement,
        });
    }
    let template = rule.fix.as_deref()?;
    let mut out = String::with_capacity(template.len());
    let mut rest = template;
    while let Some(i) = rest.find('$') {
        out.push_str(&rest[..i]);
        let tail = &rest[i..];
        let len = 1 + tail[1..]
            .bytes()
            .take_while(|b| b.is_ascii_uppercase() || b.is_ascii_digit() || *b == b'_')
            .count();
        if len == 1 {
            out.push('$');
        } else {
            out.push_str(m.bindings.get(&tail[..len])?);
        }
        rest = &tail[len..];
    }
    out.push_str(rest);
    Some(FixEditText {
        start: m.start,
        end: m.end,
        replacement: out,
    })
}
/// Call depth used for rule examples (the configured default, Req 18.6).
const DEFAULT_DEPTH: u32 = 5;

struct Prepared {
    rules: Vec<Compiled>,
    generic: Vec<GenericRule>,
    prefilter: Prefilter,
    needs_exprs: bool,
    /// A taint rule lists a language with cross-file analysis (Req 18.9).
    cross: bool,
}

/// The SAST_Engine (pattern and intra-file taint rules).
#[derive(Default)]
pub struct SastEngine {
    prepared: OnceLock<Prepared>,
    /// Source files for the cross-file pass in `finish`, recorded by `wants`,
    /// which runs before the cache lookup, so a warm cache cannot hide one.
    cross_files: Mutex<Vec<FileMeta>>,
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
        if !meta.minified
            && !meta.binary
            && self.prepared.get().is_some_and(|p| p.cross)
            && Language::from_path(Path::new(meta.path.as_str())).is_some_and(supports_cross_file)
            && let Ok(mut f) = self.cross_files.lock()
        {
            f.push(meta.clone());
        }
        // Minified files are skipped silently (design: Walker, minified).
        if meta.minified || meta.binary {
            Interest::Skip
        } else if Language::from_path(Path::new(meta.path.as_str())).is_some()
            || self.prepared.get().is_some_and(|p| {
                p.generic
                    .iter()
                    .any(|g| g.files.is_match(meta.path.as_str()))
            })
        {
            Interest::Text
        } else {
            Interest::Skip
        }
    }

    fn prepare(&self, ctx: &ScanContext) -> Result<(), PrepareError> {
        let mut rules = Vec::new();
        let mut generic = Vec::new();
        for loaded in ctx.rules.rules() {
            let Rule::Sast(rule) = &loaded.rule else {
                continue;
            };
            if loaded.meta.engine != EngineName::Code || !ctx.selected_rules.contains(&rule.id) {
                continue;
            }
            // Framework_Model entries are added before compiling (Req 18.11).
            let rule = &ctx.rules.expand(rule);
            if rule.is_generic() {
                let g = GenericRule::new(rule).map_err(|e| {
                    PrepareError::new(format!(
                        "rule `{}` ({}): {e}",
                        rule.id,
                        loaded.path.display()
                    ))
                })?;
                generic.extend(g);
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
        let cross = rules.iter().any(|r| {
            matches!(r.body, Body::Taint(_)) && r.languages.iter().any(|l| supports_cross_file(*l))
        });
        // A second `prepare` keeps the first result.
        let _ = self.prepared.set(Prepared {
            rules,
            generic,
            prefilter,
            needs_exprs,
            cross,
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
        let src: &[u8] = &file.content;
        // Generic-mode rules apply by file glob to a file with no grammar
        // (Req 20.1, 20.3). Shell scripts and Groovy files are the exception: the
        // line rules written for them before their grammars existed (`curl | sh`,
        // Jenkins `sh` steps) describe constructs the syntax tree does not model.
        let language = Language::from_path(Path::new(path));
        if language.is_none_or(|l| matches!(l, Language::Bash | Language::Groovy)) {
            let _guard = DeadlineGuard::new(ctx.settings.limits.taint_budget);
            for g in p.generic.iter().filter(|g| g.files.is_match(path)) {
                if engine_budget.expired() || budget::expired() {
                    break;
                }
                for m in g.find(src) {
                    emit(&g.rule, "generic", &m, src, file, sink, Vec::new());
                }
            }
        }
        let Some(language) = language else {
            return Ok(());
        };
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
                        emit(
                            &rule.rule,
                            language.rule_name(),
                            &m,
                            src,
                            file,
                            sink,
                            Vec::new(),
                        );
                    }
                }
                Body::Taint(t) => {
                    let out = t.analyze(&fctx, parsed.root(), ctx.settings.limits.taint_depth);
                    // Hits found before the deadline are real findings: keep them.
                    let rel = &file.meta.path;
                    for (h, m) in out.hits.iter().zip(taint_matches(src, &out.hits)) {
                        emit(
                            &rule.rule,
                            language.rule_name(),
                            &m,
                            src,
                            file,
                            sink,
                            trace_of(h, rel),
                        );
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

    /// Cross-file interprocedural taint (task 21.26, Req 18.9).
    fn finish(&self, ctx: &ScanContext, sink: &mut dyn Sink) -> Result<EngineOutcome, EngineError> {
        test_hooks::finish_with(self, ctx, sink, cross_threads(), &std::time::Instant::now);
        Ok(EngineOutcome::ran())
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
    language: &str,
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
    if rule.is_generic() {
        tags.push("generic-mode".to_owned());
    }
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
            language: language.to_owned(),
            cwe: rule
                .cwe
                .first()
                .map(|c| c.as_str().to_owned())
                .unwrap_or_default(),
            trace,
            context: context_window(src, m.start_line, m.end_line),
            fix: render_fix(rule, m)
                .filter(|e| e.end <= src.len() && e.replacement.as_bytes() != &src[e.start..e.end])
                .map(|e| FixSuggestion {
                    start: e.start as u64,
                    end: e.end as u64,
                    replacement: e.replacement,
                    source_sha256: content_digest(src),
                }),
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

// ---- cross-file taint (task 21.26) ----

/// The most rounds of summary composition across files; each round adds one
/// hop, and the merge only grows, so mutual recursion ends (design: Taint).
const CROSS_ROUNDS: usize = 5;
/// Warning code: the cross-file pass ran out of its budget
/// (`limits.cross_file_budget`).
pub const WARN_CROSS_FILE_BUDGET: &str = "cross_file_budget";

/// Source of the current time for the cross-file pass.
type Clock<'a> = &'a (dyn Fn() -> std::time::Instant + Sync);

/// Minimum spacing of the "linked N of M files" events (Req 6.2).
const CROSS_PROGRESS_INTERVAL: std::time::Duration = std::time::Duration::from_millis(250);

/// Progress of the cross-file pass: counts completed file analyses (Round 1,
/// later rounds and the Final_Pass) against `total`, the number of Linked_Files,
/// and reports to the [`ProgressSink`] at most once per
/// [`CROSS_PROGRESS_INTERVAL`] on `clock`, plus one final report.
struct CrossProgress<'a> {
    sink: &'a bellu_scan_core::progress::ProgressSink,
    clock: Clock<'a>,
    last: Mutex<Option<std::time::Instant>>,
    done: std::sync::atomic::AtomicUsize,
    total: usize,
}

/// The text of a progress event: `done` is shown at most `total`.
fn linked_message(done: usize, total: usize) -> String {
    format!("code: linked {} of {total} files", done.min(total))
}

impl<'a> CrossProgress<'a> {
    fn new(
        sink: &'a bellu_scan_core::progress::ProgressSink,
        clock: Clock<'a>,
        total: usize,
    ) -> Self {
        Self {
            sink,
            clock,
            last: Mutex::new(None),
            done: std::sync::atomic::AtomicUsize::new(0),
            total,
        }
    }

    /// One file analysis completed.
    fn tick(&self) {
        self.done.fetch_add(1, std::sync::atomic::Ordering::Relaxed);
        self.report(false);
    }

    /// The final event, always sent.
    fn finish(&self) {
        self.report(true);
    }

    fn report(&self, force: bool) {
        let mut last = self.last.lock().unwrap_or_else(|p| p.into_inner());
        let now = (self.clock)();
        if !force
            && last.is_some_and(|t| now.saturating_duration_since(t) < CROSS_PROGRESS_INTERVAL)
        {
            return;
        }
        *last = Some(now);
        let done = self
            .done
            .load(std::sync::atomic::Ordering::Relaxed)
            .min(self.total);
        self.sink.note(&linked_message(done, self.total));
        #[allow(clippy::cast_precision_loss)]
        self.sink
            .engine_fraction(done as f64 / self.total.max(1) as f64);
    }
}

/// Optional time limit of the cross-file pass. With no limit (the default) the
/// pass always runs to completion. With a limit `B`: `B` for the rounds,
/// counted from the start of the pass, and `B / 2` for the Final_Pass, counted
/// from its start. Running out of either share sets one `stopped` flag.
struct PassBudget<'a> {
    total: Option<std::time::Duration>,
    clock: Clock<'a>,
    rounds_deadline: Option<std::time::Instant>,
    stopped: std::sync::atomic::AtomicBool,
}

impl<'a> PassBudget<'a> {
    fn start(total: Option<std::time::Duration>, clock: Clock<'a>) -> Self {
        Self {
            total,
            clock,
            rounds_deadline: total.map(|t| clock() + t),
            stopped: std::sync::atomic::AtomicBool::new(false),
        }
    }

    /// Deadline of the Final_Pass; call when it starts.
    fn final_deadline(&self) -> Option<std::time::Instant> {
        self.total.map(|t| (self.clock)() + t / 2)
    }

    /// True (and `stopped` set) when `until` has passed.
    fn expired(&self, until: Option<std::time::Instant>) -> bool {
        let Some(until) = until else {
            return false;
        };
        let out = (self.clock)() >= until;
        if out {
            self.stopped
                .store(true, std::sync::atomic::Ordering::Relaxed);
        }
        out
    }

    fn stopped(&self) -> bool {
        self.stopped.load(std::sync::atomic::Ordering::Relaxed)
    }
}

/// `d` in the config duration notation (`2m`, `1h30m`, `90s`, `1500ms`).
fn format_budget(d: std::time::Duration) -> String {
    let ms = d.as_millis();
    if !ms.is_multiple_of(1000) {
        return format!("{ms}ms");
    }
    let secs = ms / 1000;
    let (h, m, s) = (secs / 3600, secs % 3600 / 60, secs % 60);
    let mut out = String::new();
    for (n, unit) in [(h, "h"), (m, "m"), (s, "s")] {
        if n > 0 {
            out.push_str(&format!("{n}{unit}"));
        }
    }
    if out.is_empty() {
        out.push_str("0s");
    }
    out
}

/// Phases of the cross-file pass timed by [`CrossStats`].
#[derive(Clone, Copy)]
enum Phase {
    /// Loading, Pass_1 (parse or cache read, defs and call sites).
    Pass1 = 0,
    /// Linking the call sites into file and function edges.
    Graph = 1,
    /// Computing the summaries (today: Round 1 and the later Rounds).
    Summaries = 2,
    /// The Final_Pass over the importers and the fold into findings.
    FinalPass = 3,
}

/// Timings and counters of one cross-file pass (Req 1). Counters are bumped
/// from worker threads; phases are marked on the pass `Clock`. A counter the
/// current pass does not produce stays 0.
struct CrossStats<'a> {
    clock: Clock<'a>,
    /// Start of the phase being timed.
    mark: Mutex<std::time::Instant>,
    functions: std::sync::atomic::AtomicUsize,
    analyses: std::sync::atomic::AtomicUsize,
    scc_fixpoints: std::sync::atomic::AtomicUsize,
    prefilter_skips: std::sync::atomic::AtomicUsize,
    cache_reused: std::sync::atomic::AtomicUsize,
    fallback_files: std::sync::atomic::AtomicUsize,
    phases: Mutex<[std::time::Duration; 4]>,
}

/// What [`test_hooks::cross_stats`] returns: the values of the latest
/// cross-file pass.
#[doc(hidden)]
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct CrossStatsSnapshot {
    pub functions: usize,
    pub analyses: usize,
    pub scc_fixpoints: usize,
    pub prefilter_skips: usize,
    pub cache_reused: usize,
    pub fallback_files: usize,
    pub pass1: std::time::Duration,
    pub graph: std::time::Duration,
    pub summaries: std::time::Duration,
    pub final_pass: std::time::Duration,
}

impl CrossStatsSnapshot {
    /// Text of the timings note.
    fn timings_message(&self) -> String {
        let s = |d: std::time::Duration| format!("{:.3}s", d.as_secs_f64());
        format!(
            "code: cross-file timings: pass1 {}, graph {}, summaries {}, final_pass {}",
            s(self.pass1),
            s(self.graph),
            s(self.summaries),
            s(self.final_pass)
        )
    }

    /// Text of the counters note.
    fn counters_message(&self) -> String {
        format!(
            "code: cross-file counters: functions {}, analyses {}, scc_fixpoints {}, prefilter_skips {}, cache_reused {}, fallback_files {}",
            self.functions,
            self.analyses,
            self.scc_fixpoints,
            self.prefilter_skips,
            self.cache_reused,
            self.fallback_files
        )
    }
}

/// Stats of the latest cross-file pass in this process (test hook).
static CROSS_STATS: Mutex<Option<CrossStatsSnapshot>> = Mutex::new(None);

impl<'a> CrossStats<'a> {
    /// Starts timing the first phase now.
    fn start(clock: Clock<'a>) -> Self {
        let zero = || std::sync::atomic::AtomicUsize::new(0);
        Self {
            clock,
            mark: Mutex::new(clock()),
            functions: zero(),
            analyses: zero(),
            scc_fixpoints: zero(),
            prefilter_skips: zero(),
            cache_reused: zero(),
            fallback_files: zero(),
            phases: Mutex::new([std::time::Duration::ZERO; 4]),
        }
    }

    /// Ends `phase` now: adds the time since the previous mark to it and
    /// starts timing the next phase.
    fn end(&self, phase: Phase) {
        let now = (self.clock)();
        let mut mark = self.mark.lock().unwrap_or_else(|p| p.into_inner());
        let took = now.saturating_duration_since(*mark);
        *mark = now;
        self.phases.lock().unwrap_or_else(|p| p.into_inner())[phase as usize] += took;
    }

    fn snapshot(&self) -> CrossStatsSnapshot {
        let get = |c: &std::sync::atomic::AtomicUsize| c.load(std::sync::atomic::Ordering::Relaxed);
        let ph = *self.phases.lock().unwrap_or_else(|p| p.into_inner());
        CrossStatsSnapshot {
            functions: get(&self.functions),
            analyses: get(&self.analyses),
            scc_fixpoints: get(&self.scc_fixpoints),
            prefilter_skips: get(&self.prefilter_skips),
            cache_reused: get(&self.cache_reused),
            fallback_files: get(&self.fallback_files),
            pass1: ph[Phase::Pass1 as usize],
            graph: ph[Phase::Graph as usize],
            summaries: ph[Phase::Summaries as usize],
            final_pass: ph[Phase::FinalPass as usize],
        }
    }

    /// At the end of the pass: keeps the values for the test hook and sends
    /// the timings and counters notes to `progress`. The crate has no debug
    /// log; when one is added, the same two lines go there.
    fn report(&self, progress: Option<&bellu_scan_core::progress::ProgressSink>) {
        let snap = self.snapshot();
        if let Some(sink) = progress {
            sink.note(&snap.timings_message());
            sink.note(&snap.counters_message());
        }
        *CROSS_STATS.lock().unwrap_or_else(|p| p.into_inner()) = Some(snap);
    }
}

/// A source file loaded for the cross-file pass.
struct CrossFile {
    input: FileInput,
    language: Language,
}

/// Reads a recorded file again (the per-file phase does not keep content).
fn load(ctx: &ScanContext, meta: FileMeta) -> Option<CrossFile> {
    use std::io::Read;
    let language = Language::from_path(Path::new(meta.path.as_str()))?;
    let abs = ctx.target_root.join(meta.path.as_str());
    // The Walker does not follow symlinks for content; neither does this.
    let m = std::fs::symlink_metadata(&abs).ok()?;
    let cap = ctx.settings.limits.file_size;
    if !m.is_file() || m.len() > cap {
        return None;
    }
    let mut buf = Vec::new();
    std::fs::File::open(&abs)
        .and_then(|f| f.take(cap).read_to_end(&mut buf))
        .ok()?;
    Some(CrossFile {
        input: FileInput {
            meta,
            abs_path: abs,
            content: Arc::from(buf),
        },
        language,
    })
}

/// Files parsed by the cross-file pass since process start (test hook).
static CROSS_PARSES: std::sync::atomic::AtomicUsize = std::sync::atomic::AtomicUsize::new(0);
/// Files given a Round-1 analysis since process start (test hook).
static CROSS_ROUND1: std::sync::atomic::AtomicUsize = std::sync::atomic::AtomicUsize::new(0);
/// Number of files each Round analyzed in the latest cross-file pass (test hook).
static CROSS_ROUND_WORK: std::sync::Mutex<Vec<usize>> = std::sync::Mutex::new(Vec::new());

/// Cached Round-1 result of a file: per rule id, the summaries of the rule's
/// analysis against empty exports (locations still [`LOCAL`](crate::taint::LOCAL)).
type CachedRound1 = Vec<(String, Vec<(SumKey, Summary)>)>;
/// The cross-file inputs of one file, as stored in the File_Cache. It holds
/// only file-local facts: no file index, no rule index, no link. Linking
/// always runs fresh from `calls` against the current file set. The lookups
/// of the Round-1 analysis are not stored, as they depend on the other files.
///
/// The per-function results of the summaries pass (`fns`) refer to other
/// files by path ([`CachedFn::files`]), never by index, so an entry stays
/// valid when files are added or removed elsewhere.
#[derive(Deserialize)]
struct CrossEntry {
    defs: Vec<String>,
    calls: Vec<CallSite>,
    /// The file's functions and their calls ([`Outline`]), so a cache hit
    /// has real function nodes in the Call_Graph.
    outline: Option<CachedOutline>,
    /// `None` when the file was not analyzed in Round 1 (it was not linked).
    round1: Option<CachedRound1>,
    /// One record per finished Call_Graph node and analyzed rule.
    #[serde(default)]
    fns: Vec<CachedFn>,
}
/// [`CrossEntry`] as it is written.
#[derive(Serialize)]
struct CrossEntryRef<'a> {
    defs: &'a [String],
    calls: &'a [CallSite],
    outline: Option<CachedOutline>,
    round1: Option<CachedRound1>,
    fns: Vec<CachedFn>,
}
/// An [`Outline`] in a form JSON can hold (map keys must be strings).
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
struct CachedOutline {
    fns: Vec<(SumKey, Vec<callgraph::FnCall>)>,
    top: Vec<callgraph::FnCall>,
}
impl CachedOutline {
    fn of(o: &Outline) -> Self {
        CachedOutline {
            fns: o
                .fns
                .iter()
                .map(|(k, c)| (k.clone(), c.iter().cloned().collect()))
                .collect(),
            top: o.top.iter().cloned().collect(),
        }
    }
    /// `None` when a function key repeats (the entry does not match).
    fn into_outline(self) -> Option<Outline> {
        let n = self.fns.len();
        let fns: BTreeMap<SumKey, BTreeSet<callgraph::FnCall>> = self
            .fns
            .into_iter()
            .map(|(k, c)| (k, c.into_iter().collect()))
            .collect();
        (fns.len() == n).then(|| Outline {
            fns,
            top: self.top.into_iter().collect(),
        })
    }
}
/// The results of one Call_Graph node for one rule in the summaries pass
/// ([`Linked::levels`]), as stored in the cross entry of the node's file
/// (sast-summaries-once, Req 4.1): the node's value at every step of the
/// Reference_Mode schedule, from which its exports follow, and its final
/// hits. File references (sink and source files in values and hits) are
/// positions in `files`.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
struct CachedFn {
    rule: String,
    /// `None`: the top level (for an opaque file, the whole file).
    key: Option<SumKey>,
    /// Paths of the other files the values and hits refer to.
    files: Vec<String>,
    /// Distinct values, each in the file's own terms.
    vals: Vec<Vec<(SumKey, Summary)>>,
    /// Index into `vals` of the value at each step ([`NO_VALUE`]: none).
    steps: Vec<u32>,
    /// Largest height an analysis of the node reported.
    height: u32,
    /// Digest of the callee values the node read, each keyed by the callee's
    /// `(path, SumKey)` and stored digest ([`Levels::inputs_digest`]).
    inputs: String,
    /// The file imported another file, so the node has Final_Pass hits.
    importer: bool,
    /// Final_Pass hits, positioned for [`fold_hits`].
    hits: Vec<CachedHit>,
}
/// A [`TaintHit`] with its position, files as positions in
/// [`CachedFn::files`].
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
struct CachedHit {
    pos: usize,
    start: usize,
    end: usize,
    sink_line: u32,
    sink_end_line: u32,
    source_line: u32,
    sink_file: Option<u32>,
    source_file: Option<u32>,
    steps: Vec<u32>,
}
/// A [`CachedFn`] read back, file references resolved against the current
/// file set.
#[derive(Debug, Clone)]
struct FnCache {
    vals: Vec<Sums>,
    steps: Vec<u32>,
    height: u32,
    /// [`CachedFn::inputs`]: compared with the inputs of this scan.
    inputs: String,
    importer: bool,
    hits: Vec<(usize, TaintHit)>,
    /// [`value_digest`] of the record as stored.
    value: String,
}
/// The [`FnCache`] records of a cache hit, by rule id, then node key.
type HitFns = HashMap<String, HashMap<Option<SumKey>, FnCache>>;
/// Intra-file rounds of the summaries pass at taint depth `depth`.
fn schedule_rounds(depth: u32) -> usize {
    usize::try_from(depth.max(1)).unwrap_or(usize::MAX / 8) + 1
}
/// Steps of the Reference_Mode schedule of one node ([`Levels::steps`]).
fn schedule_steps(depth: u32) -> usize {
    (CROSS_ROUNDS + 1) * schedule_rounds(depth)
}
/// What a cross entry must agree with to be used.
struct EntryCheck<'a> {
    /// Steps of each [`CachedFn`].
    steps: usize,
    /// Ids of the cross-file rules.
    rules: HashSet<&'a str>,
    /// Index of each file of the pass by path.
    paths: HashMap<&'a str, usize>,
}
/// Encodes `node`'s table `t` of rule `rule` for the cache; `paths[i]` is
/// the path of file `i`. `None` when a value refers to a file not in
/// `paths`.
fn encode_fn(
    rule: &str,
    key: Option<SumKey>,
    t: &Table,
    paths: &[&str],
    importer: bool,
) -> Option<CachedFn> {
    let mut files: Vec<String> = Vec::new();
    let mut at: HashMap<u32, u32> = HashMap::new();
    let mut map = |i: u32| -> Option<u32> {
        if let Some(&p) = at.get(&i) {
            return Some(p);
        }
        let path = *paths.get(usize::try_from(i).ok()?)?;
        let p = u32::try_from(files.len()).ok()?;
        files.push(path.to_owned());
        at.insert(i, p);
        Some(p)
    };
    let mut vals = Vec::with_capacity(t.vals.len());
    for v in &t.vals {
        let mut list = Vec::with_capacity(v.len());
        for (k, s) in sums_to_list(v) {
            list.push((k, s.map_files(&mut map)?));
        }
        vals.push(list);
    }
    let mut hits = Vec::with_capacity(t.hits.len());
    for (pos, h) in &t.hits {
        let mut file = |f: Option<usize>| -> Option<Option<u32>> {
            match f {
                None => Some(None),
                Some(f) => map(u32::try_from(f).ok()?).map(Some),
            }
        };
        hits.push(CachedHit {
            pos: *pos,
            start: h.start,
            end: h.end,
            sink_line: h.sink_line,
            sink_end_line: h.sink_end_line,
            source_line: h.source_line,
            sink_file: file(h.sink_file)?,
            source_file: file(h.source_file)?,
            steps: h.steps.clone(),
        });
    }
    Some(CachedFn {
        rule: rule.to_owned(),
        key,
        files,
        vals,
        steps: t.v.clone(),
        height: t.height,
        inputs: String::new(),
        importer,
        hits,
    })
}
/// Digest of the values of a record, the part its callers read.
fn value_digest(c: &CachedFn) -> String {
    let text = serde_json::to_string(&(&c.files, &c.vals, &c.steps)).unwrap_or_default();
    content_digest(text.as_bytes())
}
/// Reads record `c` back against the current file set. `Err` when the
/// record does not fit the entry (the entry is discarded); `Ok(None)` when
/// it refers to a file that is no longer in the pass (only the record is
/// dropped).
fn decode_fn(c: CachedFn, check: &EntryCheck) -> Result<Option<FnCache>, ()> {
    let n_vals = c.vals.len();
    if c.steps.len() != check.steps
        || c.steps
            .iter()
            .any(|&s| s != NO_VALUE && s as usize >= n_vals)
    {
        return Err(());
    }
    let value = value_digest(&c);
    let mut missing = false;
    let resolved: Vec<Option<u32>> = c
        .files
        .iter()
        .map(|p| {
            let got = check
                .paths
                .get(p.as_str())
                .and_then(|&i| u32::try_from(i).ok());
            missing |= got.is_none();
            got
        })
        .collect();
    if missing {
        return Ok(None);
    }
    let mut bad = false;
    let mut map = |p: u32| -> Option<u32> {
        let got = resolved.get(p as usize).copied().flatten();
        bad |= got.is_none();
        got
    };
    let mut vals = Vec::with_capacity(n_vals);
    for v in c.vals {
        let mut sums = Sums::new();
        for (k, s) in v {
            let Some(s) = s.map_files(&mut map) else {
                return Err(());
            };
            sums.insert(k, s);
        }
        vals.push(sums);
    }
    let mut hits = Vec::with_capacity(c.hits.len());
    for h in c.hits {
        let mut file = |f: Option<u32>| match f {
            None => Ok(None),
            Some(p) => map(p).map(|i| Some(i as usize)).ok_or(()),
        };
        let hit = TaintHit {
            start: h.start,
            end: h.end,
            sink_line: h.sink_line,
            sink_end_line: h.sink_end_line,
            source_line: h.source_line,
            sink_file: file(h.sink_file)?,
            source_file: file(h.source_file)?,
            steps: h.steps,
        };
        hits.push((h.pos, hit));
    }
    if bad {
        return Err(());
    }
    Ok(Some(FnCache {
        vals,
        steps: c.steps,
        height: c.height,
        inputs: c.inputs,
        importer: c.importer,
        hits,
        value,
    }))
}
/// A cross entry read back. `None` when it cannot be decoded or does not
/// match the pass ([`EntryCheck`]): the entry is discarded and the file
/// analyzed again (Req 4.6).
fn decode_entry(text: &str, check: &EntryCheck) -> Option<(CrossEntry, Option<Outline>, HitFns)> {
    let mut e = serde_json::from_str::<CrossEntry>(text).ok()?;
    let outline = match e.outline.take() {
        Some(o) => Some(o.into_outline()?),
        None => None,
    };
    let mut fns = HitFns::new();
    for c in std::mem::take(&mut e.fns) {
        if !check.rules.contains(c.rule.as_str()) {
            return None;
        }
        // A function record needs the function in the outline.
        if let Some(k) = &c.key
            && !outline.as_ref().is_some_and(|o| o.fns.contains_key(k))
        {
            return None;
        }
        let (rule, key) = (c.rule.clone(), c.key.clone());
        if let Some(got) = decode_fn(c, check).ok()? {
            let by_key = fns.entry(rule).or_default();
            if by_key.insert(key, got).is_some() {
                return None;
            }
        }
    }
    Some((e, outline, fns))
}
/// The cross entry text of a file.
fn encode_entry(
    defs: &[String],
    calls: &[CallSite],
    outline: Option<&Outline>,
    round1: Option<CachedRound1>,
    fns: Vec<CachedFn>,
) -> String {
    let e = CrossEntryRef {
        defs,
        calls,
        outline: outline.map(CachedOutline::of),
        round1,
        fns,
    };
    serde_json::to_string(&e).unwrap_or_default()
}
/// What Pass_1 learns from one file: its parse, the functions it defines and
/// the calls it makes. A cache hit has no parse.
struct Pass1 {
    parsed: Option<ParsedFile>,
    defs: std::collections::HashSet<String>,
    sites: Vec<CallSite>,
    /// The functions and their calls (`None`: opaque in the Call_Graph).
    outline: Option<Outline>,
    /// Round-1 summaries from a cache hit.
    round1: Option<CachedRound1>,
    /// Per-function records from a cache hit.
    fns: HitFns,
    /// Digest of the entry text of a cache hit.
    loaded: Option<String>,
    hit: bool,
    /// Content digest, when the cache is on.
    digest: Option<String>,
}
/// Hash of what, besides the file, decides a cross entry: the cross-file rules
/// and the taint depth. The orchestrator's `rules_hash` is not on the
/// `ScanContext`, so the engine derives its own; it changes when a rule does.
fn cross_rules_hash(rules: &[(&Compiled, &TaintRule)], depth: impl std::fmt::Debug) -> String {
    let mut text = format!("cross\ndepth:{depth:?}\n");
    for (c, _) in rules {
        text.push_str(&format!("{:?}\n", c.rule));
    }
    content_digest(text.as_bytes())
}
fn cross_key<'a>(ctx: &'a ScanContext, digest: &'a str, rules_hash: &'a str) -> FileKey<'a> {
    FileKey {
        file_digest: digest,
        engine: EngineName::Code,
        engine_version: VERSION,
        rule_pack_version: ctx.rules.version(),
        rules_hash,
    }
}
/// Reads the cross entry of `file` from the cache, or else parses it once and
/// reads its definitions and calls, under the file's own deadline. `None`
/// when the file cannot be parsed or walked in time.
fn pass1(
    ctx: &ScanContext,
    file: &CrossFile,
    cache: Option<&FileCache<'_>>,
    rules_hash: &str,
    check: &EntryCheck,
) -> Option<Pass1> {
    let digest = cache.map(|_| content_digest(&file.input.content));
    if let (Some(c), Some(d)) = (cache, digest.as_deref())
        && let Some(text) = c.get_cross(&file.input.meta.path, &cross_key(ctx, d, rules_hash))
        && let Some((e, outline, fns)) = decode_entry(&text, check)
    {
        return Some(Pass1 {
            parsed: None,
            defs: e.defs.into_iter().collect(),
            sites: e.calls,
            outline,
            round1: e.round1,
            fns,
            loaded: Some(content_digest(text.as_bytes())),
            hit: true,
            digest,
        });
    }
    let _guard = DeadlineGuard::new(ctx.settings.limits.taint_budget);
    CROSS_PARSES.fetch_add(1, std::sync::atomic::Ordering::Relaxed);
    let parsed = parse(file.language, &file.input.content).ok()?;
    let (defs, sites, outline) = {
        let fc = FileCtx::new(&parsed, &file.input.content, false);
        if !fc.complete() {
            return None;
        }
        let defs = fc
            .functions
            .iter()
            .filter_map(|n| function_name(&fc, *n))
            .collect();
        (defs, call_sites(&fc), callgraph::outline(&fc))
    };
    Some(Pass1 {
        parsed: Some(parsed),
        defs,
        sites,
        outline: Some(outline),
        round1: None,
        fns: HitFns::new(),
        loaded: None,
        hit: false,
        digest,
    })
}
/// Outcome, summaries and summary lookups of one rule on one file:
/// `(rule index, outcome, sums, reads)`.
type RuleResult = (usize, TaintOutcome, Sums, ReadSet);

/// Hooks for tests of the cross-file pass.
#[doc(hidden)]
pub mod test_hooks {
    use super::*;

    /// Number of files the cross-file pass has parsed in this process.
    pub fn cross_parse_count() -> usize {
        CROSS_PARSES.load(std::sync::atomic::Ordering::Relaxed)
    }

    /// Files given a Round-1 analysis in this process.
    pub fn cross_round1_count() -> usize {
        CROSS_ROUND1.load(std::sync::atomic::Ordering::Relaxed)
    }

    /// Size of the work list of each Round of the latest cross-file pass.
    pub fn cross_round_work() -> Vec<usize> {
        CROSS_ROUND_WORK
            .lock()
            .map(|v| v.clone())
            .unwrap_or_default()
    }

    /// Timings and counters of the latest cross-file pass in this process
    /// (all zero before the first pass).
    pub fn cross_stats() -> CrossStatsSnapshot {
        CROSS_STATS
            .lock()
            .map(|s| s.clone().unwrap_or_default())
            .unwrap_or_default()
    }

    /// [`SastEngine::finish`] with the worker count and the clock of the
    /// cross-file pass chosen by the caller.
    pub fn finish_with(
        engine: &SastEngine,
        ctx: &ScanContext,
        sink: &mut dyn Sink,
        threads: usize,
        clock: &(dyn Fn() -> std::time::Instant + Sync),
    ) {
        let mode = CrossMode {
            reference: false,
            prefilter: true,
        };
        finish_mode(engine, ctx, sink, threads, clock, mode);
    }

    /// [`finish_with`] with the Rule_Prefilter off: every rule is evaluated
    /// for every linked file of its language. Findings must equal those of
    /// [`finish_with`].
    pub fn finish_without_prefilter(
        engine: &SastEngine,
        ctx: &ScanContext,
        sink: &mut dyn Sink,
        threads: usize,
        clock: &(dyn Fn() -> std::time::Instant + Sync),
    ) {
        let mode = CrossMode {
            reference: false,
            prefilter: false,
        };
        finish_mode(engine, ctx, sink, threads, clock, mode);
    }

    /// [`finish_with`] in reference mode: every `(file, rule)` pair is
    /// analyzed again in every round, whether or not it read a changed
    /// summary, and the Rule_Prefilter is off. Findings must equal those of
    /// [`finish_with`].
    pub fn finish_reference(
        engine: &SastEngine,
        ctx: &ScanContext,
        sink: &mut dyn Sink,
        threads: usize,
        clock: &(dyn Fn() -> std::time::Instant + Sync),
    ) {
        let mode = CrossMode {
            reference: true,
            prefilter: false,
        };
        finish_mode(engine, ctx, sink, threads, clock, mode);
    }

    fn finish_mode(
        engine: &SastEngine,
        ctx: &ScanContext,
        sink: &mut dyn Sink,
        threads: usize,
        clock: &(dyn Fn() -> std::time::Instant + Sync),
        mode: CrossMode,
    ) {
        let Some(p) = engine.prepared.get() else {
            return;
        };
        let mut files = engine
            .cross_files
            .lock()
            .map(|mut f| std::mem::take(&mut *f))
            .unwrap_or_default();
        if p.cross && files.len() > 1 {
            files.sort_by(|a, b| a.path.cmp(&b.path));
            files.dedup_by(|a, b| a.path == b.path);
            cross_file_with(p, ctx, files, sink, threads, clock, mode);
        }
    }
}

/// How [`cross_file_with`] runs (test hooks pick the non-default modes).
#[derive(Clone, Copy)]
struct CrossMode {
    /// Re-analyze every pair in every round (see [`cross_file_with`]).
    reference: bool,
    /// Apply the Rule_Prefilter ([`relevant_files`]).
    prefilter: bool,
}

/// The Rule_Prefilter (Req 2): per rule, the files whose analysis can matter
/// for a cross-file finding, or `None` when the rule is relevant everywhere.
///
/// A file can match a sink of rule `r` only when its literals satisfy the
/// sink requirement [`TaintRule::required`] (the OR of the sinks; sources
/// are never used to filter, Req 2.1). A finding needs a sink match in the
/// importer or in a file its calls reach, so only the files that reach a sink
/// file over `deps` edges (reverse closure) can report one; they read the
/// summaries of every file they reach (forward closure), for example a
/// source returned from a helper. The result is closed under `deps`, so a
/// relevant file never reads the summary of a skipped one. A sink with no
/// extractable literal ([`Required::Always`]) keeps the rule everywhere
/// (Req 2.3). `sinks[i][r]`: file `i` satisfies the sink requirement of `r`.
fn relevant_files(
    rules: &[(&Compiled, &TaintRule)],
    deps: &[BTreeSet<usize>],
    sinks: &[Vec<bool>],
) -> Vec<Option<Vec<bool>>> {
    let n = deps.len();
    let mut rdeps: Vec<Vec<usize>> = vec![Vec::new(); n];
    for (i, to) in deps.iter().enumerate() {
        for &t in to {
            rdeps[t].push(i);
        }
    }
    rules
        .iter()
        .enumerate()
        .map(|(r, (_, t))| {
            if *t.required() == Required::Always {
                return None;
            }
            let mut seen = vec![false; n];
            let mut stack: Vec<usize> = (0..n).filter(|&i| sinks[i][r]).collect();
            stack.iter().for_each(|&i| seen[i] = true);
            // Reverse closure: every file that can call into a sink file.
            let mut callers = Vec::new();
            while let Some(i) = stack.pop() {
                callers.push(i);
                for &c in &rdeps[i] {
                    if !std::mem::replace(&mut seen[c], true) {
                        stack.push(c);
                    }
                }
            }
            // Forward closure of that set: the summaries those files read.
            let mut stack = callers;
            while let Some(i) = stack.pop() {
                for &d in &deps[i] {
                    if !std::mem::replace(&mut seen[d], true) {
                        stack.push(d);
                    }
                }
            }
            Some(seen)
        })
        .collect()
}

/// Two-pass cross-file taint (Req 18.9). Pass 1 records, per file, the
/// functions it defines and the calls it makes, links calls to files by
/// import and by package ([`Linker`]) and keeps the files on a link. Pass 2
/// computes the summaries and the cross-file hits: in Reference_Mode
/// ([`Linked::rounds`], `mode.reference`) by whole-file Rounds, otherwise
/// once per Call_Graph node in bottom-up order ([`Linked::levels`]); both
/// give the same findings. Only flows whose source or sink lies in another
/// file are reported here; flows inside one file come from `scan_file`.
///
/// With `mode.prefilter`, a `(file, rule)` pair outside [`relevant_files`]
/// is never analyzed.
///
/// Runs on `threads` worker threads; results are folded in item order, so the
/// output does not depend on `threads`. `clock` is the time source of the
/// budget.
fn cross_file_with(
    p: &Prepared,
    ctx: &ScanContext,
    metas: Vec<FileMeta>,
    sink: &mut dyn Sink,
    threads: usize,
    clock: Clock<'_>,
    mode: CrossMode,
) {
    // `limits.cross_file_engine: reference` runs the Reference_Mode path,
    // the same mode as `test_hooks::finish_reference` (Req 7.2).
    let mode = match ctx.settings.limits.cross_file_engine {
        bellu_scan_config::CrossEngine::Reference => CrossMode {
            reference: true,
            prefilter: false,
        },
        bellu_scan_config::CrossEngine::Summaries => mode,
    };
    let stats = CrossStats::start(clock);
    let rules: Vec<(&Compiled, &TaintRule)> = p
        .rules
        .iter()
        .filter_map(|c| match &c.body {
            Body::Taint(t) if c.languages.iter().any(|l| supports_cross_file(*l)) => Some((c, t)),
            _ => None,
        })
        .collect();
    // Tests, fixtures, mocks and vendored code are scanned file by file, but
    // they are not linked across files: they import much and are rarely the
    // path of a real flow, and on a large repository they are most of the work.
    let files: Vec<CrossFile> = metas
        .into_iter()
        .filter(|m| !cross_file_noise(m.path.as_str()))
        .filter_map(|m| load(ctx, m))
        .collect();
    let paths: Vec<(&str, Language)> = files
        .iter()
        .map(|f| (f.input.meta.path.as_str(), f.language))
        .collect();
    let cache = ctx
        .cache
        .as_ref()
        .filter(|c| c.is_enabled())
        .map(|c| c.files(&ctx.target_root));
    let rules_hash = cross_rules_hash(&rules, ctx.settings.limits.taint_depth);
    let mut linker = Linker::new(&paths);
    let all: Vec<usize> = (0..files.len()).collect();
    let check = EntryCheck {
        steps: schedule_steps(ctx.settings.limits.taint_depth),
        rules: rules.iter().map(|(c, _)| c.rule.id.as_str()).collect(),
        paths: paths
            .iter()
            .enumerate()
            .map(|(i, (p, _))| (*p, i))
            .collect(),
    };
    let kept = par_map(&all, threads, |i| {
        pass1(ctx, &files[i], cache.as_ref(), &rules_hash, &check)
    });
    drop(check);
    // parsed[i] is set for a file parsed in Pass_1 (`None`: it cannot be
    // parsed) and unset for a cache hit, which is parsed on first need.
    let parsed: Vec<OnceLock<Option<ParsedFile>>> =
        (0..files.len()).map(|_| OnceLock::new()).collect();
    let mut sites = Vec::with_capacity(files.len());
    let mut digests: Vec<Option<String>> = vec![None; files.len()];
    // fresh[i]: analyzed now, not read from the cache.
    let mut fresh = vec![false; files.len()];
    let mut hit_round1: Vec<Option<CachedRound1>> = (0..files.len()).map(|_| None).collect();
    let mut hit = vec![false; files.len()];
    let mut defs_kept: Vec<Vec<String>> = vec![Vec::new(); files.len()];
    let mut outlines: Vec<Option<Outline>> = (0..files.len()).map(|_| None).collect();
    let mut hit_fns: Vec<HitFns> = (0..files.len()).map(|_| HitFns::new()).collect();
    let mut loaded: Vec<Option<String>> = vec![None; files.len()];
    for (i, got) in kept.into_iter().enumerate() {
        let (defs, s) = match got {
            Some(k) => {
                outlines[i] = k.outline;
                if let Some(pf) = k.parsed {
                    let _ = parsed[i].set(Some(pf));
                    fresh[i] = true;
                }
                hit[i] = k.hit;
                hit_round1[i] = k.round1;
                hit_fns[i] = k.fns;
                loaded[i] = k.loaded;
                digests[i] = k.digest;
                (k.defs, k.sites)
            }
            None => {
                let _ = parsed[i].set(None);
                Default::default()
            }
        };
        if cache.is_some() {
            let mut d: Vec<String> = defs.iter().cloned().collect();
            d.sort();
            defs_kept[i] = d;
        }
        linker.set_defs(i, defs);
        sites.push(s);
    }
    stats.end(Phase::Pass1);
    // deps[i]: the files whose summaries file i reads.
    let mut deps: Vec<BTreeSet<usize>> = vec![BTreeSet::new(); files.len()];
    let mut importers = BTreeSet::new();
    let mut involved = BTreeSet::new();
    for (i, s) in sites.iter().enumerate() {
        let to = linker.links(i, s);
        if !to.is_empty() {
            importers.insert(i);
            involved.insert(i);
            involved.extend(to.iter().copied());
            deps[i] = to;
        }
    }
    // Function-level Call_Graph (Req 3.1). Only files with a link resolve
    // calls into other files; the rest have same-file edges only.
    let outline_refs: Vec<Option<&Outline>> = outlines.iter().map(Option::as_ref).collect();
    let mut graph = CallGraph::new(&outline_refs);
    let edges = par_map(&all, threads, |i| {
        graph.resolve(&linker, i, outline_refs[i], &sites[i], !deps[i].is_empty())
    });
    for (i, e) in edges.into_iter().enumerate() {
        graph.set_callees(i, e);
    }
    drop(outline_refs);
    stats
        .functions
        .store(graph.functions(), std::sync::atomic::Ordering::Relaxed);
    // Rule_Prefilter (Req 2): the sink literals of each involved file, read
    // once, then per rule the files that can matter (`None`: all of them).
    let relevant: Vec<Option<Vec<bool>>> = if mode.prefilter && !importers.is_empty() {
        let inv: Vec<usize> = involved.iter().copied().collect();
        let got = par_map(&inv, threads, |i| {
            let present = p.prefilter.present(&files[i].input.content);
            rules
                .iter()
                .map(|(_, t)| t.required().satisfied(&present))
                .collect::<Vec<bool>>()
        });
        let mut sinks = vec![vec![false; rules.len()]; files.len()];
        for (&i, s) in inv.iter().zip(got) {
            sinks[i] = s;
        }
        relevant_files(&rules, &deps, &sinks)
    } else {
        vec![None; rules.len()]
    };
    let pass = Linked {
        p,
        ctx,
        rules,
        files,
        linker,
        deps,
        importers,
        involved,
        relevant,
        cache,
        rules_hash,
        sites,
        digests,
        fresh,
        hit,
        hit_round1,
        hit_fns,
        loaded,
        defs_kept,
        outlines,
        threads,
        clock,
    };
    let skipped = pass
        .involved
        .iter()
        .flat_map(|&i| (0..pass.rules.len()).map(move |r| (i, r)))
        .filter(|&(i, r)| {
            pass.rules[r].0.languages.contains(&pass.files[i].language) && !pass.want(i, r)
        })
        .count();
    stats
        .prefilter_skips
        .store(skipped, std::sync::atomic::Ordering::Relaxed);
    stats.end(Phase::Graph);
    if pass.importers.is_empty() {
        // Nothing is linked: keep the entries for the next scan.
        store_cross(
            ctx,
            pass.cache.as_ref(),
            &pass.rules_hash,
            &pass.files,
            threads,
            |i| pass.fresh[i].then(|| pass.entry_text(i, None, Vec::new())),
            &pass.digests,
        );
        stats.report(ctx.progress.as_deref());
        return;
    }
    let (best, stopped) = if mode.reference {
        pass.rounds(parsed, mode.reference, &stats)
    } else {
        pass.levels(parsed, &graph, &stats)
    };
    pass.emit_best(best, stopped, sink);
    stats.end(Phase::FinalPass);
    stats.report(ctx.progress.as_deref());
}

/// The best cross-file hit per `(rule, sink file, start, end)`, with the
/// importer that found it.
type Best = HashMap<(usize, usize, usize, usize), (usize, TaintHit)>;

/// Adds the hits importer `i` found for rule `r` to `best`: cross-file flows
/// only, one per rule and sink, the shortest path kept, then the lowest
/// importer (Req 18.8).
fn keep_best(best: &mut Best, r: usize, i: usize, hits: impl IntoIterator<Item = TaintHit>) {
    for h in hits {
        if h.sink_file.is_none() && h.source_file.is_none() {
            continue;
        }
        let key = (r, h.sink_file.unwrap_or(i), h.start, h.end);
        let better = best
            .get(&key)
            .is_none_or(|(j, b)| (h.steps.len(), i) < (b.steps.len(), *j));
        if better {
            best.insert(key, (i, h));
        }
    }
}

/// What the summary passes share after linking: the linked files, their
/// links, the Rule_Prefilter and the cache state of Pass_1.
struct Linked<'a> {
    p: &'a Prepared,
    ctx: &'a ScanContext,
    rules: Vec<(&'a Compiled, &'a TaintRule)>,
    files: Vec<CrossFile>,
    linker: Linker,
    /// deps[i]: the files whose summaries file i reads.
    deps: Vec<BTreeSet<usize>>,
    /// Files with a link to another file.
    importers: BTreeSet<usize>,
    /// Importers and the files they link to.
    involved: BTreeSet<usize>,
    /// Per rule, the files the Rule_Prefilter keeps (`None`: all).
    relevant: Vec<Option<Vec<bool>>>,
    cache: Option<FileCache<'a>>,
    rules_hash: String,
    sites: Vec<Vec<CallSite>>,
    digests: Vec<Option<String>>,
    /// fresh[i]: parsed in Pass_1, not read from the cache.
    fresh: Vec<bool>,
    hit: Vec<bool>,
    /// Round-1 summaries of a cache hit.
    hit_round1: Vec<Option<CachedRound1>>,
    /// Per-function records of a cache hit.
    hit_fns: Vec<HitFns>,
    /// Digest of the entry text of a cache hit.
    loaded: Vec<Option<String>>,
    defs_kept: Vec<Vec<String>>,
    /// Outline of each file (`None`: opaque), stored in its cross entry.
    outlines: Vec<Option<Outline>>,
    threads: usize,
    clock: Clock<'a>,
}

impl Linked<'_> {
    /// The cross entry text of file `i` with these results.
    fn entry_text(&self, i: usize, round1: Option<CachedRound1>, fns: Vec<CachedFn>) -> String {
        encode_entry(
            &self.defs_kept[i],
            &self.sites[i],
            self.outlines[i].as_ref(),
            round1,
            fns,
        )
    }

    /// The pair (file i, rule r) is analyzed.
    fn want(&self, i: usize, r: usize) -> bool {
        self.rules[r].0.languages.contains(&self.files[i].language)
            && self.relevant[r].as_ref().is_none_or(|v| v[i])
    }

    /// Index of each rule by id.
    fn rule_index(&self) -> HashMap<&str, usize> {
        self.rules
            .iter()
            .enumerate()
            .map(|(r, (c, _))| (c.rule.id.as_str(), r))
            .collect()
    }

    /// Reference_Mode: exported summaries are built in Rounds (each Round
    /// analyzes every linked file with the summaries of the Round before)
    /// until nothing changes or [`CROSS_ROUNDS`] passed, then the importing
    /// files are analyzed a last time (the Final_Pass).
    ///
    /// A Round re-analyzes a `(file, rule)` pair only when the pair read a
    /// summary that changed in the Round before; `reference` re-analyzes
    /// every pair instead. Returns the best hits and whether the budget ran
    /// out.
    fn rounds(
        &self,
        mut parsed: Vec<OnceLock<Option<ParsedFile>>>,
        reference: bool,
        stats: &CrossStats,
    ) -> (Best, bool) {
        let (ctx, rules, files, linker, threads) = (
            self.ctx,
            &self.rules,
            &self.files,
            &self.linker,
            self.threads,
        );
        let (involved, importers, deps) = (&self.involved, &self.importers, &self.deps);
        let (fresh, hit, hit_round1) = (&self.fresh, &self.hit, &self.hit_round1);
        let want = |i: usize, r: usize| self.want(i, r);
        // Files neither importing nor imported are not analyzed again: drop
        // their parses before the contexts that borrow the rest are built.
        for (i, slot) in parsed.iter_mut().enumerate() {
            if !involved.contains(&i) {
                slot.take();
            }
        }
        let needs_exprs = self.p.needs_exprs;
        let depth = ctx.settings.limits.taint_depth;
        if let Ok(mut v) = CROSS_ROUND_WORK.lock() {
            v.clear();
        }
        let budget = PassBudget::start(ctx.settings.limits.cross_file_budget, self.clock);
        let progress = ctx
            .progress
            .as_deref()
            .map(|sink| CrossProgress::new(sink, self.clock, involved.len()));
        let tick = || {
            if let Some(p) = &progress {
                p.tick();
            }
        };
        let deadline = budget.rounds_deadline;
        // The parse of file i, made now when Pass_1 read the file from the cache.
        // The caller holds the file's deadline.
        let parse_of = |i: usize| {
            parsed[i]
                .get_or_init(|| {
                    CROSS_PARSES.fetch_add(1, std::sync::atomic::Ordering::Relaxed);
                    parse(files[i].language, &files[i].input.content).ok()
                })
                .as_ref()
        };
        // The kept walk of file i; `None` when it cannot be parsed or walked.
        let ctxs: Vec<OnceLock<Option<FileCtx>>> =
            (0..files.len()).map(|_| OnceLock::new()).collect();
        let ctx_of = |i: usize| {
            ctxs[i]
                .get_or_init(|| {
                    let fc = FileCtx::new(parse_of(i)?, &files[i].input.content, needs_exprs);
                    fc.complete().then_some(fc)
                })
                .as_ref()
        };
        // Analyzes file i against `exports` and returns one result per rule.
        // `only` limits the rules to those indices (all rules when `None`).
        let run = |fc: &FileCtx,
                   root: tree_sitter::Node,
                   exports: &[Vec<Sums>],
                   i: usize,
                   only: Option<&BTreeSet<usize>>| {
            let mut out = Vec::new();
            for (r, (_, t)) in rules.iter().enumerate() {
                if !want(i, r) || only.is_some_and(|o| !o.contains(&r)) {
                    continue;
                }
                let cross = Cross::new(i, linker, &exports[r]);
                let (o, sums) = t.analyze_cross(fc, root, depth, Some(&cross));
                out.push((r, o, sums, cross.take_reads()));
            }
            out
        };
        let rule_index = self.rule_index();
        // Round-1 results of a cache hit for file i, limited to the analyzed
        // rules. The lookups are not cached. `None` (analyze again) when an
        // analyzed rule is missing: an earlier scan skipped it.
        let restore = |i: usize, cached: &CachedRound1| -> Option<Vec<RuleResult>> {
            let mut out = Vec::new();
            let mut have = BTreeSet::new();
            for (id, sums) in cached {
                let r = *rule_index.get(id.as_str())?;
                have.insert(r);
                if !want(i, r) {
                    continue;
                }
                let outcome = TaintOutcome {
                    hits: Vec::new(),
                    capped: false,
                    timed_out: false,
                };
                out.push((r, outcome, sums.iter().cloned().collect(), ReadSet::new()));
            }
            (0..rules.len())
                .all(|r| !want(i, r) || have.contains(&r))
                .then_some(out)
        };
        // True when file i has a rule to analyze (among `only`, when given).
        let any_wanted = |i: usize, only: Option<&BTreeSet<usize>>| {
            (0..rules.len()).any(|r| want(i, r) && only.is_none_or(|o| o.contains(&r)))
        };
        // Round one: each involved file is walked once and analyzed once per
        // rule against empty exports (its own facts); the walk is kept for the
        // later rounds and the Final_Pass. A cache hit with Round-1 summaries
        // is not parsed or analyzed at all.
        let none: Vec<Vec<Sums>> = vec![vec![Sums::new(); files.len()]; rules.len()];
        let work: Vec<usize> = involved.iter().copied().collect();
        let built = par_map(&work, threads, |i| {
            let got = (|| {
                if let Some(got) = hit_round1[i].as_ref().and_then(|c| restore(i, c)) {
                    return Some((got, true));
                }
                // No rule is analyzed here: nothing to parse or walk.
                if !any_wanted(i, None) {
                    return Some((Vec::new(), false));
                }
                if budget.expired(deadline) {
                    let _ = ctxs[i].set(None);
                    return None;
                }
                let _guard = DeadlineGuard::new(ctx.settings.limits.taint_budget);
                let fc = ctx_of(i)?;
                let first = run(fc, parse_of(i)?.root(), &none, i, None);
                CROSS_ROUND1.fetch_add(1, std::sync::atomic::Ordering::Relaxed);
                Some((first, false))
            })();
            tick();
            got
        });
        let mut round1: Vec<Vec<RuleResult>> = vec![Vec::new(); files.len()];
        let mut have1 = vec![false; files.len()];
        let mut restored = vec![false; files.len()];
        // coarse[i]: rules whose reads are unknown (cache hit): the pair is
        // dirty when any file it links to changed.
        let mut coarse: Vec<BTreeSet<usize>> = vec![BTreeSet::new(); files.len()];
        for (&i, got) in work.iter().zip(built) {
            if let Some((first, from_cache)) = got {
                have1[i] = true;
                if from_cache {
                    restored[i] = true;
                    coarse[i] = first.iter().map(|x| x.0).collect();
                }
                round1[i] = first;
            }
        }
        // Store what Pass_1 and Round 1 learned, before the rounds consume it.
        store_cross(
            ctx,
            self.cache.as_ref(),
            &self.rules_hash,
            files,
            threads,
            |i| {
                let new_round1 = have1[i] && !restored[i] && (fresh[i] || hit[i]);
                if !(fresh[i] || new_round1) {
                    return None;
                }
                let r1 = (new_round1 && round1[i].iter().all(|x| !x.1.timed_out)).then(|| {
                    round1[i]
                        .iter()
                        .map(|(r, _, sums, _)| (rules[*r].0.rule.id.clone(), sums_to_list(sums)))
                        .collect::<CachedRound1>()
                });
                // A cache hit stored again loses its per-function records;
                // the summaries pass computes them on its next scan.
                Some(self.entry_text(i, r1, Vec::new()))
            },
            &self.digests,
        );
        // Later analyses reuse the kept walk, under the file's own deadline.
        let analyze = |exports: &[Vec<Sums>],
                       i: usize,
                       until: Option<std::time::Instant>,
                       only: Option<&BTreeSet<usize>>| {
            if !any_wanted(i, only) {
                return Some(Vec::new());
            }
            if budget.expired(until) {
                return None;
            }
            let _guard = DeadlineGuard::new(ctx.settings.limits.taint_budget);
            let fc = ctx_of(i)?;
            Some(run(fc, parse_of(i)?.root(), exports, i, only))
        };
        // exports[rule][file]: summaries with locations stamped by file index.
        // Each round analyzes, in parallel and against the summaries of the round
        // before, only the `(file, rule)` pairs that read a summary that changed
        // in that round (every pair in round one, which reuses the results
        // above), then merges. A re-analysis starts from fresh state plus these
        // exports, so it computes what a full re-analysis computes. The merge
        // only grows, so the rounds end at a fixpoint or after CROSS_ROUNDS.
        let mut exports: Vec<Vec<Sums>> = none;
        // reads[file][rule]: what the last analysis of the pair looked up; `None`
        // when that analysis timed out, which leaves the pair always dirty.
        let mut reads: Vec<BTreeMap<usize, Option<ReadSet>>> = vec![BTreeMap::new(); files.len()];
        // only[file]: the rules to analyze in the round (`None`: all).
        let mut only: Vec<Option<BTreeSet<usize>>> = vec![None; files.len()];
        let mut work: Vec<usize> = involved.iter().copied().collect();
        for round in 0..CROSS_ROUNDS {
            if work.is_empty() {
                break;
            }
            if let Ok(mut v) = CROSS_ROUND_WORK.lock() {
                v.push(work.len());
            }
            let results = if round == 0 {
                work.iter()
                    .map(|&i| have1[i].then(|| std::mem::take(&mut round1[i])))
                    .collect()
            } else {
                par_map(&work, threads, |i| {
                    let got = analyze(&exports, i, deadline, only[i].as_ref());
                    tick();
                    got
                })
            };
            // changed[rule][file]: keys whose merged summary differs.
            let mut changed: Vec<HashMap<usize, HashSet<SumKey>>> =
                vec![HashMap::new(); rules.len()];
            let mut any_changed = false;
            for (&i, got) in work.iter().zip(results) {
                let idx = u32::try_from(i).unwrap_or(u32::MAX - 1);
                for (r, out, mut sums, read) in got.into_iter().flatten() {
                    if out.timed_out {
                        reads[i].insert(r, None);
                        continue;
                    }
                    reads[i].insert(r, Some(read));
                    if round > 0 {
                        coarse[i].remove(&r);
                    }
                    stamp(&mut sums, idx);
                    let keys = merge_sums(&mut exports[r][i], &sums);
                    any_changed |= !keys.is_empty();
                    if !keys.is_empty() {
                        changed[r].entry(i).or_default().extend(keys);
                    }
                }
            }
            if budget.stopped() || !any_changed {
                break;
            }
            work.clear();
            for &i in involved {
                let dirty: BTreeSet<usize> = reads[i]
                    .iter()
                    .filter(|(r, read)| {
                        reference
                            || read.as_ref().is_none_or(|read| {
                                read.iter().any(|(t, k)| {
                                    changed[**r].get(t).is_some_and(|c| c.contains(k))
                                })
                            })
                            || (coarse[i].contains(*r)
                                && deps[i].iter().any(|t| changed[**r].contains_key(t)))
                    })
                    .map(|(r, _)| *r)
                    .collect();
                if !dirty.is_empty() {
                    work.push(i);
                }
                only[i] = Some(dirty);
            }
        }
        stats.end(Phase::Summaries);
        // Final pass: cross-file flows only, one finding per rule and sink, the
        // shortest path kept (Req 18.8). It gets its own share of the limit, so a
        // pass that ran out in the rounds still reports the flows it can reach.
        let final_deadline = budget.final_deadline();
        let list: Vec<usize> = importers.iter().copied().collect();
        let results = par_map(&list, threads, |i| {
            let got = analyze(&exports, i, final_deadline, None);
            tick();
            got
        });
        if let Some(p) = &progress {
            p.finish();
        }
        let mut best = Best::new();
        // Folded in file order, so the result is the same as a sequential pass.
        for (&i, got) in list.iter().zip(results) {
            for (r, out, _, _) in got.into_iter().flatten() {
                keep_best(&mut best, r, i, out.hits);
            }
        }
        (best, budget.stopped())
    }

    /// Reports the best hits, with the `cross_file_budget` warning (and a
    /// progress note) first when the budget ran out.
    fn emit_best(&self, best: Best, stopped: bool, sink: &mut dyn Sink) {
        let files = &self.files;
        if stopped {
            let total = format_budget(
                self.ctx
                    .settings
                    .limits
                    .cross_file_budget
                    .unwrap_or_default(),
            );
            sink.warning(Warning::new(
                WARN_CROSS_FILE_BUDGET,
                format!(
                    "cross-file taint analysis ran out of its time budget (limits.cross_file_budget = {total}) on {} linked files; some cross-file flows may be missing",
                    self.involved.len()
                ),
            ));
            if let Some(p) = self.ctx.progress.as_deref() {
                p.note(&format!(
                    "code: cross-file budget reached (limits.cross_file_budget = {total}); reporting the flows found so far"
                ));
            }
        }
        let mut found: Vec<_> = best.into_iter().collect();
        found.sort_by_key(|(k, _)| *k);
        for ((r, sf, _, _), (i, h)) in found {
            let (c, _) = self.rules[r];
            let target = &files[sf];
            let src = &target.input.content;
            let Some(m) = taint_matches(src, std::slice::from_ref(&h)).pop() else {
                continue;
            };
            let at = |k: Option<usize>| files[k.unwrap_or(i)].input.meta.path.clone();
            let step = |file, line, step| TraceStep { file, line, step };
            let here = &files[i].input.meta.path;
            let mut trace = vec![step(
                at(h.source_file),
                h.source_line,
                TraceStepKind::Source,
            )];
            trace.extend(
                h.steps
                    .iter()
                    .map(|l| step(here.clone(), *l, TraceStepKind::Propagate)),
            );
            trace.push(step(at(h.sink_file), h.sink_line, TraceStepKind::Sink));
            emit(
                &c.rule,
                target.language.rule_name(),
                &m,
                src,
                &target.input,
                sink,
                trace,
            );
        }
    }

    /// The summaries pass (sast-summaries-once, Req 3): every Call_Graph
    /// node is analyzed in bottom-up order of the SCCs, one level at a time,
    /// the SCCs of a level in parallel.
    ///
    /// Each node computes, once, every value Reference_Mode gives it: cross
    /// round `k` (0 to [`CROSS_ROUNDS`] - 1, and `k` = [`CROSS_ROUNDS`] for
    /// the Final_Pass of an importer) and intra-file round `j` (1 to
    /// `taint_depth.max(1) + 1`). Its value at `(k, j)` reads the same-file
    /// callees at `(k, j - 1)` (nothing at `j` = 1) and the exports of the
    /// other files after round `k - 1` (nothing at `k` = 0), and an export
    /// is the union of a node's values over the rounds so far. These are the
    /// depth limits and the merge of Reference_Mode, so the findings and
    /// traces are the same. An analysis whose inputs equal those of an
    /// earlier one is not run again: a leaf is analyzed once per rule, a
    /// node whose callees settle after a few rounds a few times.
    ///
    /// A cyclic SCC runs its members together, step by step. A file whose
    /// functions are not known is one node analyzed whole with
    /// [`TaintRule::analyze_cross`], once per cross round.
    ///
    /// With the cache on, a node of a Pass_1 cache hit whose inputs digest,
    /// recomputed from its callees' final values in this scan, equals the
    /// stored one takes its whole table and hits from the cache without an
    /// analysis ([`Levels::reuse`], Req 4.2 to 4.5). Levels run bottom-up,
    /// so callees are final when a caller is checked. A changed file has no
    /// records and is analyzed.
    fn levels(
        &self,
        parsed: Vec<OnceLock<Option<ParsedFile>>>,
        graph: &CallGraph,
        stats: &CrossStats,
    ) -> (Best, bool) {
        use std::sync::atomic::{AtomicBool, AtomicUsize, Ordering};
        if let Ok(mut v) = CROSS_ROUND_WORK.lock() {
            v.clear();
        }
        let ctx = self.ctx;
        let n_files = self.files.len();
        let budget = PassBudget::start(ctx.settings.limits.cross_file_budget, self.clock);
        let progress = ctx
            .progress
            .as_deref()
            .map(|sink| CrossProgress::new(sink, self.clock, self.involved.len()));
        let depth = ctx.settings.limits.taint_depth;
        let rounds = schedule_rounds(depth);
        let trees: Vec<Mutex<TreeSlot>> = parsed
            .into_iter()
            .enumerate()
            .map(|(i, slot)| {
                Mutex::new(if !self.involved.contains(&i) {
                    TreeSlot::Done
                } else {
                    match slot.into_inner() {
                        Some(Some(pf)) => TreeSlot::Ready(Arc::new(pf)),
                        Some(None) => TreeSlot::Failed,
                        None => TreeSlot::Unparsed,
                    }
                })
            })
            .collect();
        let remaining: Vec<AtomicUsize> = (0..n_files)
            .map(|f| {
                AtomicUsize::new(if self.involved.contains(&f) {
                    graph.nodes_of(f).len()
                } else {
                    0
                })
            })
            .collect();
        let lv = Levels {
            l: self,
            graph,
            rounds,
            depth,
            done: (0..graph.nodes().len()).map(|_| OnceLock::new()).collect(),
            trees,
            remaining,
            budget,
            progress,
            stats,
            rule_index: self.rule_index(),
            round_work: (0..CROSS_ROUNDS)
                .map(|_| (0..n_files).map(|_| AtomicBool::new(false)).collect())
                .collect(),
            paths: self
                .files
                .iter()
                .map(|f| f.input.meta.path.as_str())
                .collect(),
            vdig: (0..graph.nodes().len()).map(|_| OnceLock::new()).collect(),
        };
        let cond = scc::condense_graph(graph);
        let involved_node = |m: usize| self.involved.contains(&graph.nodes()[m].file);
        for sccs in &cond.by_level {
            if lv.budget.expired(lv.budget.rounds_deadline) {
                break;
            }
            // Cyclic SCCs run as one job each; the other nodes of a level,
            // which do not read each other, run as one job per file, so a
            // file is walked once per level.
            let mut jobs: Vec<Job> = Vec::new();
            let mut by_file: BTreeMap<usize, Vec<usize>> = BTreeMap::new();
            for &c in sccs {
                let members: Vec<usize> = cond.sccs[c]
                    .iter()
                    .copied()
                    .filter(|&m| involved_node(m))
                    .collect();
                if members.is_empty() {
                    continue;
                }
                if cond.cyclic[c] {
                    jobs.push(Job {
                        members,
                        cyclic: true,
                    });
                } else {
                    for m in members {
                        by_file.entry(graph.nodes()[m].file).or_default().push(m);
                    }
                }
            }
            jobs.extend(by_file.into_values().map(|mut members| {
                members.sort_unstable();
                Job {
                    members,
                    cyclic: false,
                }
            }));
            let items: Vec<usize> = (0..jobs.len()).collect();
            par_map(&items, self.threads, |x| lv.run_job(&jobs[x]));
            if lv.budget.stopped() {
                break;
            }
        }
        if let Some(p) = &lv.progress {
            p.finish();
        }
        if let Ok(mut v) = CROSS_ROUND_WORK.lock() {
            v.push(self.involved.len());
            for k in 1..CROSS_ROUNDS {
                v.push(
                    lv.round_work[k]
                        .iter()
                        .filter(|b| b.load(Ordering::Relaxed))
                        .count(),
                );
            }
            while v.last() == Some(&0) {
                v.pop();
            }
        }
        stats.end(Phase::Summaries);
        lv.store();
        let mut best = Best::new();
        // Folded in file order, so the result is the same as a sequential
        // pass. An importer with an unfinished node (the budget ran out)
        // reports nothing, so a partial result is a subset of the full one.
        for &i in &self.importers {
            let Some(tables) = graph
                .nodes_of(i)
                .map(|m| lv.done[m].get())
                .collect::<Option<Vec<_>>>()
            else {
                continue;
            };
            for r in 0..self.rules.len() {
                let hits = fold_hits(
                    tables
                        .iter()
                        .filter_map(|t| t[r].as_ref())
                        .flat_map(|t| t.hits.iter()),
                );
                keep_best(&mut best, r, i, hits);
            }
        }
        (best, lv.budget.stopped())
    }
}

/// No value at a step: before the first analysis, or the analysis ran out of
/// time.
const NO_VALUE: u32 = u32::MAX;

/// The values of one Call_Graph node for one rule at every step `(k, j)` of
/// the Reference_Mode schedule ([`Linked::levels`]), as indices into the
/// distinct values.
struct Table {
    /// Distinct values in the file's own terms ([`LOCAL`](crate::taint::LOCAL)
    /// locations): one summary for a function, every summary of the file
    /// for an opaque file, none for a top level.
    vals: Vec<Arc<Sums>>,
    /// Value of step `(k, j)` at `k * rounds + j - 1`.
    v: Vec<u32>,
    /// Distinct exports, stamped with the file.
    evals: Vec<Arc<Sums>>,
    /// Export after cross round `k`, for `k` in `0..CROSS_ROUNDS`.
    e: Vec<u32>,
    /// Hits of the Final_Pass step, positioned for [`fold_hits`].
    hits: Vec<(usize, TaintHit)>,
    /// Largest height an analysis of the node reported.
    height: u32,
    /// An analysis ran out of time: the table is not cached.
    timed_out: bool,
}

impl Table {
    fn new(steps: usize) -> Self {
        Table {
            vals: Vec::new(),
            v: vec![NO_VALUE; steps],
            evals: Vec::new(),
            e: vec![NO_VALUE; CROSS_ROUNDS],
            hits: Vec::new(),
            height: 1,
            timed_out: false,
        }
    }

    fn at(&self, step: usize) -> Option<&Sums> {
        let i = *self.v.get(step)?;
        self.vals.get(i as usize).map(|s| &**s)
    }

    /// The export after cross round `k`.
    fn export(&self, k: usize) -> Option<&Sums> {
        let i = *self.e.get(k)?;
        self.evals.get(i as usize).map(|s| &**s)
    }

    fn intern(&mut self, s: Sums) -> u32 {
        let i = match self.vals.iter().position(|v| **v == s) {
            Some(i) => i,
            None => {
                self.vals.push(Arc::new(s));
                self.vals.len() - 1
            }
        };
        u32::try_from(i).unwrap_or(NO_VALUE)
    }

    /// Sets the export after cross round `k`: the export before it merged
    /// with the value of the round's last step, stamped with `file`, the way
    /// Reference_Mode merges a file's summaries into its exports.
    fn export_round(&mut self, k: usize, last: usize, file: usize) {
        let prev = if k == 0 { NO_VALUE } else { self.e[k - 1] };
        let Some(x) = self.at(last) else {
            self.e[k] = prev;
            return;
        };
        let mut add = x.clone();
        stamp(&mut add, u32::try_from(file).unwrap_or(u32::MAX - 1));
        let before = self.evals.get(prev as usize);
        let mut next = before.map(|s| (**s).clone()).unwrap_or_default();
        merge_sums(&mut next, &add);
        if before.is_some_and(|b| **b == next) {
            self.e[k] = prev;
            return;
        }
        self.evals.push(Arc::new(next));
        self.e[k] = u32::try_from(self.evals.len() - 1).unwrap_or(NO_VALUE);
    }
}

/// One analysis of a node: its inputs (the value indices of its callees),
/// its value and, for an importer, its hits.
struct Memo {
    key: Vec<u32>,
    val: u32,
    hits: Vec<(usize, TaintHit)>,
}

/// The parse of a file in the summaries pass.
enum TreeSlot {
    /// Not parsed yet (a Pass_1 cache hit).
    Unparsed,
    Ready(Arc<ParsedFile>),
    Failed,
    /// Every node of the file is finished: the tree is dropped.
    Done,
}

/// Nodes analyzed together: a cyclic SCC, or nodes of one file and level.
struct Job {
    /// Ascending.
    members: Vec<usize>,
    cyclic: bool,
}

/// State of [`Linked::levels`] shared by its jobs.
struct Levels<'p> {
    l: &'p Linked<'p>,
    graph: &'p CallGraph,
    /// Intra-file rounds: `taint_depth.max(1) + 1`.
    rounds: usize,
    depth: u32,
    /// Tables of each finished node, per rule (`None`: rule not analyzed).
    done: Vec<OnceLock<Vec<Option<Table>>>>,
    trees: Vec<Mutex<TreeSlot>>,
    /// Unfinished nodes of each file.
    remaining: Vec<std::sync::atomic::AtomicUsize>,
    budget: PassBudget<'p>,
    progress: Option<CrossProgress<'p>>,
    stats: &'p CrossStats<'p>,
    rule_index: HashMap<&'p str, usize>,
    /// round_work[k][file]: the file had an analysis in cross round `k`.
    round_work: Vec<Vec<std::sync::atomic::AtomicBool>>,
    /// Path of each file, for [`encode_fn`].
    paths: Vec<&'p str>,
    /// Value digest of each finished node per rule, set with the cache on:
    /// what the inputs digests of its callers read ([`Levels::dig_of`]).
    vdig: Vec<OnceLock<Vec<Dig>>>,
}

/// The value digest of one node and rule ([`Levels::vdig`]).
#[derive(Debug, Clone)]
enum Dig {
    /// The rule was not analyzed on the node.
    Absent,
    /// An analysis ran out of time: callers are not reused.
    TimedOut,
    /// [`value_digest`] of the node's record.
    Value(String),
}

/// Callee summaries for one analysis step of [`Levels::run_job`]: same-file
/// callees at `(k, j - 1)`, other files' exports after round `k - 1`.
struct Look<'x, 'p> {
    lv: &'x Levels<'p>,
    members: &'x [usize],
    pending: &'x [Vec<Option<Table>>],
    file: usize,
    r: usize,
    k: usize,
    j: usize,
}

impl SummaryLookup for Look<'_, '_> {
    fn local(&self, key: &SumKey) -> Option<(&Summary, u32)> {
        if self.j < 2 {
            return None;
        }
        let d = self.lv.graph.node(self.file, key)?;
        let t = self.lv.table(self.members, self.pending, d, self.r)?;
        // Height 0: the depth limit comes from the steps, not from heights.
        t.at(self.lv.step(self.k, self.j - 1))?
            .get(key)
            .map(|s| (s, 0))
    }

    fn targets(&self, raw: Option<&str>, path: &str) -> Vec<(usize, String)> {
        self.lv.l.linker.targets(self.file, raw, path)
    }

    fn external(&self, file: usize, key: &SumKey) -> Option<(&Summary, u32)> {
        if self.k == 0 {
            return None;
        }
        let g = self.lv.graph;
        let d = if g.is_opaque(file) {
            g.nodes_of(file).start
        } else {
            g.node(file, key)?
        };
        let t = self.lv.table(self.members, self.pending, d, self.r)?;
        t.export(self.k - 1)?.get(key).map(|s| (s, 0))
    }
}

impl<'p> Levels<'p> {
    fn step(&self, k: usize, j: usize) -> usize {
        k * self.rounds + j - 1
    }

    fn steps(&self) -> usize {
        (CROSS_ROUNDS + 1) * self.rounds
    }

    fn file_of(&self, m: usize) -> usize {
        self.graph.nodes()[m].file
    }

    /// The table of node `d` for rule `r`: from the job (`members`,
    /// `pending`) or from a finished node.
    fn table<'x>(
        &'x self,
        members: &[usize],
        pending: &'x [Vec<Option<Table>>],
        d: usize,
        r: usize,
    ) -> Option<&'x Table> {
        if let Ok(pos) = members.binary_search(&d) {
            return pending[pos][r].as_ref();
        }
        let got = self.done[d].get();
        // Every node an analysis reads is a callee, finished in a lower
        // level.
        debug_assert!(got.is_some(), "node {d} read before it finished");
        got?[r].as_ref()
    }

    /// The parse of file `f`, made on first need.
    fn tree(&self, f: usize) -> Option<Arc<ParsedFile>> {
        let mut slot = self.trees[f].lock().unwrap_or_else(|p| p.into_inner());
        if matches!(*slot, TreeSlot::Unparsed) {
            CROSS_PARSES.fetch_add(1, std::sync::atomic::Ordering::Relaxed);
            let file = &self.l.files[f];
            *slot = match parse(file.language, &file.input.content) {
                Ok(p) => TreeSlot::Ready(Arc::new(p)),
                Err(_) => TreeSlot::Failed,
            };
        }
        match &*slot {
            TreeSlot::Ready(t) => Some(t.clone()),
            _ => None,
        }
    }

    /// Cached Round-1 summaries of cache hit `f`, per rule, when every
    /// analyzed rule has them.
    fn restore(&self, f: usize) -> Option<Vec<Option<Sums>>> {
        let cached = self.l.hit_round1[f].as_ref()?;
        let nr = self.l.rules.len();
        let mut out = vec![None; nr];
        for (id, sums) in cached {
            let r = *self.rule_index.get(id.as_str())?;
            if self.l.want(f, r) {
                out[r] = Some(sums.iter().cloned().collect());
            }
        }
        (0..nr)
            .all(|r| !self.l.want(f, r) || out[r].is_some())
            .then_some(out)
    }

    /// The Round-1 summaries (cross round 0) of file `f` for the cache;
    /// `None` when a node did not finish or has no value.
    fn round1_of(&self, f: usize) -> Option<CachedRound1> {
        let last = self.step(0, self.rounds);
        let mut out = CachedRound1::new();
        for (r, (c, _)) in self.l.rules.iter().enumerate() {
            if !self.l.want(f, r) {
                continue;
            }
            let mut sums = Sums::new();
            for m in self.graph.nodes_of(f) {
                let t = self.done[m].get()?[r].as_ref()?;
                if self.graph.nodes()[m].key.is_none() && !self.graph.is_opaque(f) {
                    continue;
                }
                sums.extend(t.at(last)?.iter().map(|(k, s)| (k.clone(), s.clone())));
            }
            out.push((c.rule.id.clone(), sums_to_list(&sums)));
        }
        Some(out)
    }

    /// Fills cross round 0 of the members of a job from the cached records
    /// of their file (a cache hit). Round 0 reads no other file's export,
    /// so its values depend only on the file and the rules, which the
    /// Cache_Key covers, as the Round-1 summaries of Reference_Mode do.
    /// `out[pos][r]`: the member's round 0 for rule `r` came from the cache.
    fn restore_round0(
        &self,
        members: &[usize],
        pending: &mut [Vec<Option<Table>>],
        reused: &[Vec<Option<String>>],
    ) -> Vec<Vec<bool>> {
        let l = self.l;
        let mut out = vec![vec![false; l.rules.len()]; members.len()];
        for (pos, &m) in members.iter().enumerate() {
            let f = self.file_of(m);
            if self.graph.is_opaque(f) || l.hit_fns[f].is_empty() {
                continue;
            }
            let key = &self.graph.nodes()[m].key;
            for (r, (c, _)) in l.rules.iter().enumerate() {
                if reused[pos][r].is_some() {
                    continue;
                }
                let Some(t) = pending[pos][r].as_mut() else {
                    continue;
                };
                let Some(rec) = l.hit_fns[f]
                    .get(c.rule.id.as_str())
                    .and_then(|by_key| by_key.get(key))
                else {
                    continue;
                };
                for j in 1..=self.rounds {
                    let s = self.step(0, j);
                    let ix = rec.steps[s];
                    t.v[s] = match rec.vals.get(ix as usize) {
                        Some(v) if ix != NO_VALUE => t.intern(v.clone()),
                        _ => NO_VALUE,
                    };
                }
                out[pos][r] = true;
            }
        }
        out
    }

    /// Digest of what node `m` reads for one rule, besides its own file
    /// (which the Cache_Key covers): the importer flag (an importer has a
    /// Final_Pass) and its resolved callees, each keyed by its
    /// `(path, SumKey)`, whether it is read as a same-file summary, and the
    /// value digest `dig` gives (`-` without a value). The callee list is
    /// the link targets of the node's calls, so a link change (a file or a
    /// definition added or removed elsewhere) changes the digest. `None`
    /// when `dig` gives `None` for a callee.
    fn inputs_digest(&self, m: usize, dig: impl Fn(usize) -> Option<String>) -> Option<String> {
        let g = self.graph;
        let f = self.file_of(m);
        let mut items: Vec<(&str, &Option<SumKey>, bool, String)> = g
            .callees(m)
            .iter()
            .map(|&d| {
                let df = self.file_of(d);
                Some((
                    self.paths[df],
                    &g.nodes()[d].key,
                    !g.is_opaque(f) && df == f,
                    dig(d)?,
                ))
            })
            .collect::<Option<_>>()?;
        items.sort();
        let importer = self.l.importers.contains(&f);
        let text = serde_json::to_string(&(importer, &items)).unwrap_or_default();
        Some(content_digest(text.as_bytes()))
    }

    /// The value digest of finished node `d` for rule `r` that callers read
    /// (`-`: not analyzed). `None` when it is unknown: the node is not
    /// finished or timed out.
    fn dig_of(&self, d: usize, r: usize) -> Option<String> {
        match self.vdig.get(d)?.get()?.get(r)? {
            Dig::Absent => Some("-".to_owned()),
            Dig::TimedOut => None,
            Dig::Value(s) => Some(s.clone()),
        }
    }

    /// Fills, from the records of cache-hit files, the whole tables (every
    /// step and the Final_Pass hits) of the members whose inputs digest in
    /// this scan equals the stored one, without an analysis (Req 4.2, 4.5).
    /// Callees outside the job are finished, so their value digests are
    /// final. A callee inside the job (a cyclic SCC) counts with its stored
    /// value only when it is reused too, so the members of a cycle are
    /// reused together or analyzed. Returns, per member and rule, the
    /// stored value digest of a reused table.
    fn reuse(
        &self,
        members: &[usize],
        pending: &mut [Vec<Option<Table>>],
    ) -> Vec<Vec<Option<String>>> {
        let l = self.l;
        let nr = l.rules.len();
        let mut out = vec![vec![None; nr]; members.len()];
        if l.cache.is_none() {
            return out;
        }
        let recs: Vec<Vec<Option<&FnCache>>> = members
            .iter()
            .enumerate()
            .map(|(pos, &m)| {
                let f = self.file_of(m);
                let key = &self.graph.nodes()[m].key;
                let importer = l.importers.contains(&f);
                (0..nr)
                    .map(|r| {
                        if !l.hit[f] || pending[pos][r].is_none() {
                            return None;
                        }
                        l.hit_fns[f]
                            .get(l.rules[r].0.rule.id.as_str())?
                            .get(key)
                            .filter(|c| c.importer == importer)
                    })
                    .collect()
            })
            .collect();
        for r in 0..nr {
            let mut ok: Vec<bool> = recs.iter().map(|v| v[r].is_some()).collect();
            // Dropping a member can invalidate members that read it.
            loop {
                let mut changed = false;
                for pos in 0..members.len() {
                    let Some(rec) = recs[pos][r].filter(|_| ok[pos]) else {
                        continue;
                    };
                    let dig = |d: usize| match members.binary_search(&d) {
                        Ok(q) if ok[q] => recs[q][r].map(|c| c.value.clone()),
                        Ok(q) if pending[q][r].is_none() => Some("-".to_owned()),
                        Ok(_) => None,
                        Err(_) => self.dig_of(d, r),
                    };
                    if self.inputs_digest(members[pos], dig).as_deref() != Some(&rec.inputs) {
                        ok[pos] = false;
                        changed = true;
                    }
                }
                if !changed {
                    break;
                }
            }
            for pos in 0..members.len() {
                let (Some(rec), true) = (recs[pos][r], ok[pos]) else {
                    continue;
                };
                let Some(t) = pending[pos][r].as_mut() else {
                    continue;
                };
                t.vals = rec.vals.iter().cloned().map(Arc::new).collect();
                t.v = rec.steps.clone();
                t.hits = rec.hits.clone();
                t.height = rec.height;
                out[pos][r] = Some(rec.value.clone());
                self.stats
                    .cache_reused
                    .fetch_add(1, std::sync::atomic::Ordering::Relaxed);
            }
        }
        out
    }

    /// Writes the cross entries of this scan for the next one (Req 4.1):
    /// each file's defs, calls and outline, its Round-1 summaries (cross
    /// round 0) when every node finished, and one [`CachedFn`] per finished
    /// node and analyzed rule that did not time out. A cache hit is written
    /// again only when every node finished and the text changed.
    fn store(&self) {
        let l = self.l;
        if l.cache.is_none() {
            return;
        }
        let g = self.graph;
        let paths: Vec<&str> = l.files.iter().map(|f| f.input.meta.path.as_str()).collect();
        let all: Vec<usize> = (0..l.files.len()).collect();
        // Records of every node per rule, before their inputs digest.
        let per_file: Vec<Vec<Vec<Option<CachedFn>>>> = par_map(&all, l.threads, |f| {
            if !l.involved.contains(&f) || l.digests[f].is_none() {
                return Vec::new();
            }
            let importer = l.importers.contains(&f);
            g.nodes_of(f)
                .map(|m| {
                    let Some(tables) = self.done[m].get() else {
                        return Vec::new();
                    };
                    tables
                        .iter()
                        .zip(&l.rules)
                        .map(|(t, (c, _))| {
                            let t = t.as_ref().filter(|t| !t.timed_out)?;
                            let key = g.nodes()[m].key.clone();
                            encode_fn(&c.rule.id, key, t, &paths, importer)
                        })
                        .collect()
                })
                .collect()
        });
        // Per node, per rule.
        let mut records: Vec<Vec<Option<CachedFn>>> = Vec::with_capacity(g.nodes().len());
        for (f, nodes) in per_file.into_iter().enumerate() {
            let n = g.nodes_of(f).len();
            let mut nodes = nodes.into_iter();
            for _ in 0..n {
                records.push(nodes.next().unwrap_or_default());
            }
        }
        store_cross(
            l.ctx,
            l.cache.as_ref(),
            &l.rules_hash,
            &l.files,
            l.threads,
            |f| {
                let involved = l.involved.contains(&f);
                let complete = involved && g.nodes_of(f).all(|m| self.done[m].get().is_some());
                if !(l.fresh[f] || (l.hit[f] && complete)) {
                    return None;
                }
                let mut fns = Vec::new();
                for m in g.nodes_of(f) {
                    for (r, c) in records[m].iter().enumerate() {
                        if let Some(c) = c {
                            let mut c = c.clone();
                            // The value digests of this scan, the ones the
                            // next scan's [`Levels::reuse`] compares with.
                            c.inputs = self
                                .inputs_digest(m, |d| {
                                    Some(self.dig_of(d, r).unwrap_or_else(|| "-".to_owned()))
                                })
                                .unwrap_or_default();
                            fns.push(c);
                        }
                    }
                }
                let r1 = involved.then(|| self.round1_of(f)).flatten();
                let text = l.entry_text(f, r1, fns);
                let same = l.loaded[f].as_deref() == Some(content_digest(text.as_bytes()).as_str());
                (!(l.hit[f] && same)).then_some(text)
            },
            &l.digests,
        );
    }

    /// The value indices an analysis of a node with callees `deps` reads at
    /// step `(k, j)`: same-file callees at `(k, j - 1)`, others' exports
    /// after round `k - 1`.
    fn input_key(
        &self,
        members: &[usize],
        pending: &[Vec<Option<Table>>],
        deps: &[(usize, bool)],
        r: usize,
        k: usize,
        j: usize,
    ) -> Vec<u32> {
        deps.iter()
            .map(|&(d, local)| {
                let Some(t) = self.table(members, pending, d, r) else {
                    return NO_VALUE;
                };
                if local {
                    if j > 1 {
                        t.v[self.step(k, j - 1)]
                    } else {
                        NO_VALUE
                    }
                } else if k > 0 {
                    t.e[k - 1]
                } else {
                    NO_VALUE
                }
            })
            .collect()
    }

    /// Counts an analysis of `n` nodes of file `f` in cross round `k`.
    fn count(&self, k: usize, f: usize, n: usize) {
        use std::sync::atomic::Ordering;
        self.stats.analyses.fetch_add(n, Ordering::Relaxed);
        if k == 0 {
            if !self.round_work[0][f].swap(true, Ordering::Relaxed) {
                CROSS_ROUND1.fetch_add(1, Ordering::Relaxed);
            }
        } else if k < CROSS_ROUNDS {
            self.round_work[k][f].store(true, Ordering::Relaxed);
        }
    }

    /// Opaque file `f` analyzed whole in cross round `k` against the
    /// exports of its callees after round `k - 1`: its summaries (`None` on
    /// timeout) and hits.
    #[allow(clippy::too_many_arguments)]
    fn analyze_opaque(
        &self,
        fc: &FileCtx,
        root: tree_sitter::Node,
        members: &[usize],
        pending: &[Vec<Option<Table>>],
        deps: &[(usize, bool)],
        f: usize,
        r: usize,
        k: usize,
    ) -> (Option<Sums>, Vec<(usize, TaintHit)>) {
        let mut view: HashMap<usize, Sums> = HashMap::new();
        if k > 0 {
            for &(d, _) in deps {
                if let Some(ex) = self
                    .table(members, pending, d, r)
                    .and_then(|t| t.export(k - 1))
                {
                    view.entry(self.file_of(d))
                        .or_default()
                        .extend(ex.iter().map(|(a, b)| (a.clone(), b.clone())));
                }
            }
        }
        let cross = Cross::new(f, &self.l.linker, &view);
        let (o, sums) = self.l.rules[r]
            .1
            .analyze_cross(fc, root, self.depth, Some(&cross));
        let hits = o.hits.into_iter().map(|h| (0, h)).collect();
        ((!o.timed_out).then_some(sums), hits)
    }

    /// Runs the members of `job` through every step and stores their
    /// tables. False when the budget ran out inside a cyclic SCC (nothing is
    /// stored then).
    fn run_job(&self, job: &Job) -> bool {
        use std::sync::atomic::Ordering;
        let l = self.l;
        let g = self.graph;
        let members = &job.members[..];
        let nr = l.rules.len();
        let mut files: Vec<usize> = members.iter().map(|&m| self.file_of(m)).collect();
        files.sort_unstable();
        files.dedup();
        // Positions in `members` of the nodes of each file of `files`.
        let mut of_file: Vec<Vec<usize>> = vec![Vec::new(); files.len()];
        for (pos, &m) in members.iter().enumerate() {
            if let Ok(fi) = files.binary_search(&self.file_of(m)) {
                of_file[fi].push(pos);
            }
        }
        let steps = self.steps();
        let mut pending: Vec<Vec<Option<Table>>> = members
            .iter()
            .map(|&m| {
                let f = self.file_of(m);
                (0..nr)
                    .map(|r| l.want(f, r).then(|| Table::new(steps)))
                    .collect()
            })
            .collect();
        // Callees of each member, flagged when read as same-file summaries.
        let deps: Vec<Vec<(usize, bool)>> = members
            .iter()
            .map(|&m| {
                let f = self.file_of(m);
                let opaque = g.is_opaque(f);
                g.callees(m)
                    .iter()
                    .map(|&d| (d, !opaque && self.file_of(d) == f))
                    .collect()
            })
            .collect();
        let reused = self.reuse(members, &mut pending);
        // work[fi]: a member of file `files[fi]` has a table left to compute.
        let work: Vec<bool> = of_file
            .iter()
            .map(|ps| {
                ps.iter().any(|&pos| {
                    (0..nr).any(|r| pending[pos][r].is_some() && reused[pos][r].is_none())
                })
            })
            .collect();
        // A file whose tables all come from the cache is not parsed.
        let held: Vec<Option<Arc<ParsedFile>>> = {
            let _guard = DeadlineGuard::new(l.ctx.settings.limits.taint_budget);
            files
                .iter()
                .zip(&work)
                .map(|(&f, &w)| if w { self.tree(f) } else { None })
                .collect()
        };
        let walks: Vec<Option<FileCtx>> = files
            .iter()
            .zip(&held)
            .map(|(&f, t)| {
                let fc = FileCtx::new(t.as_deref()?, &l.files[f].input.content, l.p.needs_exprs);
                fc.complete().then_some(fc)
            })
            .collect();
        let restored: Vec<Option<Vec<Option<Sums>>>> = files
            .iter()
            .map(|&f| {
                if g.is_opaque(f) {
                    self.restore(f)
                } else {
                    None
                }
            })
            .collect();
        for (&f, &w) in files.iter().zip(&work) {
            if g.is_opaque(f) && w {
                self.stats.fallback_files.fetch_add(1, Ordering::Relaxed);
            }
        }
        if job.cyclic && work.iter().any(|&w| w) {
            self.stats.scc_fixpoints.fetch_add(1, Ordering::Relaxed);
        }
        let mut memo: Vec<Vec<Vec<Memo>>> = members
            .iter()
            .map(|_| (0..nr).map(|_| Vec::new()).collect())
            .collect();
        let last_j = self.rounds;
        let cached0 = self.restore_round0(members, &mut pending, &reused);
        for k in 0..=CROSS_ROUNDS {
            if job.cyclic && k > 0 && self.budget.expired(self.budget.rounds_deadline) {
                return false;
            }
            // Each cross round has the file deadline, as a Round of
            // Reference_Mode does.
            let _guard = DeadlineGuard::new(l.ctx.settings.limits.taint_budget);
            for j in 1..=last_j {
                let s = self.step(k, j);
                let final_step = k == CROSS_ROUNDS && j == last_j;
                for r in 0..nr {
                    for (fi, &f) in files.iter().enumerate() {
                        let importer = l.importers.contains(&f);
                        // The Final_Pass runs on importers only.
                        if k == CROSS_ROUNDS && !importer {
                            continue;
                        }
                        let opaque = g.is_opaque(f);
                        let mut batch: Vec<(usize, Vec<u32>)> = Vec::new();
                        for &pos in &of_file[fi] {
                            if pending[pos][r].is_none()
                                || reused[pos][r].is_some()
                                || (k == 0 && cached0[pos][r])
                            {
                                continue;
                            }
                            // An opaque file has one value per cross round.
                            if opaque && j > 1 {
                                continue;
                            }
                            let key = self.input_key(members, &pending, &deps[pos], r, k, j);
                            let reuse = memo[pos][r].iter().find(|e| e.key == key);
                            let got = match reuse {
                                Some(e) => Some((e.val, e.hits.clone())),
                                None if opaque && k == 0 => restored[fi]
                                    .as_ref()
                                    .and_then(|v| v[r].clone())
                                    .map(|sums| {
                                        let t = pending[pos][r].as_mut().expect("wanted");
                                        (t.intern(sums), Vec::new())
                                    }),
                                None => None,
                            };
                            let (val, hits) = match got {
                                Some(v) => v,
                                None if opaque => {
                                    let (Some(fc), Some(tree)) =
                                        (walks[fi].as_ref(), held[fi].as_ref())
                                    else {
                                        continue;
                                    };
                                    self.count(k, f, 1);
                                    let (sums, hits) = self.analyze_opaque(
                                        fc,
                                        tree.root(),
                                        members,
                                        &pending,
                                        &deps[pos],
                                        f,
                                        r,
                                        k,
                                    );
                                    let hits = if importer { hits } else { Vec::new() };
                                    let t = pending[pos][r].as_mut().expect("wanted");
                                    t.timed_out |= sums.is_none();
                                    let val = sums.map_or(NO_VALUE, |s| t.intern(s));
                                    if val != NO_VALUE {
                                        memo[pos][r].push(Memo {
                                            key,
                                            val,
                                            hits: hits.clone(),
                                        });
                                    }
                                    (val, hits)
                                }
                                None => {
                                    batch.push((pos, key));
                                    continue;
                                }
                            };
                            let t = pending[pos][r].as_mut().expect("wanted");
                            if opaque {
                                for jj in 1..=last_j {
                                    t.v[self.step(k, jj)] = val;
                                }
                                if k == CROSS_ROUNDS {
                                    t.hits = hits;
                                }
                            } else {
                                t.v[s] = val;
                                if final_step {
                                    t.hits = hits;
                                }
                            }
                        }
                        if batch.is_empty() {
                            continue;
                        }
                        let (Some(fc), Some(tree)) = (walks[fi].as_ref(), held[fi].as_ref()) else {
                            continue;
                        };
                        let keys: Vec<Option<SumKey>> = batch
                            .iter()
                            .map(|(pos, _)| g.nodes()[members[*pos]].key.clone())
                            .collect();
                        self.count(k, f, batch.len());
                        let out = {
                            let look = Look {
                                lv: self,
                                members,
                                pending: &pending,
                                file: f,
                                r,
                                k,
                                j,
                            };
                            l.rules[r].1.analyze_functions(
                                fc,
                                tree.root(),
                                &keys,
                                &look,
                                self.depth,
                            )
                        };
                        let mut by_key: HashMap<Option<SumKey>, FnResult> =
                            out.fns.into_iter().map(|x| (x.key.clone(), x)).collect();
                        for ((pos, key), node_key) in batch.into_iter().zip(keys) {
                            let t = pending[pos][r].as_mut().expect("wanted");
                            t.timed_out |= out.timed_out;
                            let (val, hits) = match by_key.remove(&node_key) {
                                Some(x) => {
                                    t.height = t.height.max(x.height);
                                    let val = match (x.key, x.summary) {
                                        (Some(name), Some(sum)) => {
                                            t.intern(HashMap::from([(name, sum)]))
                                        }
                                        _ => NO_VALUE,
                                    };
                                    (val, if importer { x.hits } else { Vec::new() })
                                }
                                None => (NO_VALUE, Vec::new()),
                            };
                            t.v[s] = val;
                            if final_step {
                                t.hits = hits.clone();
                            }
                            // A timed-out analysis is not reused.
                            if !out.timed_out {
                                memo[pos][r].push(Memo { key, val, hits });
                            }
                        }
                    }
                }
            }
            if k < CROSS_ROUNDS {
                let last = self.step(k, last_j);
                for (pos, &m) in members.iter().enumerate() {
                    let f = self.file_of(m);
                    for t in pending[pos].iter_mut().flatten() {
                        t.export_round(k, last, f);
                    }
                }
            }
        }
        drop(walks);
        drop(held);
        for (pos, &m) in members.iter().enumerate() {
            if l.cache.is_some() {
                let key = &g.nodes()[m].key;
                let digs = (0..nr)
                    .map(|r| match (&pending[pos][r], &reused[pos][r]) {
                        (None, _) => Dig::Absent,
                        (Some(_), Some(v)) => Dig::Value(v.clone()),
                        (Some(t), None) if t.timed_out => Dig::TimedOut,
                        (Some(t), None) => {
                            encode_fn(&l.rules[r].0.rule.id, key.clone(), t, &self.paths, false)
                                .map_or(Dig::TimedOut, |c| Dig::Value(value_digest(&c)))
                        }
                    })
                    .collect();
                let _ = self.vdig[m].set(digs);
            }
            let _ = self.done[m].set(std::mem::take(&mut pending[pos]));
        }
        for (&f, nodes) in files.iter().zip(&of_file) {
            let n = nodes.len();
            if self.remaining[f].fetch_sub(n, Ordering::Relaxed) == n {
                *self.trees[f].lock().unwrap_or_else(|p| p.into_inner()) = TreeSlot::Done;
                if let Some(p) = &self.progress {
                    p.tick();
                }
            }
        }
        true
    }
}

/// Writes the cross entry texts `entry` gives ([`encode_entry`]) under each
/// file's key. Without a cache nothing is written. A write error does not
/// change the scan.
fn store_cross(
    ctx: &ScanContext,
    cache: Option<&FileCache<'_>>,
    rules_hash: &str,
    files: &[CrossFile],
    threads: usize,
    entry: impl Fn(usize) -> Option<String> + Sync,
    digests: &[Option<String>],
) {
    let Some(cache) = cache else {
        return;
    };
    let list: Vec<usize> = (0..files.len()).collect();
    par_map(&list, threads, |i| {
        let Some(d) = digests[i].as_deref() else {
            return;
        };
        let Some(text) = entry(i) else {
            return;
        };
        cache.put_cross(
            &files[i].input.meta.path,
            &cross_key(ctx, d, rules_hash),
            &text,
        );
    });
}
/// Directory names whose files are left out of the cross-file pass.
const CROSS_NOISE_DIRS: &[&str] = &[
    "test",
    "tests",
    "spec",
    "specs",
    "__tests__",
    "__mocks__",
    "__fixtures__",
    "__snapshots__",
    "fixture",
    "fixtures",
    "mock",
    "mocks",
    "snapshot",
    "snapshots",
    "testdata",
    "e2e",
    "vendor",
    "third_party",
    "node_modules",
    "dist",
    "build",
];

/// True for a test, fixture, mock or vendored file (path relative to the
/// Target, `/` separators): such files are not linked across files.
fn cross_file_noise(path: &str) -> bool {
    let (dirs, name) = path.rsplit_once('/').unwrap_or(("", path));
    if dirs.split('/').any(|d| CROSS_NOISE_DIRS.contains(&d)) {
        return true;
    }
    [
        ".test.",
        ".spec.",
        ".stories.",
        ".story.",
        ".min.",
        "_test.",
        "_spec.",
    ]
    .iter()
    .any(|m| name.contains(m))
}

/// Worker threads of the cross-file pass: every available core.
fn cross_threads() -> usize {
    std::thread::available_parallelism().map_or(1, |n| n.get())
}

/// Applies `f` to every item on `threads` scoped threads and returns the
/// results in item order. Items are handed out one at a time, so a slow file
/// does not hold up a whole chunk.
fn par_map<T: Send>(items: &[usize], threads: usize, f: impl Fn(usize) -> T + Sync) -> Vec<T> {
    use std::sync::atomic::{AtomicUsize, Ordering};
    if threads <= 1 || items.len() <= 1 {
        return items.iter().map(|i| f(*i)).collect();
    }
    let next = AtomicUsize::new(0);
    let slots: Vec<Mutex<Option<T>>> = items.iter().map(|_| Mutex::new(None)).collect();
    std::thread::scope(|scope| {
        for _ in 0..threads.min(items.len()) {
            scope.spawn(|| {
                loop {
                    let k = next.fetch_add(1, Ordering::Relaxed);
                    let Some(&i) = items.get(k) else { break };
                    let v = f(i);
                    if let Ok(mut slot) = slots[k].lock() {
                        *slot = Some(v);
                    }
                }
            });
        }
    });
    slots
        .into_iter()
        .map(|m| {
            m.into_inner()
                .unwrap_or_else(std::sync::PoisonError::into_inner)
                .expect("every item is processed")
        })
        .collect()
}

#[cfg(test)]
mod cross_pass_tests {
    use super::*;

    #[test]
    fn default_thread_count_is_available_parallelism() {
        let expected = std::thread::available_parallelism().map_or(1, |n| n.get());
        assert_eq!(cross_threads(), expected);
        assert!(cross_threads() >= 1);
    }

    #[test]
    fn noise_paths_are_left_out() {
        for p in [
            "packages/core/test/a.ts",
            "src/__tests__/x.js",
            "a/b.test.ts",
            "a/b.spec.js",
            "vendor/lib/x.go",
            "pkg/x_test.go",
            "app/fixtures/v.py",
            "a/spec/x.rb",
            "a/mocks/m.ts",
            "a/snapshots/s.js",
            "web/dist/app.js",
            "web/app.min.js",
            "ui/Button.stories.tsx",
            "a/b_spec.rb",
        ] {
            assert!(cross_file_noise(p), "{p}");
        }
        for p in [
            "src/a.ts",
            "app/views.py",
            "cmd/main.go",
            "src/testing/util.ts",
            "latest/a.js",
        ] {
            assert!(!cross_file_noise(p), "{p}");
        }
    }

    #[test]
    fn par_map_keeps_item_order() {
        let items: Vec<usize> = (0..200).collect();
        assert_eq!(
            par_map(&items, 8, |i| i * 2),
            items.iter().map(|i| i * 2).collect::<Vec<_>>()
        );
        assert_eq!(par_map(&items, 1, |i| i + 1)[199], 200);
    }

    #[derive(Clone, Default)]
    struct Buf(Arc<Mutex<Vec<u8>>>);
    impl std::io::Write for Buf {
        fn write(&mut self, b: &[u8]) -> std::io::Result<usize> {
            self.0.lock().unwrap().extend_from_slice(b);
            Ok(b.len())
        }
        fn flush(&mut self) -> std::io::Result<()> {
            Ok(())
        }
    }

    /// The `warning` messages and percents written, in order.
    fn written(b: &Buf) -> (Vec<String>, Vec<u64>) {
        let raw = String::from_utf8(b.0.lock().unwrap().clone()).unwrap();
        let (mut msgs, mut pcts) = (Vec::new(), Vec::new());
        for l in raw.lines() {
            let v: serde_json::Value = serde_json::from_str(l).unwrap();
            if let Some(m) = v["event"]["message"].as_str() {
                msgs.push(m.to_owned());
            }
            if let Some(p) = v["percent"].as_u64() {
                pcts.push(p);
            }
        }
        (msgs, pcts)
    }

    #[test]
    fn cross_stats_time_phases_on_the_clock_and_send_two_notes() {
        use bellu_scan_core::progress::ProgressSink;
        use std::time::Duration;
        let now = Arc::new(Mutex::new(std::time::Instant::now()));
        let t0 = *now.lock().unwrap();
        let c = now.clone();
        let clock = move || *c.lock().unwrap();
        let stats = CrossStats::start(&clock);
        *now.lock().unwrap() = t0 + Duration::from_millis(1500);
        stats.end(Phase::Pass1);
        *now.lock().unwrap() = t0 + Duration::from_millis(1510);
        stats.end(Phase::Graph);
        stats.end(Phase::Summaries);
        *now.lock().unwrap() = t0 + Duration::from_secs(4);
        stats.end(Phase::FinalPass);
        stats
            .analyses
            .fetch_add(3, std::sync::atomic::Ordering::Relaxed);
        let buf = Buf::default();
        let sink = ProgressSink::new(Box::new(buf.clone()));
        stats.report(Some(&sink));
        let (msgs, _) = written(&buf);
        assert_eq!(
            msgs,
            [
                "code: cross-file timings: pass1 1.500s, graph 0.010s, summaries 0.000s, final_pass 2.490s",
                "code: cross-file counters: functions 0, analyses 3, scc_fixpoints 0, prefilter_skips 0, cache_reused 0, fallback_files 0",
            ]
        );
        let s = stats.snapshot();
        assert_eq!(s.pass1, Duration::from_millis(1500));
        assert_eq!(s.final_pass, Duration::from_millis(2490));
        assert_eq!(s.analyses, 3);
    }

    #[test]
    fn linked_message_format_caps_done() {
        assert_eq!(linked_message(3, 10), "code: linked 3 of 10 files");
        assert_eq!(linked_message(14, 10), "code: linked 10 of 10 files");
    }

    #[test]
    fn cross_progress_is_rate_limited_and_final_event_always_sent() {
        use bellu_scan_core::progress::ProgressSink;
        let buf = Buf::default();
        let sink = ProgressSink::new(Box::new(buf.clone()));
        sink.set_engine_total(2);
        let now = Arc::new(Mutex::new(std::time::Instant::now()));
        let t0 = *now.lock().unwrap();
        let c = now.clone();
        let clock = move || *c.lock().unwrap();
        let p = CrossProgress::new(&sink, &clock, 4);
        p.tick(); // sent
        p.tick(); // same instant: held back
        *now.lock().unwrap() = t0 + std::time::Duration::from_millis(249);
        p.tick(); // still inside the interval
        *now.lock().unwrap() = t0 + std::time::Duration::from_millis(250);
        p.tick(); // sent
        p.finish(); // sent even inside the interval
        let (msgs, pcts) = written(&buf);
        assert_eq!(
            msgs,
            [
                "code: linked 1 of 4 files",
                "code: linked 4 of 4 files",
                "code: linked 4 of 4 files"
            ]
        );
        assert!(pcts.windows(2).all(|w| w[0] <= w[1]));
        assert!(pcts.iter().all(|&p| p < 100), "{pcts:?}");
    }
}

#[cfg(test)]
mod cross_entry_tests {
    use super::*;
    use crate::taint::LOCAL;

    /// A summary with a sink in file `sink` and a returned source of file
    /// `src` (`LOCAL` for the analyzed file).
    fn summary(sink: u32, src: u32) -> Summary {
        serde_json::from_value(serde_json::json!({
            "params": ["x"],
            "to_return": [0],
            "to_sink": [[0, { "start": 1, "end": 4, "line": 2, "end_line": 2, "file": sink }]],
            "source_return": [{ "origin": { "Source": 3 }, "steps": [4], "src_file": src }],
        }))
        .unwrap()
    }

    fn key() -> SumKey {
        ("g".to_owned(), 1)
    }

    fn check<'a>(steps: usize, paths: &[(&'a str, usize)]) -> EntryCheck<'a> {
        EntryCheck {
            steps,
            rules: HashSet::from(["r1"]),
            paths: paths.iter().copied().collect(),
        }
    }

    /// A table of 4 steps: no value, then `summary(2, LOCAL)`, then
    /// `summary(2, 1)`; one hit with its source in file 1.
    fn table() -> Table {
        let mut t = Table::new(4);
        let a = t.intern(HashMap::from([(key(), summary(2, LOCAL))]));
        let b = t.intern(HashMap::from([(key(), summary(2, 1))]));
        t.v = vec![NO_VALUE, a, b, b];
        t.height = 2;
        t.hits.push((
            3,
            TaintHit {
                start: 1,
                end: 4,
                sink_line: 2,
                sink_end_line: 2,
                source_line: 7,
                sink_file: None,
                source_file: Some(1),
                steps: vec![5],
            },
        ));
        t
    }

    fn outline() -> Outline {
        let mut o = Outline::default();
        o.fns.insert(key(), BTreeSet::new());
        o
    }

    #[test]
    fn a_record_stores_files_by_path_and_reads_back_against_new_indices() {
        let paths = ["a.py", "b.py", "c.py"];
        let rec = encode_fn("r1", Some(key()), &table(), &paths, true).unwrap();
        assert_eq!(rec.files, ["c.py", "b.py"]);
        // The same files at other positions in a later scan.
        let got = decode_fn(rec, &check(4, &[("c.py", 0), ("b.py", 5), ("a.py", 1)]))
            .unwrap()
            .unwrap();
        assert_eq!(got.steps, table().v);
        assert_eq!(got.vals[0][&key()], summary(0, LOCAL));
        assert_eq!(got.vals[1][&key()], summary(0, 5));
        assert_eq!(got.hits[0].0, 3);
        assert_eq!(got.hits[0].1.source_file, Some(5));
        assert_eq!((got.height, got.importer), (2, true));
    }

    #[test]
    fn an_entry_round_trips_with_its_outline_and_records() {
        let paths = ["a.py", "b.py", "c.py"];
        let rec = encode_fn("r1", Some(key()), &table(), &paths, false).unwrap();
        let calls = vec![(None, "g".to_owned())];
        let text = encode_entry(&["g".to_owned()], &calls, Some(&outline()), None, vec![rec]);
        let c = check(4, &[("a.py", 0), ("b.py", 1), ("c.py", 2)]);
        let (e, o, fns) = decode_entry(&text, &c).unwrap();
        assert_eq!(e.defs, ["g"]);
        assert_eq!(e.calls, calls);
        assert_eq!(o, Some(outline()));
        assert_eq!(fns["r1"][&Some(key())].vals[1][&key()], summary(2, 1));
    }

    #[test]
    fn undecodable_or_mismatched_entries_are_discarded() {
        let paths = ["a.py", "b.py", "c.py"];
        let all = [("a.py", 0), ("b.py", 1), ("c.py", 2)];
        let rec = || encode_fn("r1", Some(key()), &table(), &paths, false).unwrap();
        let text = |rec: CachedFn| encode_entry(&[], &[], Some(&outline()), None, vec![rec]);
        assert!(decode_entry("garbage", &check(4, &all)).is_none());
        // Another schedule (taint depth).
        assert!(decode_entry(&text(rec()), &check(6, &all)).is_none());
        // A rule the pass does not have.
        let mut other = rec();
        other.rule = "r2".to_owned();
        assert!(decode_entry(&text(other), &check(4, &all)).is_none());
        // A function the outline does not have.
        let mut gone = rec();
        gone.key = Some(("h".to_owned(), 0));
        assert!(decode_entry(&text(gone), &check(4, &all)).is_none());
        // A value index out of range.
        let mut bad = rec();
        bad.steps[1] = 9;
        assert!(decode_entry(&text(bad), &check(4, &all)).is_none());
        // A file reference past the record's file list.
        let mut bad = rec();
        bad.hits[0].source_file = Some(7);
        assert!(decode_entry(&text(bad), &check(4, &all)).is_none());
    }

    #[test]
    fn a_record_naming_a_removed_file_is_dropped_and_the_entry_kept() {
        let paths = ["a.py", "b.py", "c.py"];
        let rec = encode_fn("r1", Some(key()), &table(), &paths, false).unwrap();
        let text = encode_entry(&[], &[], Some(&outline()), None, vec![rec]);
        let (_, o, fns) = decode_entry(&text, &check(4, &[("a.py", 0), ("c.py", 1)])).unwrap();
        assert_eq!(o, Some(outline()));
        assert!(fns.is_empty());
    }
}
