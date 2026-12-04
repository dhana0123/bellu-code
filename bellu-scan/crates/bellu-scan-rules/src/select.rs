//! Rule selection by ID, tag, Engine and language (Requirements 1.11–1.14,
//! design Property 2).

use std::collections::BTreeSet;
use std::fmt;

use bellu_scan_finding::Engine;

use crate::pack::{LoadedRule, RulePack};
use crate::rule::RuleMeta;
use crate::sast::Language;

/// Which rules run. Empty lists and `None` sets do not filter.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct Selection {
    /// `--rules` / `rules.enable`: run only these IDs.
    pub enable: Vec<String>,
    /// `--exclude-rules` / `rules.disable`: never run these IDs. An ID in
    /// both lists is excluded (Req 1.13).
    pub disable: Vec<String>,
    /// Keep rules with at least one of these in `tags`, `cwe` or `owasp`.
    pub tags: Vec<String>,
    /// Keep rules run by one of these Engines.
    pub engines: Option<BTreeSet<Engine>>,
    /// Keep rules for one of these languages; rules that name no language
    /// (secrets, Rego) are kept.
    pub languages: Option<BTreeSet<Language>>,
}

/// IDs in `enable` or `disable` that match no loaded rule (Req 1.14).
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct SelectError {
    /// Sorted, distinct.
    pub unknown: Vec<String>,
}

impl fmt::Display for SelectError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(f, "unknown rule ID(s): {}", self.unknown.join(", "))
    }
}

impl std::error::Error for SelectError {}

impl RulePack {
    /// The rules that run: `(enable or all) \ disable`, then filtered by
    /// tag, Engine and language. Sorted by ID.
    pub fn select(&self, sel: &Selection) -> Result<Vec<&LoadedRule>, SelectError> {
        let unknown: BTreeSet<String> = sel
            .enable
            .iter()
            .chain(&sel.disable)
            .filter(|id| !self.is_known_id(id))
            .cloned()
            .collect();
        if !unknown.is_empty() {
            return Err(SelectError {
                unknown: unknown.into_iter().collect(),
            });
        }
        let (enable, disable) = id_sets(sel);
        Ok(self
            .rules()
            .iter()
            .filter(|r| {
                let id = r.meta.id.as_str();
                (enable.is_empty() || enable.contains(id)) && !disable.contains(id)
            })
            .filter(|r| {
                sel.tags.is_empty()
                    || r.meta
                        .tags
                        .iter()
                        .chain(&r.meta.cwe)
                        .chain(&r.meta.owasp)
                        .any(|t| sel.tags.contains(t))
            })
            .filter(|r| {
                sel.engines
                    .as_ref()
                    .is_none_or(|e| e.contains(&r.meta.engine))
            })
            .filter(|r| {
                sel.languages.as_ref().is_none_or(|langs| {
                    r.meta.languages.is_empty()
                        || r.meta.languages.iter().any(|l| langs.contains(l))
                })
            })
            .collect())
    }

    /// The registered built-in checks that run, selected like [`select`]
    /// (ID lists, tags and Engine). Languages do not apply to checks.
    ///
    /// [`select`]: RulePack::select
    pub fn select_checks(&self, sel: &Selection) -> Result<Vec<&RuleMeta>, SelectError> {
        // Same unknown-ID validation as `select`.
        self.select(&Selection {
            tags: Vec::new(),
            engines: None,
            languages: None,
            ..sel.clone()
        })?;
        let (enable, disable) = id_sets(sel);
        Ok(self
            .checks()
            .iter()
            .filter(|c| {
                let id = c.id.as_str();
                (enable.is_empty() || enable.contains(id)) && !disable.contains(id)
            })
            .filter(|c| {
                sel.tags.is_empty()
                    || c.tags
                        .iter()
                        .chain(&c.cwe)
                        .chain(&c.owasp)
                        .any(|t| sel.tags.contains(t))
            })
            .filter(|c| sel.engines.as_ref().is_none_or(|e| e.contains(&c.engine)))
            .collect())
    }
}

fn id_sets(sel: &Selection) -> (BTreeSet<&str>, BTreeSet<&str>) {
    (
        sel.enable.iter().map(String::as_str).collect(),
        sel.disable.iter().map(String::as_str).collect(),
    )
}
