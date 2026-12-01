//! `bellu-scan-ai`: the AI_Engine (Requirement 30; design "AI_Engine").
//!
//! Stages, each bounded and none following symlinks or running anything:
//! 1. model files by name, and by content for pickle (`pickle`);
//! 2. code: pattern rules of the `ai.` family on the SAST parse tree (Hugging
//!    Face revisions, prompt building) and an import table (`inventory`);
//! 3. text: manifests and environment names (`inventory`);
//! 4. agent and MCP configuration (`agent`, `launcher`, `secret`).
//!
//! Findings of the `ai` Engine have three shapes: Kind `ai_inventory` with
//! Severity info (Req 30.1, 30.2), Kind `code` from pattern rules, and Kind
//! `misconfiguration` for model files and agent configuration. Every
//! security Finding carries the tag `ai-security` (Req 30.8).
//!
//! Prompt injection uses pattern rules with a metavariable condition on the
//! prompt text, not taint: taint arrives with task 13.4 and these rules can
//! move to it then. The built-in checks that are not YAML rules (inventory,
//! pickle, agent configuration) honour `--rules` and `--exclude-rules` by ID
//! through the settings, but are not listed in the Rule_Pack.
mod agent;
mod hub;
mod inventory;
mod jsonc;
mod launcher;
mod pickle;
mod secret;

use std::collections::BTreeSet;
use std::fs::File;
use std::io::Read;
use std::path::Path;
use std::sync::OnceLock;

use bellu_scan_core::{
    Budget, Engine, EngineError, EngineOutcome, Interest, PrepareError, ScanContext, Sink,
};
use bellu_scan_finding::{
    AiInventoryDetails, CodeDetails, Details, Engine as EngineName, Finding, FingerprintSource,
    LineRange, MisconfigurationDetails, NewFinding, RelPath, Severity, Warning,
};
use bellu_scan_rules::{Pattern, Rule, SastRule};
use bellu_scan_sast::{
    DeadlineGuard, FileCtx, Language, MetaCond, ParseError, PatternRule, Prefilter, budget_warning,
    parse, parse_error_warning, rule_languages,
};
use bellu_scan_walker::{FileInput, FileMeta};

use crate::agent::{
    Issue, RULE_EXEC, RULE_REMOTE, RULE_SECRET, RULE_UNPINNED, RULE_WILDCARD, is_agent_config,
};
use crate::inventory::{Asset, Hit};
use crate::pickle::PickleKind;

/// Part of the file-cache key. Bump it when output for the same input changes.
const VERSION: &str = "ai-1";

pub const WARN_CONFIG_INVALID: &str = "ai_config_invalid";

pub const RULE_INVENTORY: &str = "ai.inventory";
pub const RULE_PICKLE: &str = "ai.pickle-model-file";
const RULE_HF: &str = "ai.hf-unpinned-revision";

const TAG_SECURITY: &str = "ai-security";
const PROVIDER_LOCAL_FILE: &str = "local-file";

/// Directory walk limits for model files above the Walker's size limit.
const MAX_WALK_ENTRIES: usize = 200_000;
const MAX_WALK_DEPTH: usize = 64;
const SKIP_DIRS: [&str; 5] = [".git", "node_modules", "vendor", "target", ".venv"];

/// One metadata row of a built-in check that is not a YAML rule.
struct Check {
    id: &'static str,
    title: &'static str,
    severity: Severity,
    cwe: &'static str,
    resolution: &'static str,
}

const CHECKS: &[Check] = &[
    Check {
        id: RULE_PICKLE,
        title: "Model file in pickle format",
        severity: Severity::High,
        cwe: "CWE-502",
        resolution: "Convert the model to safetensors or ONNX, or load it only from a source you control with weights_only loading.",
    },
    Check {
        id: RULE_SECRET,
        title: "Credential written in agent or MCP configuration",
        severity: Severity::High,
        cwe: "CWE-798",
        resolution: "Reference an environment variable such as ${NAME} and keep the value out of the file.",
    },
    Check {
        id: RULE_EXEC,
        title: "Unrestricted command execution in agent or MCP configuration",
        severity: Severity::High,
        cwe: "CWE-78",
        resolution: "Allow only the specific commands the agent needs, keep permission prompts on, and start servers without a shell string.",
    },
    Check {
        id: RULE_WILDCARD,
        title: "Wildcard tool permission in agent or MCP configuration",
        severity: Severity::High,
        cwe: "CWE-732",
        resolution: "List the tool names you trust instead of `*`, and do not mark servers as trusted.",
    },
    Check {
        id: RULE_UNPINNED,
        title: "MCP server fetched without a pinned version",
        severity: Severity::Medium,
        cwe: "CWE-829",
        resolution: "Pin the package to an exact version, a commit, or an image digest.",
    },
    Check {
        id: RULE_REMOTE,
        title: "MCP server reached over an unencrypted connection",
        severity: Severity::Medium,
        cwe: "CWE-319",
        resolution: "Use an https or wss URL for any server that is not on this machine.",
    },
];

