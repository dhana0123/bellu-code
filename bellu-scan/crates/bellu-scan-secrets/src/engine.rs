//! The Secrets_Engine (Requirements 8, 9.1 to 9.4).
//!
//! Per text file: keyword pre-filter (one automaton over all rule
//! keywords), regex per qualifying rule with a per-rule clock, filters
//! (shared with the example harness, see [`crate::matcher`]), overlap
//! resolution, then Finding construction. `Finding::new` hashes the secret
//! for the Stable_ID and redacts it (Requirement 9.1, 9.3), so the raw value
//! never sits in a Finding.
use std::sync::{Mutex, OnceLock};
use std::time::{Duration, Instant};

use aho_corasick::AhoCorasick;

use bellu_scan_core::{
    Artifact, Budget, Engine, EngineError, EngineOutcome, Interest, PER_FILE_BUDGET, PrepareError,
    RawFinding, ScanContext, Sink,
};
use bellu_scan_finding::{
    DataClassificationDetails, Details, Engine as EngineName, Finding, FingerprintSource,
    LineRange, NewFinding, SecretDetails, Severity, Verification, Warning,
};
use bellu_scan_rules::Rule;
use bellu_scan_walker::{FileInput, FileMeta};

use crate::archive;
use crate::dataclass::{self, Category};
use crate::decode::{self, Kind};
use crate::history::{self, Commit, WARN_HISTORY_INCOMPLETE};
use crate::matcher::{Candidate, CompiledRule, PathRule, keyword_automaton};
use crate::verify::{Verifier, VerifyTransport, WARN_VERIFICATION_OFFLINE};
use crate::weak;

/// Warning code when a rule runs longer than the regex budget on one file
/// (Requirement 10.10).
pub const WARN_REGEX_TIMEOUT: &str = "regex_timeout";
/// Warning code for a private key header without a matching footer.
pub const WARN_PRIVATE_KEY_UNTERMINATED: &str = "private_key_unterminated";

/// Part of the file-cache key. Bump it when output for the same input changes.
const VERSION: &str = "secrets-7";

/// Cache key part for a run that verifies (never cached anyway, see
/// [`Engine::cacheable`]).
const VERSION_VERIFY: &str = "secrets-7+verify";

/// Warning code when a category has more hits in one file than are reported.
pub const WARN_DATA_CLASSIFICATION_TRUNCATED: &str = "data_classification_truncated";

/// Most data classification Findings per category and file.
const MAX_DATA_HITS: usize = 100;

/// Context kept on each side of a value in a long line's evidence.
const EVIDENCE_MARGIN: usize = 80;

/// Encoded spans decoded per file, and the decoded bytes they may add.
const MAX_DECODED_SPANS: usize = 256;
const MAX_DECODED_BYTES: usize = 2 * 1024 * 1024;

struct Prepared {
    rules: Vec<CompiledRule>,
    path_rules: Vec<PathRule>,
    /// Per rule: (index of the required rule, largest line distance).
    requires: Vec<Vec<(usize, Option<u32>)>>,
    automaton: Option<AhoCorasick>,
    /// Automaton pattern index to rule index.
    pattern_rule: Vec<usize>,
    regex_budget: Duration,
    /// `--verify-secrets` is on: every secret Finding gets a `verification`.
    verify_on: bool,
    /// Absent when verification is on but cannot run (`--offline`).
    verifier: Option<Verifier>,
}

/// Warning code when `--git-history` skips a file of a commit that is
/// larger than the file size limit.
pub const WARN_HISTORY_FILES_SKIPPED: &str = "history_files_skipped";

/// The Secrets_Engine.
#[derive(Default)]
pub struct SecretsEngine {
    prepared: OnceLock<Prepared>,
    /// `--git-history` (Requirement 9.5).
    git_history: bool,
    repo: OnceLock<history::Repo>,
    /// `--verify-secrets` (Requirements 9.8 to 9.13).
    verify_secrets: bool,
    /// Replaces the HTTPS transport (tests, embedders).
    transport: Mutex<Option<Box<dyn VerifyTransport>>>,
}

impl SecretsEngine {
    pub fn new() -> Self {
        SecretsEngine::default()
    }

    /// Also scans the lines that each commit reachable from `HEAD` added
    /// (`--git-history`). `prepare` then fails when the Target is not in a
    /// git repository.
    pub fn with_git_history(mut self, on: bool) -> Self {
        self.git_history = on;
        self
    }

    /// Verifies each secret Finding with a live call to the host its rule
    /// names (`--verify-secrets`). Findings of rules without a `verify` target
    /// get `unknown`. A run with `--offline` makes no call and every
    /// Finding gets `unknown`.
    pub fn with_verify_secrets(mut self, on: bool) -> Self {
        self.verify_secrets = on;
        self
    }

