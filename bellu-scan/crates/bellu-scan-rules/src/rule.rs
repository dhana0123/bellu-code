//! The rule model shared by all formats: ID rules, common metadata,
//! examples, YAML parsing with validation, and the canonical serializer.

use std::path::Path;

use serde::{Deserialize, Serialize};

use bellu_scan_finding::{Engine, Kind, Severity};

use crate::error::{RuleError, RuleErrorKind};
use crate::rego::RegoRule;
use crate::sast::{Language, SastRule};
use crate::secrets::SecretsRule;
use crate::yaml;

/// The only accepted `source` value (Requirement 37.4).
pub const RULE_SOURCE: &str = "bellu-code-team";

/// Longest rule ID accepted.
pub const MAX_ID_LEN: usize = 128;

/// Largest rule file read, in bytes.
pub const MAX_RULE_FILE_BYTES: usize = 1 << 20;

pub(crate) fn is_default<T: Default + PartialEq>(v: &T) -> bool {
    *v == T::default()
}

/// Positive examples must match, negative examples must not.
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct Examples {
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub positive: Vec<String>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub negative: Vec<String>,
    /// SAST rules with a `fix`: source before and after applying the fixes
    /// of the rule's matches (task 21.51).
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub fixed: Vec<FixedExample>,
}
/// One `fix` example: applying the rule's fixes to `from` gives `to`.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct FixedExample {
    pub from: String,
    pub to: String,
}

/// One rule of any format.
#[derive(Debug, Clone, PartialEq)]
pub enum Rule {
    Secrets(SecretsRule),
    Sast(SastRule),
    Rego(RegoRule),
}

/// Metadata common to every rule format.
#[derive(Debug, Clone, PartialEq)]
pub struct RuleMeta {
    pub id: String,
    pub title: Option<String>,
    /// Finding message (SAST), or description (secrets, Rego).
    pub message: String,
    pub severity: Severity,
    pub cwe: Vec<String>,
    pub owasp: Vec<String>,
    pub tags: Vec<String>,
    /// Empty for rules that are not language specific.
    pub languages: Vec<Language>,
    pub author: String,
    pub source: String,
    pub resolution: Option<String>,
    pub engine: Engine,
    pub kind: Kind,
}

impl Rule {
    pub fn id(&self) -> &str {
        match self {
            Rule::Secrets(r) => &r.id,
            Rule::Sast(r) => &r.id,
            Rule::Rego(r) => &r.meta.id,
        }
    }

    /// The Engine that runs this rule, from the first segment of its ID.
    pub fn engine(&self) -> Engine {
        id_engine(self.id()).expect("rule IDs are validated at load time")
    }

    pub fn meta(&self) -> RuleMeta {
        let engine = self.engine();
        match self {
            Rule::Secrets(r) => RuleMeta {
                id: r.id.clone(),
                title: Some(r.title.clone()),
                message: r.description.clone().unwrap_or_else(|| r.title.clone()),
                severity: r.severity,
                cwe: Vec::new(),
                owasp: Vec::new(),
                tags: r.tags.clone(),
                languages: Vec::new(),
                author: r.author.clone(),
                source: r.source.clone(),
                resolution: r.resolution.clone(),
                engine,
                kind: Kind::Secret,
            },
            Rule::Sast(r) => RuleMeta {
                id: r.id.clone(),
                title: r.title.clone(),
                message: r.message.clone(),
                severity: r.severity,
                cwe: r.cwe.iter().map(|c| c.as_str().to_owned()).collect(),
                owasp: r.owasp.iter().map(|c| c.as_str().to_owned()).collect(),
                tags: r.tags.clone(),
                languages: r.languages.clone(),
                author: r.author.clone(),
                source: r.source.clone(),
                resolution: r.resolution.clone(),
                engine,
                kind: Kind::Code,
            },
            Rule::Rego(r) => RuleMeta {
                id: r.meta.id.clone(),
                title: r.title.clone(),
                message: r.meta.description.clone(),
                severity: r.meta.severity,
                cwe: Vec::new(),
                owasp: Vec::new(),
                tags: r.meta.compliance.clone(),
                languages: Vec::new(),
                author: r.meta.author.clone(),
                source: r.meta.source.clone(),
                resolution: Some(r.meta.resolution.clone()),
                engine,
                kind: r.meta.kind,
            },
        }
    }