/// Metadata of the built-in checks of this Engine that have no rule file
/// (`ai.inventory` and the checks in `CHECKS`), for `RulePack::register_checks`
/// so `--rules` and `--exclude-rules` accept their IDs.
pub fn builtin_checks() -> Vec<bellu_scan_rules::RuleMeta> {
    let meta = |id: &str, title: &str, severity: Severity, cwe: &str, resolution: Option<&str>| {
        bellu_scan_rules::RuleMeta {
            id: id.to_owned(),
            title: Some(title.to_owned()),
            message: title.to_owned(),
            severity,
            cwe: if cwe.is_empty() {
                Vec::new()
            } else {
                vec![cwe.to_owned()]
            },
            owasp: Vec::new(),
            tags: vec![TAG_SECURITY.to_owned()],
            languages: Vec::new(),
            author: "bellu-scan-maintainers".to_owned(),
            source: bellu_scan_rules::RULE_SOURCE.to_owned(),
            resolution: resolution.map(str::to_owned),
            engine: bellu_scan_finding::Engine::Ai,
            kind: bellu_scan_finding::Kind::Misconfiguration,
        }
    };
    let mut out = vec![meta(
        RULE_INVENTORY,
        "AI asset inventory",
        Severity::Info,
        "",
        None,
    )];
    out[0].kind = bellu_scan_finding::Kind::AiInventory;
    out.extend(
        CHECKS
            .iter()
            .map(|c| meta(c.id, c.title, c.severity, c.cwe, Some(c.resolution))),
    );
    out
}

fn check(id: &str) -> &'static Check {
    CHECKS
        .iter()
        .find(|c| c.id == id)
        .expect("every emitted check id is in CHECKS")
}

// ---- prompt text conditions ----

const PY_BUILT: &str = r#"(?s)(?:\b[fF][rR]?|\b[rR][fF])(?:"""|'''|"|')[^{}]*\{|["']\s*\+\s*[A-Za-z_(]|[\w)\]]\s*\+\s*["']|["']\s*%\s*[\w(]|\.format\s*\("#;
const JS_BUILT: &str =
    r#"(?s)`[^`]*\$\{|["'`]\s*\+\s*[A-Za-z_(]|[\w)\]]\s*\+\s*["'`]|\.concat\s*\("#;

/// Conditions on the prompt text for a rule, by rule ID. A prompt that is a
/// plain variable or a constant is not reported.
fn conditions(rule_id: &str) -> Vec<MetaCond> {
    let built = match rule_id {
        "ai.prompt-injection-python" => PY_BUILT,
        "ai.prompt-injection-js" => JS_BUILT,
        _ => return Vec::new(),
    };
    MetaCond::regex("$P", built).into_iter().collect()
}

struct Compiled {
    rule: SastRule,
    languages: Vec<Language>,
    pattern: PatternRule,
}

fn compile_rule(rule: &SastRule, pattern: &Pattern) -> Result<Compiled, String> {
    let base = PatternRule::compile(pattern)?;
    let conds = conditions(&rule.id);
    let pattern = if conds.is_empty() {
        base
    } else {
        base.with_conditions(pattern, conds)?
    };
    Ok(Compiled {
        rule: rule.clone(),
        languages: rule_languages(rule),
        pattern,
    })
}

struct Prepared {
    rules: Vec<Compiled>,
    prefilter: Prefilter,
    /// Built-in checks that are on (see the module note).
    enabled: BTreeSet<&'static str>,
    inventory: bool,
}

fn rule_on(ctx: &ScanContext, id: &str) -> bool {
    ctx.check_enabled(id)
}

/// The AI_Engine.
#[derive(Default)]
pub struct AiEngine {
    prepared: OnceLock<Prepared>,
}

