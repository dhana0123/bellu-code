//! Framework_Models: sources, sinks and sanitizers of a web framework
//! (Requirements 18.11, 18.12; design "SAST_Engine", `rules/frameworks/`).
//!
//! A model is a YAML file with a closed schema. A taint rule opts in with
//! `taint.frameworks: [<name>]`; [`FrameworkModel::apply`] then adds the
//! model's entries to the rule's own lists. Entries carry the CWE classes
//! they apply to, so an HTML escaper never cleans a SQL query: an entry with
//! no `cwe` applies to every rule, an entry with `cwe` applies to rules that
//! list one of them. Sinks must name their classes.

use std::path::Path;

use serde::{Deserialize, Serialize};

use crate::error::{RuleError, RuleErrorKind};
use crate::rule::{RULE_SOURCE, is_default};
use crate::sast::{Language, SastRule, TaintMatcher, check_framework_name, languages};
use crate::values::Cwe;
use crate::yaml;

/// One source, sink or sanitizer of a model.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct ModelEntry {
    /// Rule classes (CWE tags) the entry applies to; empty means all.
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub cwe: Vec<Cwe>,
    #[serde(rename = "match")]
    pub matcher: TaintMatcher,
}

impl ModelEntry {
    fn applies_to(&self, rule: &SastRule) -> bool {
        self.cwe.is_empty() || self.cwe.iter().any(|c| rule.cwe.contains(c))
    }
}

/// A Framework_Model file.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct FrameworkModel {
    /// Name used in `taint.frameworks`.
    pub framework: String,
    #[serde(deserialize_with = "languages")]
    pub languages: Vec<Language>,
    #[serde(default, skip_serializing_if = "is_default")]
    pub author: String,
    #[serde(default, skip_serializing_if = "is_default")]
    pub source: String,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub sources: Vec<ModelEntry>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub sinks: Vec<ModelEntry>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub sanitizers: Vec<ModelEntry>,
}

impl FrameworkModel {
    /// Cross-field checks run after the schema checks.
    fn check(&self) -> Vec<(&'static str, RuleErrorKind, String)> {
        let mut out = Vec::new();
        if let Err(e) = check_framework_name(&self.framework) {
            out.push(("framework", RuleErrorKind::InvalidValue, e));
        }
        if self.sources.is_empty() && self.sinks.is_empty() && self.sanitizers.is_empty() {
            out.push((
                "sources",
                RuleErrorKind::MissingField,
                "a model needs at least one of `sources`, `sinks`, `sanitizers`".to_owned(),
            ));
        }
        if self.sinks.iter().any(|s| s.cwe.is_empty()) {
            out.push((
                "sinks",
                RuleErrorKind::InvalidValue,
                "every sink names the `cwe` classes it is a sink for; a sink for all classes would flag unrelated rules".to_owned(),
            ));
        }
        if self.author.trim().is_empty() {
            out.push((
                "author",
                RuleErrorKind::MissingProvenance,
                "the model has no `author`".to_owned(),
            ));
        }
        if self.source != RULE_SOURCE {
            out.push((
                "source",
                RuleErrorKind::MissingProvenance,
                format!("set `source: {RULE_SOURCE}`"),
            ));
        }
        out
    }

    /// True when the model lists a language of the rule.
    pub fn serves(&self, rule: &SastRule) -> bool {
        rule.languages.iter().any(|l| self.languages.contains(l))
    }

    /// Adds the entries of this model that apply to `rule` to its taint
    /// section. An entry the rule already lists is not added again, so
    /// applying a model twice gives the same rule as applying it once. Does
    /// nothing for a rule without `taint`.
    pub fn apply(&self, rule: &mut SastRule) {
        let Some(mut spec) = rule.taint.take() else {
            return;
        };
        let add = |list: &mut Vec<TaintMatcher>, entries: &[ModelEntry]| {
            for e in entries.iter().filter(|e| e.applies_to(rule)) {
                if !list.contains(&e.matcher) {
                    list.push(e.matcher.clone());
                }
            }
        };
        add(&mut spec.sources, &self.sources);
        add(&mut spec.sinks, &self.sinks);
        add(&mut spec.sanitizers, &self.sanitizers);
        rule.taint = Some(spec);
    }
}

/// Parses and validates one Framework_Model file. A problem is an error
/// with the file path, line and key, and fails the load (exit code 2).
pub fn parse_framework(text: &str, path: &Path) -> Result<FrameworkModel, Vec<RuleError>> {
    yaml::parse_value(text, path, 0).map_err(|e| vec![*e])?;
    let model: FrameworkModel = yaml::parse_typed(text, path, 0).map_err(|e| vec![*e])?;
    let problems = model.check();
    if problems.is_empty() {
        return Ok(model);
    }
    Err(problems
        .into_iter()
        .map(|(key, kind, msg)| {
            RuleError::new(kind, path, msg)
                .key(key)
                .at(yaml::top_key_line(text, key).or(Some(1)))
        })
        .collect())
}
