//! The SAST_Engine: pattern rules (task 13.3) and intra-file taint rules
//! (task 13.4) produce Findings.
//!
//! Per file: pick the candidate rules (language, selection, literal
//! prefilter), parse once, walk once ([`FileCtx`]), evaluate each candidate
//! rule, check the deadline between rules (Req 18.6, 18.7).
use std::collections::{BTreeSet, HashMap};
use std::path::Path;
use std::sync::{Arc, Mutex, OnceLock};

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
use crate::cond::MetaCond;
use crate::cross::{Cross, Linker, call_sites, supports_cross_file};
use crate::lang::Language;
use crate::matcher::{FileCtx, PatternRule};
use crate::parse::{ParseError, budget_warning, parse, parse_error_warning};
use crate::prefilter::{Prefilter, Required};
use crate::taint::{Sums, TaintHit, TaintRule, function_name, merge_sums, stamp};

/// Part of the file-cache key. Bump it when output for the same input changes.
const VERSION: &str = "sast-7";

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
        let Some(p) = self.prepared.get() else {
            return Ok(EngineOutcome::ran());
        };
        let mut files = self
            .cross_files
            .lock()
            .map(|mut f| std::mem::take(&mut *f))
            .unwrap_or_default();
        if p.cross && files.len() > 1 {
            files.sort_by(|a, b| a.path.cmp(&b.path));
            files.dedup_by(|a, b| a.path == b.path);
            cross_file(p, ctx, files, sink);
        }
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

/// Runs `f` on the parsed file under the file's own deadline. `None` when
/// the file cannot be parsed or walked in time.
fn with_parsed<T>(
    ctx: &ScanContext,
    file: &CrossFile,
    needs_exprs: bool,
    f: impl FnOnce(&FileCtx, tree_sitter::Node) -> T,
) -> Option<T> {
    let _guard = DeadlineGuard::new(ctx.settings.limits.taint_budget);
    let parsed = parse(file.language, &file.input.content).ok()?;
    let fctx = FileCtx::new(&parsed, &file.input.content, needs_exprs);
    if !fctx.complete() {
        return None;
    }
    Some(f(&fctx, parsed.root()))
}

/// Two-pass cross-file taint (Req 18.9). Pass 1 records, per file, the
/// functions it defines and the calls it makes, links calls to files by
/// import and by package ([`Linker`]) and keeps the files on a link. Pass 2
/// builds exported summaries in rounds (each round analyzes every linked
/// file with the summaries of the previous round) until nothing changes or
/// [`CROSS_ROUNDS`] passed, then analyzes the importing files a last time.
/// Only flows whose source or sink lies in another file are reported here;
/// flows inside one file come from `scan_file`.
fn cross_file(p: &Prepared, ctx: &ScanContext, metas: Vec<FileMeta>, sink: &mut dyn Sink) {
    let rules: Vec<(&Compiled, &TaintRule)> = p
        .rules
        .iter()
        .filter_map(|c| match &c.body {
            Body::Taint(t) if c.languages.iter().any(|l| supports_cross_file(*l)) => Some((c, t)),
            _ => None,
        })
        .collect();
    let files: Vec<CrossFile> = metas.into_iter().filter_map(|m| load(ctx, m)).collect();
    let paths: Vec<(&str, Language)> = files
        .iter()
        .map(|f| (f.input.meta.path.as_str(), f.language))
        .collect();
    let mut linker = Linker::new(&paths);
    let mut sites = Vec::with_capacity(files.len());
    for (i, f) in files.iter().enumerate() {
        let got = with_parsed(ctx, f, false, |fc, _| {
            let defs = fc
                .functions
                .iter()
                .filter_map(|n| function_name(fc, *n))
                .collect();
            (defs, call_sites(fc))
        });
        let (defs, s) = got.unwrap_or_default();
        linker.set_defs(i, defs);
        sites.push(s);
    }
    let mut importers = BTreeSet::new();
    let mut involved = BTreeSet::new();
    for (i, s) in sites.iter().enumerate() {
        let to = linker.links(i, s);
        if !to.is_empty() {
            importers.insert(i);
            involved.insert(i);
            involved.extend(to);
        }
    }
    if importers.is_empty() {
        return;
    }
    let needs_exprs = p.needs_exprs;
    let depth = ctx.settings.limits.taint_depth;
    let analyze =
        |exports: &[Vec<Sums>],
         i: usize,
         each: &mut dyn FnMut(usize, crate::taint::TaintOutcome, Sums)| {
            let f = &files[i];
            with_parsed(ctx, f, needs_exprs, |fc, root| {
                for (r, (c, t)) in rules.iter().enumerate() {
                    if !c.languages.contains(&f.language) {
                        continue;
                    }
                    let cross = Cross {
                        importer: i,
                        linker: &linker,
                        exports: &exports[r],
                    };
                    let (out, sums) = t.analyze_cross(fc, root, depth, Some(&cross));
                    each(r, out, sums);
                }
            });
        };
    // exports[rule][file]: summaries with locations stamped by file index.
    let mut exports: Vec<Vec<Sums>> = vec![vec![Sums::new(); files.len()]; rules.len()];
    for _ in 0..CROSS_ROUNDS {
        let mut next = exports.clone();
        let mut changed = false;
        for &i in &involved {
            let idx = u32::try_from(i).unwrap_or(u32::MAX - 1);
            analyze(&exports, i, &mut |r, out, mut sums| {
                if !out.timed_out {
                    stamp(&mut sums, idx);
                    changed |= merge_sums(&mut next[r][i], &sums);
                }
            });
        }
        exports = next;
        if !changed {
            break;
        }
    }
    // Final pass: cross-file flows only, one finding per rule and sink, the
    // shortest path kept (Req 18.8).
    let mut best: HashMap<(usize, usize, usize, usize), (usize, TaintHit)> = HashMap::new();
    for &i in &importers {
        analyze(&exports, i, &mut |r, out, _| {
            for h in out.hits {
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
        });
    }
    let mut found: Vec<_> = best.into_iter().collect();
    found.sort_by_key(|(k, _)| *k);
    for ((r, sf, _, _), (i, h)) in found {
        let (c, _) = rules[r];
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