impl AiEngine {
    pub fn new() -> Self {
        AiEngine::default()
    }
}

// ---- line helpers ----

fn line_starts(src: &[u8]) -> Vec<usize> {
    let mut v = vec![0];
    v.extend(
        src.iter()
            .enumerate()
            .filter(|(_, b)| **b == b'\n')
            .map(|(i, _)| i + 1),
    );
    v
}

fn line_of(starts: &[usize], offset: usize) -> u32 {
    let i = starts.partition_point(|s| *s <= offset);
    u32::try_from(i.max(1)).unwrap_or(u32::MAX)
}

fn line_text(text: &str, line: u32) -> String {
    text.lines()
        .nth((line as usize).saturating_sub(1))
        .unwrap_or("")
        .trim()
        .to_owned()
}

/// First line that contains `needle`, or 1.
fn find_line(text: &str, needle: &str) -> u32 {
    if needle.is_empty() {
        return 1;
    }
    text.lines()
        .position(|l| l.contains(needle))
        .map_or(1, |i| u32::try_from(i + 1).unwrap_or(1))
}

fn lines(start: u32, end: u32) -> LineRange {
    LineRange::new(start, end.max(start)).unwrap_or(LineRange::whole_file())
}

// ---- emitting ----

fn emit(sink: &mut dyn Sink, f: NewFinding<'_>) {
    if let Ok(f) = Finding::new(f) {
        sink.finding(f.into());
    }
}

fn emit_inventory(sink: &mut dyn Sink, file: &RelPath, hit: &Hit) {
    let label = match hit.asset {
        Asset::Sdk => "SDK or service",
        Asset::Model => "model",
        Asset::Agent => "agent",
        Asset::Tool => "tool",
        Asset::McpServer => "MCP server",
        Asset::VectorStore => "vector store",
    };
    let snippet = format!("{}:{}", hit.provider, hit.name);
    emit(
        sink,
        NewFinding {
            rule_id: RULE_INVENTORY.to_owned(),
            title: format!("AI usage: {} {}", hit.provider, hit.name),
            description: format!(
                "{label} `{}` from {} is used in {file}",
                hit.name, hit.provider
            ),
            severity: Severity::Info,
            file: file.clone(),
            lines: lines(hit.line, hit.line),
            evidence: hit.evidence.clone(),
            fingerprint: FingerprintSource::Snippet(&snippet),
            tags: vec![hit.asset.tag().to_owned()],
            engines: vec![EngineName::Ai],
            resolution: None,
            details: Details::AiInventory(AiInventoryDetails {
                provider: hit.provider.clone(),
                model_or_sdk: hit.name.clone(),
            }),
        },
    );
}

/// The text of a built-in check Finding.
struct CheckText<'a> {
    description: String,
    evidence: String,
    resource: String,
    /// A credential to redact from the evidence.
    secret: Option<&'a str>,
}

fn emit_check(sink: &mut dyn Sink, id: &str, file: &RelPath, line: u32, t: CheckText<'_>) {
    let CheckText {
        description,
        evidence,
        resource,
        secret: secret_value,
    } = t;
    let c = check(id);
    let snippet = format!("{id}:{resource}");
    let fingerprint = match secret_value {
        Some(v) => FingerprintSource::Secret(v),
        None => FingerprintSource::Snippet(&snippet),
    };
    emit(
        sink,
        NewFinding {
            rule_id: id.to_owned(),
            title: c.title.to_owned(),
            description,
            severity: c.severity,
            file: file.clone(),
            lines: lines(line, line),
            evidence,
            fingerprint,
            tags: vec![TAG_SECURITY.to_owned(), c.cwe.to_owned()],
            engines: vec![EngineName::Ai],
            resolution: Some(c.resolution.to_owned()),
            details: Details::Misconfiguration(MisconfigurationDetails {
                resource: Some(resource),
                resolution: c.resolution.to_owned(),
            }),
        },
    );
}

