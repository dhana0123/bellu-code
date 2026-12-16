//! Source rules: SAST pattern rules under `rules/crypto/` run on the shared
//! tree, plus the crypto-specific judgments a plain pattern cannot make
//! (design: Crypto_Engine, "Source rules").
//!
//! The SAST crate is used as it is: this module compiles each rule with
//! [`PatternRule`], attaches [`MetaCond`] conditions, then applies the
//! helpers of `algorithms` (transformation parsing, constant folding) to the
//! matches and suppresses nested inventory calls.
use crate::algorithms::{fold_string, inventory_algorithm, key_size_in, weak_transformation};
use bellu_scan_core::{Budget, EngineError, PrepareError, ScanContext, Sink};
use bellu_scan_finding::{
    CodeDetails, Details, Engine as EngineName, Finding, FingerprintSource, LineRange, NewFinding,
};
use bellu_scan_rules::{Rule, SastRule};
use bellu_scan_sast::{
    Bindings, CmpOp, DeadlineGuard, FileCtx, Language, Match, MetaCond, ParseError, PatternRule,
    Prefilter, budget_warning, expired, parse, parse_error_warning, rule_languages,
};
use bellu_scan_walker::FileInput;
use regex::Regex;
// Tag prefixes of an inventory Finding; the CBOM writer reads them.
use bellu_scan_finding::{ALGORITHM_TAG_PREFIX, KEY_BITS_TAG_PREFIX};
use std::collections::BTreeSet;
use std::path::Path;
/// Judgments applied after the pattern and the conditions.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Custom {
    /// `$TRANSFORMATION` is folded and parsed as `alg/mode/padding`.
    JavaTransformation,
    /// The call is `generateKeyPair*('rsa', { modulusLength: N })` with N < 2048.
    JsRsaOptions,
    /// The file must name `"RSA"`, so `initialize(n)` on an EC generator is
    /// not reported.
    FileNamesRsa,
}
struct Check {
    conds: Vec<MetaCond>,
    custom: Option<Custom>,
    inventory: bool,
}
/// Weak cipher names and ECB in an OpenSSL-style cipher name (Node `crypto`).
const JS_WEAK_CIPHER: &str = r"(?i)^[\x22'`](des|des3|des-[a-z0-9-]+|bf|bf-[a-z0-9]+|blowfish|rc2|rc2-[a-z0-9-]+|rc4|rc4-[a-z0-9-]+|idea|idea-[a-z0-9]+|cast5-[a-z0-9]+|[a-z0-9-]+-ecb)[\x22'`]$";
/// A string literal, or `Buffer.from("literal")`, as a JS key or IV.
const JS_LITERAL: &str = r#"^(?:["'`]|Buffer\s*\.\s*from\s*\(\s*["'`])"#;
/// A string literal with `.getBytes(...)`, or an inline byte array (Java).
const JAVA_LITERAL: &str = r#"^(?:"[^"]*"\s*\.\s*getBytes\s*\(|new\s+byte\s*\[\s*\]\s*\{)"#;
/// `[]byte("literal")` (Go).
const GO_LITERAL: &str = r#"^\[\]byte\(\s*["`]"#;
/// Curve names of fewer than 224 bits, as Java (JCA) and Node (OpenSSL) spell
/// them: SEC 2 `secp112`, `secp128`, `secp160`, `secp192`, binary `sect113` to
/// `sect193`, X9.62 `prime192v1` to `v3`, Brainpool 160 and 192 (RFC 5639),
/// and the NIST name P-192.
const WEAK_CURVE_NAME: &str = r"(?i)^[\x22'`](?:nist )?(secp(112|128|160|192)[a-z0-9]*|prime192v[1-3]|brainpoolp(160|192)r1|sect(113|131|163|193)[a-z0-9]*|p-192|c2pnb[a-z0-9]*)[\x22'`]$";
fn regex_cond(var: &str, pattern: &str) -> Result<MetaCond, String> {
    MetaCond::regex(var, pattern)
}
fn check_for(id: &str) -> Result<Check, String> {
    let mut c = Check {
        conds: Vec::new(),
        custom: None,
        inventory: id.ends_with(".inventory"),
    };
    match id {
        "crypto.python.rsa-small-key" | "crypto.go.rsa-small-key" => {
            c.conds.push(MetaCond::number("$BITS", CmpOp::Lt, 2048.0));
        }
        "crypto.java.rsa-small-key" => {
            c.conds.push(MetaCond::number("$BITS", CmpOp::Lt, 2048.0));
            c.custom = Some(Custom::FileNamesRsa);
        }
        "crypto.javascript.rsa-small-key" => c.custom = Some(Custom::JsRsaOptions),
        "crypto.javascript.weak-cipher-or-mode" => {
            c.conds.push(regex_cond("$ALG", JS_WEAK_CIPHER)?)
        }
        "crypto.java.weak-curve" | "crypto.javascript.weak-curve" => {
            c.conds.push(regex_cond("$CURVE", WEAK_CURVE_NAME)?)
        }
        "crypto.java.weak-cipher-or-mode" => c.custom = Some(Custom::JavaTransformation),
        "crypto.javascript.hardcoded-iv-or-key" => c.conds.push(regex_cond("$KEY", JS_LITERAL)?),
        "crypto.java.hardcoded-iv-or-key" => c.conds.push(regex_cond("$KEY", JAVA_LITERAL)?),
        "crypto.go.hardcoded-iv-or-key" => c.conds.push(regex_cond("$KEY", GO_LITERAL)?),
        _ => {}
    }
    Ok(c)
}
struct CompiledRule {
    rule: SastRule,
    languages: Vec<Language>,
    pattern: PatternRule,
    check: Check,
}
/// The compiled source rules and their literal prefilter.
pub struct SourceRules {
    rules: Vec<CompiledRule>,
    prefilter: Prefilter,
    needs_exprs: bool,
}
impl SourceRules {
    /// Compiles the selected Crypto rules of the pack.
    pub fn prepare(ctx: &ScanContext) -> Result<SourceRules, PrepareError> {
        let mut rules = Vec::new();
        for loaded in ctx.rules.rules() {
            let Rule::Sast(rule) = &loaded.rule else {
                continue;
            };
            if loaded.meta.engine != EngineName::Crypto || !ctx.selected_rules.contains(&rule.id) {
                continue;
            }
            let Some(p) = &rule.pattern else { continue };
            let err = |e: String| {
                PrepareError::new(format!(
                    "rule `{}` ({}): {e}",
                    rule.id,
                    loaded.path.display()
                ))
            };
            let check = check_for(&rule.id).map_err(err)?;
            let pattern = PatternRule::compile(p)
                .and_then(|r| {
                    let mut conds = MetaCond::from_rule_all(rule);
                    conds.extend(check.conds.iter().cloned());
                    r.with_conditions(p, conds)
                })
                .map_err(|e| {
                    PrepareError::new(format!(
                        "rule `{}` ({}): {e}",
                        rule.id,
                        loaded.path.display()
                    ))
                })?;
            rules.push(CompiledRule {
                rule: rule.clone(),
                languages: rule_languages(rule),
                pattern,
                check,
            });
        }
        let formulas: Vec<_> = rules.iter().map(|r| r.pattern.required()).collect();
        let prefilter = Prefilter::new(&formulas).map_err(PrepareError::new)?;
        let needs_exprs = rules.iter().any(|r| r.pattern.needs_exprs());
        Ok(SourceRules {
            rules,
            prefilter,
            needs_exprs,
        })
    }
    /// True when the file's language has an extension the SAST layer parses.
    pub fn language_of(path: &str) -> Option<Language> {
        Language::from_path(Path::new(path))
    }
    pub fn scan(
        &self,
        ctx: &ScanContext,
        file: &FileInput,
        language: Language,
        engine_budget: &Budget,
        sink: &mut dyn Sink,
    ) -> Result<(), EngineError> {
        let path = file.meta.path.as_str();
        let src: &[u8] = &file.content;
        let present = self.prefilter.present(src);
        let candidates: Vec<&CompiledRule> = self
            .rules
            .iter()
            .filter(|r| r.languages.contains(&language) && r.pattern.required().satisfied(&present))
            .collect();
        if candidates.is_empty() {
            return Ok(());
        }
        let limit = ctx.settings.limits.taint_budget;
        let _guard = DeadlineGuard::new(limit);
        let warn = |sink: &mut dyn Sink, w: Option<bellu_scan_finding::Warning>| {
            if let Some(w) = w {
                sink.warning(w);
            }
        };
        let parsed = match parse(language, src) {
            Ok(f) => f,
            Err(ParseError::BudgetExceeded) => {
                warn(sink, budget_warning(path, limit));
                return Ok(());
            }
            Err(e) => return Err(EngineError::new(format!("{path}: {e}"))),
        };
        if parsed.has_error() {
            warn(sink, parse_error_warning(path));
        }
        let fctx = FileCtx::new(
            &parsed,
            src,
            self.needs_exprs && candidates.iter().any(|r| r.pattern.needs_exprs()),
        );
        if !fctx.complete() {
            warn(sink, budget_warning(path, limit));
            return Ok(());
        }
        let text = String::from_utf8_lossy(src);
        let lines = LineIndex::new(src);
        let mut inventory: Vec<(&CompiledRule, Hit)> = Vec::new();
        for rule in candidates {
            if engine_budget.expired() || expired() {
                warn(sink, budget_warning(path, limit));
                break;
            }
            let found = rule.pattern.find(&fctx);
            if expired() {
                warn(sink, budget_warning(path, limit));
                break;
            }
            for hit in hits(&found, &text, rule) {
                if rule.check.inventory {
                    inventory.push((rule, hit));
                } else {
                    emit(rule, &hit, language, &lines, &text, file, sink);
                }
            }
        }
        // Nested inventory calls: the outer call is reported, the inner is not.
        let spans: Vec<(usize, usize)> = inventory.iter().map(|(_, h)| (h.start, h.end)).collect();
        for (rule, hit) in &inventory {
            let nested = spans
                .iter()
                .any(|&(s, e)| s <= hit.start && hit.end <= e && (s, e) != (hit.start, hit.end));
            if !nested {
                emit(rule, hit, language, &lines, &text, file, sink);
            }
        }
        Ok(())
    }
}
/// A match that passed every check.
struct Hit {
    start: usize,
    end: usize,
    /// Extra sentence for the description, or the inventory algorithm.
    detail: Option<String>,
    call: String,
    bindings: Bindings,
}
fn hits(found: &[Match], text: &str, rule: &CompiledRule) -> Vec<Hit> {
    let mut seen: BTreeSet<(usize, usize)> = BTreeSet::new();
    let mut out = Vec::new();
    for m in found {
        if !seen.insert((m.start, m.end)) {
            continue;
        }
        let Some(call) = text.get(m.start..m.end) else {
            continue;
        };
        let detail = match rule.check.custom {
            None => None,
            Some(Custom::FileNamesRsa) => {
                // `RSAKeyGenParameterSpec` names RSA itself.
                if !call.contains("RSAKeyGenParameterSpec") && !text.contains("\"RSA") {
                    continue;
                }
                None
            }
            Some(Custom::JsRsaOptions) => {
                if !js_small_rsa(call) {
                    continue;
                }
                None
            }
            Some(Custom::JavaTransformation) => {
                let Some(arg) = m.bindings.get("$TRANSFORMATION") else {
                    continue;
                };
                let Some(value) = fold_string(arg, text) else {
                    continue;
                };
                let Some(w) = weak_transformation(&value) else {
                    continue;
                };
                Some(format!("Transformation \"{value}\": {}.", w.describe()))
            }
        };
        out.push(Hit {
            start: m.start,
            end: m.end,
            detail,
            call: call.to_owned(),
            bindings: m.bindings.clone(),
        });
    }
    out
}
fn js_small_rsa(call: &str) -> bool {
    let Ok(first) = Regex::new(r#"^[\w.]+\s*\(\s*["'`]rsa["'`]"#) else {
        return false;
    };
    let Ok(size) = Regex::new(r"modulusLength\s*:\s*([0-9_]+)") else {
        return false;
    };
    first.is_match(call)
        && size
            .captures(call)
            .and_then(|c| bellu_scan_sast::parse_number(c.get(1).map_or("", |m| m.as_str())))
            .is_some_and(|n| n < 2048.0)
}
/// Byte offsets of line starts.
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
    fn line_of(&self, offset: usize) -> u32 {
        let i = self.0.partition_point(|s| *s <= offset);
        u32::try_from(i.max(1)).unwrap_or(u32::MAX)
    }
}
/// The message with each `$VAR` replaced by its bound text, longest names
/// first (the same rule the SAST engine applies).
fn render(message: &str, b: &Bindings) -> String {
    let mut names: Vec<&String> = b.keys().collect();
    names.sort_by_key(|n| std::cmp::Reverse(n.len()));
    let mut out = message.to_owned();
    for n in names {
        out = out.replace(n.as_str(), &b[n]);
    }
    out
}
fn emit(
    rule: &CompiledRule,
    hit: &Hit,
    language: Language,
    lines: &LineIndex,
    text: &str,
    file: &FileInput,
    sink: &mut dyn Sink,
) {
    let r = &rule.rule;
    let start_line = lines.line_of(hit.start);
    let end_line = lines.line_of(hit.end.saturating_sub(1).max(hit.start));
    let Ok(range) = LineRange::new(start_line, end_line) else {
        return;
    };
    let line_text = text
        .lines()
        .nth(start_line as usize - 1)
        .unwrap_or("")
        .trim()
        .to_owned();
    let mut description = render(&r.message, &hit.bindings);
    let mut evidence = line_text;
    if rule.check.inventory {
        let algo = inventory_algorithm(&hit.call).map_or("public-key", |a| a.name);
        let size = key_size_in(&hit.call);
        let guidance = bellu_scan_finding::cnsa2_guidance(algo).unwrap_or("It is not in CNSA 2.0");
        description = format!(
            "{algo} is used here. It is a public-key algorithm that a quantum computer can break. Listed for cryptographic inventory. {guidance}."
        );
        evidence = match size {
            Some(n) => format!("{algo}, {n} bits: {evidence}"),
            None => format!("{algo}: {evidence}"),
        };
    } else if let Some(d) = &hit.detail {
        description = format!("{description} {d}");
    }
    let mut tags: BTreeSet<String> = r.cwe.iter().map(|c| c.as_str().to_owned()).collect();
    tags.extend(r.owasp.iter().map(|o| o.as_str().to_owned()));
    tags.extend(r.tags.iter().cloned());
    tags.insert("crypto".to_owned());
    if rule.check.inventory {
        tags.insert("pqc-inventory".to_owned());
        // Machine-readable form of the evidence, read by `--format cbom`.
        if let Some(a) = inventory_algorithm(&hit.call) {
            tags.insert(format!("{ALGORITHM_TAG_PREFIX}{}", a.name));
        }
        if let Some(n) = key_size_in(&hit.call) {
            tags.insert(format!("{KEY_BITS_TAG_PREFIX}{n}"));
        }
    }
    let finding = NewFinding {
        rule_id: r.id.clone(),
        title: r.title.clone().unwrap_or_else(|| r.id.clone()),
        description,
        severity: r.severity,
        file: file.meta.path.clone(),
        lines: range,
        evidence,
        fingerprint: FingerprintSource::Snippet(&hit.call),
        tags: tags.into_iter().collect(),
        engines: vec![EngineName::Crypto],
        resolution: r.resolution.clone(),
        details: Details::Code(CodeDetails {
            language: language.rule_name().to_owned(),
            cwe: r
                .cwe
                .first()
                .map(|c| c.as_str().to_owned())
                .unwrap_or_default(),
            trace: Vec::new(),
            context: None,
            fix: None,
        }),
    };
    if let Ok(f) = Finding::new(finding) {
        sink.finding(f.into());
    }
}