    /// Uses `transport` instead of the HTTPS client for verification, and
    /// turns verification on.
    pub fn with_verify_transport(mut self, transport: Box<dyn VerifyTransport>) -> Self {
        self.verify_secrets = true;
        self.transport = Mutex::new(Some(transport));
        self
    }

    fn build_verifier(&self, ctx: &ScanContext) -> Result<Option<Verifier>, PrepareError> {
        if !self.verify_secrets || ctx.net.offline {
            return Ok(None);
        }
        let injected = self.transport.lock().ok().and_then(|mut t| t.take());
        let transport: Box<dyn VerifyTransport> = match injected {
            Some(t) => t,
            #[cfg(feature = "https")]
            None => Box::new(crate::verify::https::HttpsVerifyTransport::new(
                ctx.net.proxy_unix.clone(),
            )),
            #[cfg(not(feature = "https"))]
            None => {
                return Err(PrepareError::new(
                    "--verify-secrets needs the `https` feature, which this build lacks",
                ));
            }
        };
        let hosts = ctx.rules.rules().iter().filter_map(|l| match &l.rule {
            Rule::Secrets(r) if ctx.selected_rules.contains(&r.id) => {
                r.verify.as_ref().map(|v| v.host.clone())
            }
            _ => None,
        });
        Ok(Some(Verifier::new(transport, hosts)))
    }
}

/// How one text is scanned: the whole file, or the added lines of a commit.
#[derive(Clone, Copy)]
struct Scope {
    /// Line number of the first line of the text.
    first_line: u32,
    /// Run the path-only rules on the file path.
    path_rules: bool,
    /// Also run data classification and the empty-password check.
    extras: bool,
}

impl Scope {
    const FILE: Scope = Scope {
        first_line: 1,
        path_rules: true,
        extras: true,
    };
}

impl Engine for SecretsEngine {
    fn name(&self) -> EngineName {
        EngineName::Secrets
    }

    fn version(&self) -> &'static str {
        if self.verify_secrets {
            VERSION_VERIFY
        } else {
            VERSION
        }
    }

    fn cacheable(&self) -> bool {
        // A live answer is neither a function of the file nor stable.
        !self.verify_secrets
    }

    fn wants(&self, _meta: &FileMeta) -> Interest {
        // Binary files too: archives are opened and other binaries are read
        // as printable strings (Requirement 8.14).
        Interest::Binary
    }

    fn prepare(&self, ctx: &ScanContext) -> Result<(), PrepareError> {
        let mut rules = Vec::new();
        let mut path_rules = Vec::new();
        for loaded in ctx.rules.rules() {
            let Rule::Secrets(rule) = &loaded.rule else {
                continue;
            };
            if !ctx.selected_rules.contains(&rule.id) {
                continue;
            }
            if rule.regex.is_none() {
                path_rules.push(PathRule::new(rule).map_err(|e| {
                    PrepareError::new(format!(
                        "rule `{}` ({}): {e}",
                        rule.id,
                        loaded.path.display()
                    ))
                })?);
                continue;
            }
            let compiled = CompiledRule::new(rule).map_err(|e| {
                PrepareError::new(format!(
                    "rule `{}` ({}): {e}",
                    rule.id,
                    loaded.path.display()
                ))
            })?;
            rules.push(compiled);
        }
        let mut requires = Vec::with_capacity(rules.len());
        for r in &rules {
            let mut list = Vec::new();
            for q in &r.requires {
                let Some(at) = rules.iter().position(|o| o.id == q.rule) else {
                    return Err(PrepareError::new(format!(
                        "rule `{}` requires `{}`, which is not a selected secrets rule with a regex",
                        r.id, q.rule
                    )));
                };
                list.push((at, q.within_lines));
            }
            requires.push(list);
        }
        let mut patterns: Vec<&str> = Vec::new();
        let mut pattern_rule = Vec::new();
        for (i, r) in rules.iter().enumerate() {
            for k in &r.keywords {
                patterns.push(k);
                pattern_rule.push(i);
            }
        }
        let automaton = if patterns.is_empty() {
            None
        } else {
            Some(keyword_automaton(&patterns).map_err(PrepareError::new)?)
        };
        let verifier = self.build_verifier(ctx)?;
        // A second `prepare` keeps the first result.
        let _ = self.prepared.set(Prepared {
            rules,
            path_rules,
            requires,
            automaton,
            pattern_rule,
            regex_budget: ctx.settings.limits.regex_budget,
            verify_on: self.verify_secrets,
            verifier,
        });
        if self.git_history {
            let repo = history::Repo::open(&ctx.target_root).map_err(PrepareError::new)?;
            let _ = self.repo.set(repo);
        }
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
            return Err(EngineError::new("secrets engine used before prepare"));
        };
        if let Some(kind) = archive::sniff(&file.content) {
            scan_archive(p, kind, file, budget, sink);
        } else if file.meta.binary {
            scan_binary(p, file, &file.content, budget, sink);
        } else {
            scan_content(p, file, budget, sink, Scope::FILE);
        }
        Ok(())
    }

    fn finish(&self, ctx: &ScanContext, sink: &mut dyn Sink) -> Result<EngineOutcome, EngineError> {
        if self.verify_secrets && ctx.net.offline {
            sink.warning(Warning::new(
                WARN_VERIFICATION_OFFLINE,
                "--verify-secrets makes no network call while offline; verification is `unknown` for every secret",
            ));
        }
        let (Some(p), Some(repo)) = (self.prepared.get(), self.repo.get()) else {
            return Ok(EngineOutcome::ran());
        };
        scan_history(p, repo, ctx, sink)?;
        Ok(EngineOutcome::ran())
    }
}