fn emit_model_file(p: &Prepared, sink: &mut dyn Sink, file: &RelPath, pickle: Option<&PickleKind>) {
    if p.inventory
        && let Some(name) = inventory::model_file_name(file.as_str())
    {
        emit_inventory(
            sink,
            file,
            &Hit {
                provider: PROVIDER_LOCAL_FILE.to_owned(),
                name: name.clone(),
                asset: Asset::Model,
                line: 1,
                evidence: name,
            },
        );
    }
    if let Some(kind) = pickle
        && p.enabled.contains(RULE_PICKLE)
    {
        let name = file.as_str().rsplit('/').next().unwrap_or(file.as_str());
        let t = CheckText {
            description: format!(
                "`{name}` is a {}; loading it can run code chosen by whoever made the file",
                kind.describe()
            ),
            evidence: format!("{name} ({})", kind.describe()),
            resource: file.as_str().to_owned(),
            secret: None,
        };
        emit_check(sink, RULE_PICKLE, file, 1, t);
    }
}

fn emit_agent(p: &Prepared, sink: &mut dyn Sink, file: &RelPath, text: &str, issues: &[Issue]) {
    for i in issues {
        if !p.enabled.contains(i.rule) {
            continue;
        }
        let line = find_line(text, &i.needle);
        let evidence = if i.secret.is_some() {
            line_text(text, line)
        } else {
            let l = line_text(text, line);
            if l.is_empty() { i.resource.clone() } else { l }
        };
        let t = CheckText {
            description: i.detail.clone(),
            evidence,
            resource: i.resource.clone(),
            secret: i.secret.as_deref(),
        };
        emit_check(sink, i.rule, file, line, t);
    }
}

// ---- pattern rules ----

/// One match of a pattern rule.
struct CodeHit<'a> {
    start_line: u32,
    end_line: u32,
    description: String,
    evidence: String,
    /// Matched source text, for the fingerprint.
    snippet: &'a str,
}

fn emit_code(
    c: &Compiled,
    language: Language,
    file: &RelPath,
    hit: CodeHit<'_>,
    sink: &mut dyn Sink,
) {
    let CodeHit {
        start_line,
        end_line,
        description,
        evidence,
        snippet,
    } = hit;
    let r = &c.rule;
    let mut tags: Vec<String> = r.cwe.iter().map(|x| x.as_str().to_owned()).collect();
    tags.extend(r.owasp.iter().map(|x| x.as_str().to_owned()));
    tags.extend(r.tags.iter().cloned());
    if !tags.iter().any(|t| t == TAG_SECURITY) {
        tags.push(TAG_SECURITY.to_owned());
    }
    emit(
        sink,
        NewFinding {
            rule_id: r.id.clone(),
            title: r.title.clone().unwrap_or_else(|| r.id.clone()),
            description,
            severity: r.severity,
            file: file.clone(),
            lines: lines(start_line, end_line),
            evidence,
            fingerprint: FingerprintSource::Snippet(snippet),
            tags,
            engines: vec![EngineName::Ai],
            resolution: r.resolution.clone(),
            details: Details::Code(CodeDetails {
                language: language.rule_name().to_owned(),
                cwe: r
                    .cwe
                    .first()
                    .map(|x| x.as_str().to_owned())
                    .unwrap_or_default(),
                trace: Vec::new(),
                context: None,
            }),
        },
    );
}

fn scan_code(
    p: &Prepared,
    ctx: &ScanContext,
    file: &FileInput,
    language: Language,
    budget: &Budget,
    sink: &mut dyn Sink,
) {
    let src: &[u8] = &file.content;
    let path = file.meta.path.as_str();
    let present = p.prefilter.present(src);
    let candidates: Vec<&Compiled> = p
        .rules
        .iter()
        .filter(|r| r.languages.contains(&language) && r.pattern.required().satisfied(&present))
        .collect();
    if candidates.is_empty() {
        return;
    }
    let limit = ctx.settings.limits.taint_budget;
    let _guard = DeadlineGuard::new(limit);
    let parsed = match parse(language, src) {
        Ok(f) => f,
        Err(ParseError::BudgetExceeded) => {
            if let Some(w) = budget_warning(path, limit) {
                sink.warning(w);
            }
            return;
        }
        Err(_) => return,
    };
    if parsed.has_error()
        && let Some(w) = parse_error_warning(path)
    {
        sink.warning(w);
    }
    let needs_exprs = candidates.iter().any(|r| r.pattern.needs_exprs());
    let fctx = FileCtx::new(&parsed, src, needs_exprs);
    if !fctx.complete() {
        if let Some(w) = budget_warning(path, limit) {
            sink.warning(w);
        }
        return;
    }
    let starts = line_starts(src);
    let text = String::from_utf8_lossy(src);
    for c in candidates {
        if budget.expired() || bellu_scan_sast::expired() {
            if let Some(w) = budget_warning(path, limit) {
                sink.warning(w);
            }
            break;
        }
        let mut seen = BTreeSet::new();
        for m in c.pattern.find(&fctx) {
            if !seen.insert((m.start, m.end)) {
                continue;
            }
            let call =
                String::from_utf8_lossy(src.get(m.start..m.end).unwrap_or_default()).into_owned();
            let start_line = line_of(&starts, m.start);
            let end_line = line_of(&starts, m.end.saturating_sub(1).max(m.start));
            let mut description = c.rule.message.clone();
            if c.rule.id == RULE_HF {
                let Some(u) = hub::check_call(&call, &ctx.target_root) else {
                    continue;
                };
                description = match &u.revision {
                    None => format!(
                        "Hugging Face repository `{}` is loaded with no `revision`, so it follows the default branch",
                        u.repo
                    ),
                    Some(r) => format!(
                        "Hugging Face repository `{}` is loaded with revision `{r}`, which is a branch or tag, not a commit hash",
                        u.repo
                    ),
                };
            }
            let hit = CodeHit {
                start_line,
                end_line,
                description,
                evidence: line_text(&text, start_line),
                snippet: &call,
            };
            emit_code(c, language, &file.meta.path, hit, sink);
        }
    }
}