    /// Examples of a YAML rule; `None` for Rego rules, which use fixtures.
    pub fn examples(&self) -> Option<&Examples> {
        match self {
            Rule::Secrets(r) => Some(&r.examples),
            Rule::Sast(r) => Some(&r.examples),
            Rule::Rego(_) => None,
        }
    }

    /// Canonical YAML of a YAML rule: keys sorted at every level, absent
    /// options and empty lists left out, pattern nodes as one-key mappings.
    /// `parse(to_canonical_yaml(r)) == r` (Requirement 17.12). `None` for
    /// Rego rules, whose source text is the canonical form.
    pub fn to_canonical_yaml(&self) -> Option<String> {
        let json = match self {
            Rule::Secrets(r) => serde_json::to_value(r),
            Rule::Sast(r) => serde_json::to_value(r),
            Rule::Rego(_) => return None,
        }
        .expect("rule types serialize to JSON");
        let yaml = sorted_yaml(json);
        Some(serde_yaml_ng::to_string(&yaml).expect("YAML values serialize"))
    }
}

/// Converts JSON to YAML with mapping keys sorted, independent of the
/// key order that `serde_json` keeps.
fn sorted_yaml(v: serde_json::Value) -> serde_yaml_ng::Value {
    use serde_json::Value as J;
    use serde_yaml_ng::Value as Y;
    match v {
        J::Null => Y::Null,
        J::Bool(b) => Y::Bool(b),
        J::Number(n) => {
            if let Some(u) = n.as_u64() {
                Y::Number(u.into())
            } else if let Some(i) = n.as_i64() {
                Y::Number(i.into())
            } else {
                Y::Number(n.as_f64().unwrap_or(0.0).into())
            }
        }
        J::String(s) => Y::String(s),
        J::Array(a) => Y::Sequence(a.into_iter().map(sorted_yaml).collect()),
        J::Object(o) => {
            let mut entries: Vec<(String, J)> = o.into_iter().collect();
            entries.sort_by(|a, b| a.0.cmp(&b.0));
            let mut m = serde_yaml_ng::Mapping::new();
            for (k, v) in entries {
                m.insert(Y::String(k), sorted_yaml(v));
            }
            Y::Mapping(m)
        }
    }
}

/// The Engine named by the first segment of a rule ID.
pub fn id_engine(id: &str) -> Option<Engine> {
    match id.split('.').next()? {
        "secrets" => Some(Engine::Secrets),
        "code" => Some(Engine::Code),
        "crypto" => Some(Engine::Crypto),
        "ai" => Some(Engine::Ai),
        "iac" => Some(Engine::Iac),
        _ => None,
    }
}

/// Rule ID syntax: two or more `.`-separated segments of lower-case ASCII
/// letters, digits, `-` and `_`, each starting with a letter or digit; the
/// first segment names the Engine (`secrets`, `code`, `crypto`, `ai`, `iac`).
pub fn check_id(id: &str) -> Result<Engine, String> {
    if id.len() > MAX_ID_LEN {
        return Err(format!("rule ID is longer than {MAX_ID_LEN} characters"));
    }
    let segs: Vec<&str> = id.split('.').collect();
    let seg_ok = |s: &&str| {
        s.bytes()
            .next()
            .is_some_and(|b| b.is_ascii_lowercase() || b.is_ascii_digit())
            && s.bytes()
                .all(|b| b.is_ascii_lowercase() || b.is_ascii_digit() || b == b'-' || b == b'_')
    };
    if segs.len() < 2 || !segs.iter().all(seg_ok) {
        return Err(format!(
            "`{id}` is not a rule ID (expected `<engine>.<name>[.<name>...]` in lower case)"
        ));
    }
    id_engine(id).ok_or_else(|| {
        format!("`{id}` must start with secrets., code., crypto., ai. or iac. to name its Engine")
    })
}

/// Options for checks that `bellu-scan rules test` reports itself.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct CheckOptions {
    /// Require at least one positive and one negative example on YAML rules
    /// (Requirements 8.8, 17.5). The `rules test` harness turns this off and
    /// reports the rule as invalid with exit code 1 instead (Req 10.6).
    pub require_examples: bool,
}

impl Default for CheckOptions {
    fn default() -> Self {
        CheckOptions {
            require_examples: true,
        }
    }
}