/// Scope of text found inside an archive or a binary file: no line numbers
/// of the source apply, and the whole-file extras are left out.
const EMBEDDED: Scope = Scope {
    first_line: 1,
    path_rules: true,
    extras: false,
};

/// Scans a binary file through its printable strings. Finding lines count
/// string runs, not source lines.
fn scan_binary(p: &Prepared, file: &FileInput, bytes: &[u8], budget: &Budget, sink: &mut dyn Sink) {
    let strings = archive::printable_strings(bytes);
    if strings.is_empty() {
        return;
    }
    let input = FileInput {
        meta: file.meta.clone(),
        abs_path: file.abs_path.clone(),
        content: strings.into_bytes().into(),
    };
    scan_content(p, &input, budget, sink, EMBEDDED);
}

/// Scans every entry of a zip, tar or gzip file, nested up to 3 levels
/// (Requirement 8.14). Entries are named `outer.zip!/inner/path`. Limits
/// and damaged archives produce warnings; nothing is written to disk.
fn scan_archive(
    p: &Prepared,
    kind: archive::ArchiveKind,
    file: &FileInput,
    budget: &Budget,
    sink: &mut dyn Sink,
) {
    let limits = archive::ArchiveLimits::default();
    let mut state = archive::ArchiveState::default();
    let top = file.meta.path.as_str();
    let mut visit = |label: &str, bytes: &[u8]| {
        let Ok(path) = bellu_scan_finding::RelPath::parse(label) else {
            return;
        };
        let meta = FileMeta {
            path,
            size: bytes.len() as u64,
            binary: bellu_scan_walker::is_binary(bytes),
            minified: false,
            vendored: file.meta.vendored,
            generated: file.meta.generated,
        };
        let entry = FileInput {
            meta,
            abs_path: file.abs_path.clone(),
            content: Vec::new().into(),
        };
        if entry.meta.binary {
            scan_binary(p, &entry, bytes, budget, sink);
        } else {
            let entry = FileInput {
                content: bytes.into(),
                ..entry
            };
            scan_content(p, &entry, budget, sink, EMBEDDED);
        }
    };
    archive::walk(kind, &file.content, top, 1, &limits, &mut state, &mut visit);
    for n in state.notes {
        let mut w = Warning::new(n.code, n.message);
        w.file = Some(file.meta.path.clone());
        sink.warning(w);
    }
}

/// Scans one text (a file, or the added lines of a commit) with every rule.
fn scan_content(
    p: &Prepared,
    file: &FileInput,
    budget: &Budget,
    sink: &mut dyn Sink,
    scope: Scope,
) {
    let mut filled = FillUnknown {
        inner: sink,
        on: p.verify_on,
    };
    let sink: &mut dyn Sink = &mut filled;
    {
        let text = String::from_utf8_lossy(&file.content);
        let path = file.meta.path.as_str();

        if scope.path_rules {
            for rule in &p.path_rules {
                if rule.matches(path) {
                    emit_path(rule, file, sink);
                }
            }
        }

        let lines = LineIndex::with_first_line(&text, scope.first_line);
        let kept = scan_text(p, &text, path, budget, file, sink);
        for (idx, c) in &kept {
            let rule = &p.rules[*idx];
            emit(p, rule, c, &text, &lines, file, sink);
        }
        let top: Vec<(usize, String)> = kept
            .iter()
            .map(|(i, c)| (*i, text[c.value_start..c.value_end].to_owned()))
            .collect();
        scan_decoded(p, &text, &top, &lines, budget, file, sink);
        warn_unterminated_keys(&text, &lines, file, sink);
        if scope.extras {
            emit_empty_passwords(&text, &lines, file, sink);
            emit_data_classification(&text, &lines, file, sink);
        }
    }
}