// ---- Engine ----

fn is_model_ext_or_binary(meta: &FileMeta, lower: &str) -> bool {
    meta.binary || inventory::model_file_name(lower).is_some()
}

impl Engine for AiEngine {
    fn name(&self) -> EngineName {
        EngineName::Ai
    }

    fn version(&self) -> &'static str {
        VERSION
    }

    fn wants(&self, meta: &FileMeta) -> Interest {
        if meta.minified {
            return Interest::Skip;
        }
        let lower = meta.path.as_str().to_lowercase();
        if is_model_ext_or_binary(meta, &lower) {
            return Interest::Binary;
        }
        if is_agent_config(&lower) || inventory::text_kind(&lower).is_some() {
            Interest::Text
        } else {
            Interest::Skip
        }
    }

    fn prepare(&self, ctx: &ScanContext) -> Result<(), PrepareError> {
        let mut rules = Vec::new();
        for loaded in ctx.rules.rules() {
            let Rule::Sast(rule) = &loaded.rule else {
                continue;
            };
            if loaded.meta.engine != EngineName::Ai || !ctx.selected_rules.contains(&rule.id) {
                continue;
            }
            // Taint rules wait for the taint engine (task 13.4).
            let Some(pattern) = &rule.pattern else {
                continue;
            };
            let compiled = compile_rule(rule, pattern).map_err(|e| {
                PrepareError::new(format!(
                    "rule `{}` ({}): {e}",
                    rule.id,
                    loaded.path.display()
                ))
            })?;
            rules.push(compiled);
        }
        let formulas: Vec<_> = rules.iter().map(|r| r.pattern.required()).collect();
        let prefilter = Prefilter::new(&formulas).map_err(PrepareError::new)?;
        let enabled = CHECKS
            .iter()
            .map(|c| c.id)
            .filter(|id| rule_on(ctx, id))
            .collect();
        // A second `prepare` keeps the first result.
        let _ = self.prepared.set(Prepared {
            rules,
            prefilter,
            enabled,
            inventory: rule_on(ctx, RULE_INVENTORY),
        });
        Ok(())
    }

    fn scan_file(
        &self,
        ctx: &ScanContext,
        file: &FileInput,
        budget: &Budget,
        sink: &mut dyn Sink,
    ) -> Result<(), EngineError> {
        let Some(p) = self.prepared.get() else {
            return Err(EngineError::new("ai engine used before prepare"));
        };
        let path = file.meta.path.as_str();
        let lower = path.to_lowercase();
        let bytes: &[u8] = &file.content;

        // Stage 1: model files, by name and by content.
        let named_model = inventory::model_file_name(&lower).is_some();
        if named_model || file.meta.binary {
            let sniffed = if p.enabled.contains(RULE_PICKLE) {
                pickle::sniff(bytes, true, inventory::may_wrap_pickle(&lower))
            } else {
                None
            };
            if named_model || sniffed.is_some() {
                emit_model_file(p, sink, &file.meta.path, sniffed.as_ref());
            }
            // A pickle with a model extension is also a text-looking file in
            // rare cases; do not read binary content as text.
            if file.meta.binary {
                return Ok(());
            }
        }

        let text = String::from_utf8_lossy(bytes);
        let mut servers: Vec<String> = Vec::new();

        // Stage 4: agent and MCP configuration.
        if is_agent_config(&lower) && bytes.len() <= agent::MAX_FILE_BYTES {
            match agent::analyze(&lower, &text) {
                Ok(a) => {
                    emit_agent(p, sink, &file.meta.path, &text, &a.issues);
                    servers = a.servers.into_iter().map(|s| s.name).collect();
                }
                Err(e) => sink.warning(
                    Warning::new(
                        WARN_CONFIG_INVALID,
                        format!("agent configuration file {path} is not valid: {e}"),
                    )
                    .with_file(file.meta.path.clone()),
                ),
            }
        }

        // Stages 2 and 3: inventory.
        if p.inventory {
            for name in &servers {
                emit_inventory(
                    sink,
                    &file.meta.path,
                    &Hit {
                        provider: "mcp".to_owned(),
                        name: name.clone(),
                        asset: Asset::McpServer,
                        line: find_line(&text, &format!("\"{name}\"")).max(1),
                        evidence: format!("MCP server {name}"),
                    },
                );
            }
            if let Some(kind) = inventory::text_kind(&lower) {
                for hit in inventory::scan_text(kind, &lower, &text) {
                    emit_inventory(sink, &file.meta.path, &hit);
                }
            }
        }

        // Stage 2: pattern rules on the parse tree.
        if !p.rules.is_empty()
            && let Some(language) = Language::from_path(Path::new(path))
            && !file.meta.minified
        {
            scan_code(p, ctx, file, language, budget, sink);
        }
        Ok(())
    }

    /// Model files above the Walker's size limit never reach `scan_file`, so
    /// they are listed here by name and checked by their first bytes.
    fn finish(&self, ctx: &ScanContext, sink: &mut dyn Sink) -> Result<EngineOutcome, EngineError> {
        let Some(p) = self.prepared.get() else {
            return Err(EngineError::new("ai engine used before prepare"));
        };
        if !p.inventory && !p.enabled.contains(RULE_PICKLE) {
            return Ok(EngineOutcome::ran());
        }
        let limit = ctx.settings.limits.file_size;
        let mut builder = ignore::WalkBuilder::new(&ctx.target_root);
        builder
            .follow_links(false)
            .hidden(false)
            .git_global(false)
            .require_git(false)
            .max_depth(Some(MAX_WALK_DEPTH))
            .filter_entry(|e| {
                !(e.file_type().is_some_and(|t| t.is_dir())
                    && e.file_name()
                        .to_str()
                        .is_some_and(|n| SKIP_DIRS.contains(&n)))
            });
        let mut ov = ignore::overrides::OverrideBuilder::new(&ctx.target_root);
        for g in &ctx.settings.exclude {
            let _ = ov.add(&format!("!{g}"));
        }
        if let Ok(ov) = ov.build() {
            builder.overrides(ov);
        }
        for (seen, entry) in builder.build().flatten().enumerate() {
            if seen >= MAX_WALK_ENTRIES {
                sink.warning(Warning::new(
                    "ai_walk_limit",
                    format!("model file search stopped after {MAX_WALK_ENTRIES} entries"),
                ));
                break;
            }
            if !entry.file_type().is_some_and(|t| t.is_file()) {
                continue;
            }
            let Some(name) = entry.file_name().to_str() else {
                continue;
            };
            if inventory::model_file_name(name).is_none() {
                continue;
            }
            let Ok(meta) = entry.metadata() else { continue };
            if meta.len() <= limit {
                continue;
            }
            let Ok(rel) = entry.path().strip_prefix(&ctx.target_root) else {
                continue;
            };
            let Ok(rel) = RelPath::from_path(rel) else {
                continue;
            };
            let sniffed = if p.enabled.contains(RULE_PICKLE) {
                read_prefix(entry.path()).and_then(|b| pickle::sniff(&b, false, false))
            } else {
                None
            };
            emit_model_file(p, sink, &rel, sniffed.as_ref());
        }
        Ok(EngineOutcome::ran())
    }
}

fn read_prefix(path: &Path) -> Option<Vec<u8>> {
    let mut buf = Vec::new();
    File::open(path)
        .ok()?
        .take(pickle::PREFIX_BYTES as u64)
        .read_to_end(&mut buf)
        .ok()?;
    Some(buf)
}