/// Parses and validates one YAML rule file. All problems found after the
/// schema check are returned together.
pub fn parse_yaml_rule(
    text: &str,
    path: &Path,
    opts: CheckOptions,
) -> Result<Rule, Vec<RuleError>> {
    let value = yaml::parse_value(text, path, 0).map_err(|e| vec![*e])?;
    let one = |e: RuleError| vec![e];
    let map = value.as_mapping().ok_or_else(|| {
        one(RuleError::new(
            RuleErrorKind::InvalidValue,
            path,
            "a rule file holds one YAML mapping",
        )
        .at(Some(1)))
    })?;
    let id_line = yaml::top_key_line(text, "id");
    let Some(id_value) = map.get("id") else {
        return Err(one(RuleError::new(
            RuleErrorKind::MissingField,
            path,
            "missing field `id`",
        )
        .key("id")
        .at(Some(1))));
    };
    let Some(id) = id_value.as_str() else {
        return Err(one(RuleError::new(
            RuleErrorKind::InvalidValue,
            path,
            "`id` must be a string",
        )
        .key("id")
        .at(id_line)));
    };
    let engine = check_id(id).map_err(|m| {
        one(RuleError::new(RuleErrorKind::InvalidValue, path, m)
            .key("id")
            .at(id_line))
    })?;
    let tag = |e: Box<RuleError>| vec![(*e).rule(Some(id))];
    let rule = match engine {
        Engine::Secrets => Rule::Secrets(yaml::parse_typed(text, path, 0).map_err(tag)?),
        Engine::Code | Engine::Crypto | Engine::Ai => {
            Rule::Sast(yaml::parse_typed(text, path, 0).map_err(tag)?)
        }
        _ => {
            return Err(one(RuleError::new(
                RuleErrorKind::InvalidValue,
                path,
                format!("{engine} rules are Rego files (`.rego`), not YAML"),
            )
            .key("id")
            .at(id_line)
            .rule(Some(id))));
        }
    };
    let mut problems = match &rule {
        Rule::Secrets(r) => r.check(),
        Rule::Sast(r) => r.check(),
        Rule::Rego(_) => Vec::new(),
    };
    problems.extend(common_checks(&rule, opts));
    if problems.is_empty() {
        return Ok(rule);
    }
    Err(problems
        .into_iter()
        .map(|(key, kind, msg)| {
            RuleError::new(kind, path, msg)
                .key(key)
                .at(yaml::top_key_line(text, key))
                .rule(Some(id))
        })
        .collect())
}

/// Provenance and example checks shared by all YAML rules.
pub(crate) fn common_checks(
    rule: &Rule,
    opts: CheckOptions,
) -> Vec<(&'static str, RuleErrorKind, String)> {
    let mut out = provenance(rule);
    if opts.require_examples
        && let Some(ex) = rule.examples()
    {
        if ex.positive.is_empty() {
            out.push((
                "examples",
                RuleErrorKind::MissingExample,
                "the rule needs at least one positive example".into(),
            ));
        }
        if ex.negative.is_empty() {
            out.push((
                "examples",
                RuleErrorKind::MissingExample,
                "the rule needs at least one negative example".into(),
            ));
        }
    }
    out
}

/// `author` must be set and `source` must be `bellu-code-team` (Req 37.4, 37.5).
pub(crate) fn provenance(rule: &Rule) -> Vec<(&'static str, RuleErrorKind, String)> {
    let (author, source) = match rule {
        Rule::Secrets(r) => (&r.author, &r.source),
        Rule::Sast(r) => (&r.author, &r.source),
        Rule::Rego(r) => (&r.meta.author, &r.meta.source),
    };
    let mut out = Vec::new();
    if author.trim().is_empty() {
        out.push((
            "author",
            RuleErrorKind::MissingProvenance,
            "the rule has no `author`".to_owned(),
        ));
    }
    if source.is_empty() {
        out.push((
            "source",
            RuleErrorKind::MissingProvenance,
            format!("the rule has no `source`; set `source: {RULE_SOURCE}`"),
        ));
    } else if source != RULE_SOURCE {
        out.push((
            "source",
            RuleErrorKind::MissingProvenance,
            format!("`source` is `{source}`; only `{RULE_SOURCE}` rules are loaded"),
        ));
    }
    out
}