/// `--git-history`: scans the lines that each commit added (Requirements
/// 8.11, 9.5 to 9.7). Each hunk is scanned as its own text with its real
/// line numbers. Findings carry the commit, author and date; Findings of a
/// commit that a rule's allowlist names are dropped.
fn scan_history(
    p: &Prepared,
    repo: &history::Repo,
    ctx: &ScanContext,
    sink: &mut dyn Sink,
) -> Result<(), EngineError> {
    if repo.shallow {
        sink.warning(Warning::new(
            WARN_HISTORY_INCOMPLETE,
            "the repository is a shallow clone; only the available commits were scanned",
        ));
    }
    let limits = &ctx.settings.limits;
    let globs = bellu_scan_walker::IgnoreGlobs::new(&ctx.settings.exclude)
        .map_err(|e| EngineError::new(e.to_string()))?;
    let mut skipped = 0usize;
    repo.walk(|commit, change| {
        let Some(file) = history_file(ctx, &globs, &change, limits.file_size, &mut skipped) else {
            return;
        };
        let mut wrapped = CommitSink {
            inner: &mut *sink,
            commit,
            p,
        };
        for (i, hunk) in change.hunks.iter().enumerate() {
            let hunk_file = FileInput {
                meta: FileMeta {
                    size: hunk.text.len() as u64,
                    ..file.meta.clone()
                },
                abs_path: file.abs_path.clone(),
                content: hunk.text.as_slice().into(),
            };
            let budget = Budget::new(PER_FILE_BUDGET);
            let scope = Scope {
                first_line: hunk.start,
                path_rules: i == 0,
                extras: false,
            };
            scan_content(p, &hunk_file, &budget, &mut wrapped, scope);
        }
    })
    .map_err(EngineError::new)?;
    if skipped > 0 {
        sink.warning(Warning::new(
            WARN_HISTORY_FILES_SKIPPED,
            format!(
                "{skipped} file version(s) in the history were not scanned: binary, minified, excluded, or larger than the file size limit"
            ),
        ));
    }
    Ok(())
}

/// The file entry for a changed file of a commit, or `None` (and a count)
/// when the Walker would not scan such a file.
fn history_file(
    ctx: &ScanContext,
    globs: &bellu_scan_walker::IgnoreGlobs,
    change: &history::Change,
    max_size: u64,
    skipped: &mut usize,
) -> Option<FileInput> {
    use bellu_scan_walker::{GENERATED_DIRS, NOISE_DIRS, VENDORED_DIRS, is_binary, is_minified};
    let path = bellu_scan_finding::RelPath::parse(&change.path).ok()?;
    let mut parts: Vec<&str> = change.path.split('/').collect();
    let name = parts.pop().unwrap_or("");
    // Directories the Walker prunes stay pruned unless included.
    let pruned = parts
        .iter()
        .any(|d| NOISE_DIRS.contains(d) && !ctx.settings.include_dirs.iter().any(|i| i == d));
    if pruned || globs.matches_file(&change.path) {
        return None;
    }
    let total: usize = change.hunks.iter().map(|h| h.text.len()).sum();
    let content: Vec<u8> = change
        .hunks
        .iter()
        .flat_map(|h| h.text.iter().copied())
        .collect();
    if total as u64 > max_size || is_binary(&content) || is_minified(&content) {
        *skipped += 1;
        return None;
    }
    Some(FileInput {
        meta: FileMeta {
            path,
            size: total as u64,
            binary: false,
            minified: false,
            vendored: parts.iter().any(|d| VENDORED_DIRS.contains(d)),
            generated: parts.iter().any(|d| GENERATED_DIRS.contains(d)) || name.contains(".min."),
        },
        abs_path: ctx.target_root.join(&change.path),
        content: Vec::new().into(),
    })
}

/// Adds the commit to each secret Finding and drops the Findings that a
/// rule's commit allowlist names.
struct CommitSink<'a> {
    inner: &'a mut dyn Sink,
    commit: &'a Commit,
    p: &'a Prepared,
}

impl Sink for CommitSink<'_> {
    fn finding(&mut self, mut f: RawFinding) {
        let id = f.finding.rule_id();
        let allowed = self
            .p
            .rules
            .iter()
            .any(|r| r.id == id && r.commit_allowed(&self.commit.id))
            || self
                .p
                .path_rules
                .iter()
                .any(|r| r.id == id && r.commit_allowed(&self.commit.id));
        if allowed {
            return;
        }
        let c = self.commit;
        f.finding
            .set_commit(c.id.clone(), c.author.clone(), c.date.clone());
        self.inner.finding(f);
    }

    fn warning(&mut self, w: Warning) {
        self.inner.warning(w);
    }

    fn artifact(&mut self, a: Artifact) {
        self.inner.artifact(a);
    }
}

/// Keyword pre-filter, regexes, composite checks and overlap resolution on
/// one text (the file, or text decoded from it).
fn scan_text(
    p: &Prepared,
    text: &str,
    path: &str,
    budget: &Budget,
    file: &FileInput,
    sink: &mut dyn Sink,
) -> Vec<(usize, Candidate)> {
    // Keyword pre-filter (Req 8.4): rules whose keyword occurs.
    let mut hit = vec![false; p.rules.len()];
    if let Some(automaton) = &p.automaton {
        for m in automaton.find_overlapping_iter(text) {
            hit[p.pattern_rule[m.pattern().as_usize()]] = true;
        }
    }

    let mut per_rule: Vec<Vec<Candidate>> = vec![Vec::new(); p.rules.len()];
    for (idx, rule) in p.rules.iter().enumerate() {
        if !hit[idx] || rule.path_allowed(path) {
            continue;
        }
        if budget.expired() {
            break;
        }
        let started = Instant::now();
        let (mut cands, timed_out) =
            rule.candidates(text, || started.elapsed() > p.regex_budget);
        // Default-credential matches that are identifiers, labels, selectors
        // or owners, not literal credentials.
        cands.retain(|c| {
            !weak::is_not_a_default_credential(
                &rule.id,
                path,
                text,
                c.match_start,
                c.value_start,
                c.value_end,
            )
        });
        if timed_out {
            sink.warning(
                Warning::new(
                    WARN_REGEX_TIMEOUT,
                    format!(
                        "rule {} ran longer than {} ms on this file and was stopped",
                        rule.id,
                        p.regex_budget.as_millis()
                    ),
                )
                .with_file(file.meta.path.clone())
                .with_rule_id(rule.id.clone()),
            );
        }
        per_rule[idx] = cands;
    }

    // Composite rules (Req 10): keep a match only when each required rule
    // also matched in this text, within the line distance when one is set.
    let any_composite = p.requires.iter().any(|r| !r.is_empty());
    let index = any_composite.then(|| LineIndex::new(text));
    let mut found: Vec<(usize, Candidate)> = Vec::new();
    for (idx, cands) in per_rule.iter().enumerate() {
        for c in cands {
            let ok = p.requires[idx].iter().all(|(other, within)| {
                per_rule[*other].iter().any(|o| match (within, &index) {
                    (Some(n), Some(li)) => {
                        li.line_of(c.match_start)
                            .abs_diff(li.line_of(o.match_start))
                            <= *n
                    }
                    _ => true,
                })
            });
            if ok {
                found.push((idx, *c));
            }
        }
    }
    resolve_overlaps(&p.rules, found)
}

/// Decodes encoded spans (base64, percent, `\u` escapes) up to
/// [`decode::MAX_DEPTH`] levels and scans the decoded text. Findings sit on
/// the lines of the outermost encoded span and carry `decoded:<kind>` tags.
fn scan_decoded(
    p: &Prepared,
    text: &str,
    top: &[(usize, String)],
    lines: &LineIndex,
    budget: &Budget,
    file: &FileInput,
    sink: &mut dyn Sink,
) {
    let path = file.meta.path.as_str();
    // A decoded text queued for scanning.
    struct Item {
        text: String,
        /// Values the parent text already reported.
        parent: Vec<(usize, String)>,
        kinds: Vec<Kind>,
        start: usize,
        end: usize,
        depth: usize,
    }
    let mut queue: Vec<Item> = Vec::new();
    for s in decode::find_spans(text) {
        queue.push(Item {
            text: s.decoded,
            parent: top.to_vec(),
            kinds: vec![s.kind],
            start: s.start,
            end: s.end,
            depth: 1,
        });
    }
    let mut spans_done = 0usize;
    let mut bytes_done = 0usize;
    let mut seen: std::collections::HashSet<(usize, String, u32, u32)> = Default::default();
    let mut next = 0;
    while next < queue.len() {
        if budget.expired() || spans_done >= MAX_DECODED_SPANS {
            return;
        }
        let item = std::mem::replace(
            &mut queue[next],
            Item {
                text: String::new(),
                parent: Vec::new(),
                kinds: Vec::new(),
                start: 0,
                end: 0,
                depth: 0,
            },
        );
        next += 1;
        bytes_done += item.text.len();
        if bytes_done > MAX_DECODED_BYTES {
            return;
        }
        spans_done += 1;
        let kept = scan_text(p, &item.text, path, budget, file, sink);
        let start_line = lines.line_of(item.start);
        let end_line = lines.line_of(item.end.saturating_sub(1).max(item.start));
        if let Ok(range) = LineRange::new(start_line, end_line) {
            for (idx, c) in &kept {
                let value = &item.text[c.value_start..c.value_end];
                // A value that already sits in the parent text is not new.
                if item.parent.iter().any(|(i, v)| i == idx && v == value)
                    || !seen.insert((*idx, value.to_owned(), start_line, end_line))
                {
                    continue;
                }
                emit_decoded(p, &p.rules[*idx], value, &item.kinds, range, file, sink);
            }
        }
        if item.depth < decode::MAX_DEPTH {
            let reported: Vec<(usize, String)> = kept
                .iter()
                .map(|(i, c)| (*i, item.text[c.value_start..c.value_end].to_owned()))
                .collect();
            for s in decode::find_spans(&item.text) {
                let mut kinds = item.kinds.clone();
                kinds.push(s.kind);
                queue.push(Item {
                    text: s.decoded,
                    parent: reported.clone(),
                    kinds,
                    start: item.start,
                    end: item.end,
                    depth: item.depth + 1,
                });
            }
        }
    }
}

fn emit_decoded(
    p: &Prepared,
    rule: &CompiledRule,
    value: &str,
    kinds: &[Kind],
    range: LineRange,
    file: &FileInput,
    sink: &mut dyn Sink,
) {
    let mut tags = rule.tags.clone();
    for k in kinds {
        let t = format!("decoded:{}", k.as_str());
        if !tags.contains(&t) {
            tags.push(t);
        }
    }
    // The encoded form of the value sits on the line, so the evidence
    // names the rule instead of quoting the line.
    let finding = NewFinding {
        rule_id: rule.id.clone(),
        title: rule.title.clone(),
        description: rule.description.clone(),
        severity: rule.severity,
        file: file.meta.path.clone(),
        lines: range,
        evidence: format!("{} (decoded value)", rule.title),
        fingerprint: FingerprintSource::Secret(value),
        tags,
        engines: vec![EngineName::Secrets],
        resolution: rule.resolution.clone(),
        details: Details::Secret(SecretDetails {
            redacted: String::new(),
            verification: None,
            ..Default::default()
        }),
    };
    if let Ok(mut f) = Finding::new(finding) {
        apply_verification(p, rule, value, &mut f);
        sink.finding(f.into());
    }
}

/// A path-only rule hit: the file is reported at line 1 without its content.
fn emit_path(rule: &PathRule, file: &FileInput, sink: &mut dyn Sink) {
    let Ok(range) = LineRange::new(1, 1) else {
        return;
    };
    let finding = NewFinding {
        rule_id: rule.id.clone(),
        title: rule.title.clone(),
        description: rule.description.clone(),
        severity: rule.severity,
        file: file.meta.path.clone(),
        lines: range,
        evidence: format!("file detected: {}", file.meta.path.as_str()),
        fingerprint: FingerprintSource::Secret(""),
        tags: rule.tags.clone(),
        engines: vec![EngineName::Secrets],
        resolution: rule.resolution.clone(),
        details: Details::Secret(SecretDetails {
            redacted: String::new(),
            verification: None,
            ..Default::default()
        }),
    };
    if let Ok(f) = Finding::new(finding) {
        sink.finding(f.into());
    }
}

/// True for the catch-all detectors (`secrets.generic.*`). They give way to
/// a provider rule on the same value, because the provider rule knows the
/// credential's kind (design "Secrets_Engine", overlap refinement).
fn is_generic(rule: &CompiledRule) -> bool {
    rule.id.starts_with("secrets.generic.")
}

/// Keeps one candidate for every group of candidates whose secret values
/// overlap: a provider rule before a generic one, then the longest matched
/// text, then the lowest rule ID (Req 8.10). The result is in file order.
fn resolve_overlaps(
    rules: &[CompiledRule],
    mut found: Vec<(usize, Candidate)>,
) -> Vec<(usize, Candidate)> {
    found.sort_by(|(ai, a), (bi, b)| {
        is_generic(&rules[*ai])
            .cmp(&is_generic(&rules[*bi]))
            .then_with(|| b.match_len().cmp(&a.match_len()))
            .then_with(|| rules[*ai].id.cmp(&rules[*bi].id))
            .then_with(|| a.value_start.cmp(&b.value_start))
    });
    let mut kept: Vec<(usize, Candidate)> = Vec::new();
    for (idx, c) in found {
        let overlaps = kept
            .iter()
            .any(|(_, k)| c.value_start < k.value_end && k.value_start < c.value_end);
        if !overlaps {
            kept.push((idx, c));
        }
    }
    kept.sort_by_key(|(idx, c)| (c.value_start, c.value_end, *idx));
    kept
}

fn emit(
    p: &Prepared,
    rule: &CompiledRule,
    c: &Candidate,
    text: &str,
    lines: &LineIndex,
    file: &FileInput,
    sink: &mut dyn Sink,
) {
    let value = &text[c.value_start..c.value_end];
    let start_line = lines.line_of(c.match_start);
    let end_line = lines.line_of(c.match_end.saturating_sub(1).max(c.match_start));
    let Ok(range) = LineRange::new(start_line, end_line) else {
        return;
    };
    let evidence = evidence_for(text, lines, start_line, c);
    let finding = NewFinding {
        rule_id: rule.id.clone(),
        title: rule.title.clone(),
        description: rule.description.clone(),
        severity: rule.severity,
        file: file.meta.path.clone(),
        lines: range,
        evidence,
        fingerprint: FingerprintSource::Secret(value),
        tags: rule.tags.clone(),
        engines: vec![EngineName::Secrets],
        resolution: rule.resolution.clone(),
        details: Details::Secret(SecretDetails {
            redacted: String::new(),
            verification: None,
            ..Default::default()
        }),
    };
    if let Ok(mut f) = Finding::new(finding) {
        apply_verification(p, rule, value, &mut f);
        sink.finding(f.into());
    }
}

/// Runs Live_Verification for a Finding of a rule that has a `verify` target
/// (Requirements 9.8, 9.12, 9.13). Other secret Findings are filled in by
/// [`FillUnknown`].
fn apply_verification(p: &Prepared, rule: &CompiledRule, value: &str, f: &mut Finding) {
    if let (Some(verifier), Some(spec)) = (&p.verifier, &rule.verify) {
        f.set_verification(verifier.verify(&rule.id, value, spec));
    }
}

/// With `--verify-secrets`, gives `unknown` to each secret Finding that no
/// verification call covered (Requirement 9.9).
struct FillUnknown<'a> {
    inner: &'a mut dyn Sink,
    on: bool,
}

impl Sink for FillUnknown<'_> {
    fn finding(&mut self, mut f: RawFinding) {
        if self.on && matches!(f.finding.details(), Details::Secret(d) if d.verification.is_none())
        {
            f.finding.set_verification(Verification::Unknown);
        }
        self.inner.finding(f);
    }

    fn warning(&mut self, w: Warning) {
        self.inner.warning(w);
    }

    fn artifact(&mut self, a: Artifact) {
        self.inner.artifact(a);
    }
}

/// The first line of the match, trimmed. A long line is cut to a window
/// around the value so evidence stays short; the value is always inside the
/// window when it sits on that line.
fn evidence_for(text: &str, lines: &LineIndex, line: u32, c: &Candidate) -> String {
    let (ls, le) = lines.span(line, text.len());
    let line_text = &text[ls..le];
    let value_on_line = c.value_start >= ls && c.value_end <= le;
    if line_text.len() <= 2 * EVIDENCE_MARGIN + (c.value_end - c.value_start) || !value_on_line {
        return line_text.trim().to_owned();
    }
    let mut from = c.value_start.saturating_sub(EVIDENCE_MARGIN).max(ls);
    let mut to = (c.value_end + EVIDENCE_MARGIN).min(le);
    while !text.is_char_boundary(from) {
        from -= 1;
    }
    while !text.is_char_boundary(to) {
        to += 1;
    }
    text[from..to].trim().to_owned()
}

/// Byte offsets of line starts, for offset to line number lookups.
pub(crate) struct LineIndex {
    starts: Vec<usize>,
    /// Line number of the first line.
    first: u32,
}

impl LineIndex {
    pub(crate) fn new(text: &str) -> Self {
        Self::with_first_line(text, 1)
    }

    /// An index for a text that starts at line `first` of its file.
    pub(crate) fn with_first_line(text: &str, first: u32) -> Self {
        let mut starts = vec![0];
        starts.extend(text.match_indices('\n').map(|(i, _)| i + 1));
        LineIndex {
            starts,
            first: first.max(1),
        }
    }

    /// Line of a byte offset, 1-based in the file.
    pub(crate) fn line_of(&self, offset: usize) -> u32 {
        let n = self.starts.partition_point(|&s| s <= offset);
        u32::try_from(n.max(1))
            .unwrap_or(u32::MAX)
            .saturating_add(self.first - 1)
    }

    /// Byte range of a line without its line break.
    fn span(&self, line: u32, len: usize) -> (usize, usize) {
        let i = (line.saturating_sub(self.first) as usize).min(self.starts.len());
        let start = self.starts.get(i).copied().unwrap_or(len);
        let end = self
            .starts
            .get(i + 1)
            .map_or(len, |&next| next.saturating_sub(1));
        (start, end.max(start))
    }
}

/// A `BEGIN ... PRIVATE KEY` header with no footer before the next header
/// gets one warning; there is no block to report.
fn warn_unterminated_keys(text: &str, lines: &LineIndex, file: &FileInput, sink: &mut dyn Sink) {
    const HEADER: &str = "-----BEGIN ";
    if !text.contains("PRIVATE KEY") {
        return;
    }
    for (pos, _) in text.match_indices(HEADER) {
        let rest = &text[pos + HEADER.len()..];
        let line_end = rest.find('\n').unwrap_or(rest.len());
        let header = &rest[..line_end];
        if !header.contains("PRIVATE KEY") || !header.trim_end().ends_with("-----") {
            continue;
        }
        if has_footer(text, pos) {
            continue;
        }
        sink.warning(
            Warning::new(
                WARN_PRIVATE_KEY_UNTERMINATED,
                format!(
                    "private key header at line {} has no matching footer",
                    lines.line_of(pos)
                ),
            )
            .with_file(file.meta.path.clone()),
        );
    }
}

/// True when a footer follows the header at `pos` before the next header.
fn has_footer(text: &str, pos: usize) -> bool {
    let after = &text[pos + 1..];
    let next_header = after.find("-----BEGIN ").unwrap_or(after.len());
    after[..next_header].contains("-----END ")
}

/// Empty passwords in configuration files (Req 31.4): Kind secret, tag
/// `weak-credential`. The value is empty, so its hash and redaction carry
/// nothing.
fn emit_empty_passwords(text: &str, lines: &LineIndex, file: &FileInput, sink: &mut dyn Sink) {
    for hit in weak::empty_passwords(file.meta.path.as_str(), text) {
        let line = lines.line_of(hit.start);
        let Ok(range) = LineRange::new(line, line) else {
            continue;
        };
        let finding = NewFinding {
            rule_id: weak::EMPTY_PASSWORD_RULE.to_owned(),
            title: "Empty password in configuration".to_owned(),
            description: "A password setting in a configuration file has an empty value."
                .to_owned(),
            severity: Severity::Medium,
            file: file.meta.path.clone(),
            lines: range,
            evidence: text[hit.start..hit.end].trim().to_owned(),
            fingerprint: FingerprintSource::Secret(""),
            tags: ["CWE-258", "weak-credential"].map(String::from).into(),
            engines: vec![EngineName::Secrets],
            resolution: Some(
                "Set a strong password from a secret store or environment variable.".to_owned(),
            ),
            details: Details::Secret(SecretDetails {
                redacted: String::new(),
                verification: None,
                ..Default::default()
            }),
        };
        if let Ok(f) = Finding::new(finding) {
            sink.finding(f.into());
        }
    }
}

/// Data classification (Req 31.1 to 31.3): category and location only. The
/// fingerprint is `<category>#<n>` (n counts hits of that category in the
/// file), so no part of the matched value reaches the Finding or its IDs.
fn emit_data_classification(text: &str, lines: &LineIndex, file: &FileInput, sink: &mut dyn Sink) {
    let meta = &file.meta;
    // Non_Data_File (lockfiles, manifests, source maps, ...): no
    // classification and no truncation warning; secret rules still ran.
    if meta.minified
        || meta.generated
        || meta.vendored
        || crate::nondata::is_non_data_file(meta.path.as_str())
    {
        return;
    }
    let mut counts = [0usize; Category::ALL.len()];
    let mut truncated = [false; Category::ALL.len()];
    for hit in dataclass::classify(text) {
        let slot = Category::ALL
            .iter()
            .position(|c| *c == hit.category)
            .unwrap_or(0);
        if counts[slot] >= MAX_DATA_HITS {
            truncated[slot] = true;
            continue;
        }
        counts[slot] += 1;
        let line = lines.line_of(hit.offset);
        let Ok(range) = LineRange::new(line, line) else {
            continue;
        };
        let name = hit.category.as_str();
        let ordinal = format!("{name}#{}", counts[slot]);
        let finding = NewFinding {
            rule_id: format!("secrets.data-classification.{name}"),
            title: format!("Personal data: {name}"),
            description: format!("A value of category {name} was found in this file."),
            severity: match hit.category {
                Category::CardNumber | Category::NationalId => Severity::High,
                Category::Iban => Severity::Medium,
                Category::Phone => Severity::Low,
                // Email detection is off (`dataclass::classify`); if it is
                // switched back on, emails report at info.
                Category::Email => Severity::Info,
            },
            file: meta.path.clone(),
            lines: range,
            evidence: format!("{name} detected"),
            fingerprint: FingerprintSource::Snippet(&ordinal),
            tags: [hit.category.class(), "data-classification"]
                .map(String::from)
                .into(),
            engines: vec![EngineName::Secrets],
            resolution: Some(
                "Remove the data from the file or protect it as the data policy requires."
                    .to_owned(),
            ),
            details: Details::DataClassification(DataClassificationDetails {
                category: name.to_owned(),
            }),
        };
        if let Ok(f) = Finding::new(finding) {
            sink.finding(f.into());
        }
    }
    for (slot, cut) in truncated.iter().enumerate() {
        if *cut {
            sink.warning(
                Warning::new(
                    WARN_DATA_CLASSIFICATION_TRUNCATED,
                    format!(
                        "more than {MAX_DATA_HITS} `{}` hits in this file; the rest are not reported",
                        Category::ALL[slot].as_str()
                    ),
                )
                .with_file(meta.path.clone()),
            );
        }
    }
}
