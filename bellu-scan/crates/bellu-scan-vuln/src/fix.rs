//! `--fix-suggestions` (Req 16.11): the lockfile edit that moves each
//! vulnerable package to its lowest fixed version.
//!
//! Nothing is edited. The suggestion is text for the user, one entry per
//! (lockfile, package). The target is the lowest version that fixes every
//! advisory that has a fix: the highest of the per-advisory lowest fixed
//! versions, compared with the package's own version scheme.
use crate::engine::{RULE_ID, package_target};
use crate::version::{Scheme, Version};
use bellu_scan_finding::{Details, Finding, Package};
use std::collections::{BTreeMap, BTreeSet};
/// One lockfile edit.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct FixSuggestion {
    /// The lockfile (or manifest) the package was read from.
    pub file: String,
    pub name: String,
    pub ecosystem: String,
    pub from: String,
    /// The lowest version that fixes every fixable advisory; `None` when no
    /// advisory has a fixed version.
    pub to: Option<String>,
    /// Advisory ids the target version fixes.
    pub fixes: Vec<String>,
    /// Advisory ids that stay open at the target: no fixed version known.
    pub unfixed: Vec<String>,
}
/// The suggestions for the vulnerability findings of a report, ordered by
/// file, package name and version. Findings of other kinds and the
/// deprecated and end-of-life findings are skipped.
pub fn suggest_fixes(findings: &[Finding], packages: &[Package]) -> Vec<FixSuggestion> {
    let by_purl: BTreeMap<&str, &Package> = packages.iter().map(|p| (p.purl.as_str(), p)).collect();
    // (file, purl) -> (advisory id, fixed version)
    let mut groups: BTreeMap<(String, String), Vec<(String, String)>> = BTreeMap::new();
    for f in findings {
        if f.rule_id() != RULE_ID {
            continue;
        }
        let Details::Vulnerability(d) = f.details() else {
            continue;
        };
        groups
            .entry((f.file().to_string(), d.purl.clone()))
            .or_default()
            .push((d.advisory_id.clone(), d.fixed_version.clone()));
    }
    let mut out = Vec::new();
    for ((file, purl), advisories) in groups {
        let pkg = by_purl.get(purl.as_str());
        let (name, ecosystem, from) = match pkg {
            Some(p) => (p.name.clone(), p.ecosystem.clone(), p.version.clone()),
            None => (purl.clone(), String::new(), String::new()),
        };
        let scheme = pkg
            .and_then(|p| package_target(p).ok())
            .and_then(|(eco, _)| Scheme::for_ecosystem(&eco));
        let mut best: Option<(Version, String)> = None;
        let mut fixes = BTreeSet::new();
        let mut unfixed = BTreeSet::new();
        let mut rank_failed = false;
        for (id, fixed) in &advisories {
            if fixed.is_empty() {
                unfixed.insert(id.clone());
                continue;
            }
            fixes.insert(id.clone());
            match scheme.and_then(|s| s.parse(fixed).ok()) {
                Some(v) => {
                    if best.as_ref().is_none_or(|(b, _)| v.cmp_to_bound(b).is_gt()) {
                        best = Some((v, fixed.clone()));
                    }
                }
                None => rank_failed = true,
            }
        }
        // Without a way to order the versions no single target is certain.
        let to = if rank_failed && best.is_none() {
            advisories
                .iter()
                .map(|(_, f)| f)
                .find(|f| !f.is_empty())
                .cloned()
        } else {
            best.map(|(_, s)| s)
        };
        if to.is_none() {
            fixes.clear();
        }
        out.push(FixSuggestion {
            file,
            name,
            ecosystem,
            from,
            to,
            fixes: fixes.into_iter().collect(),
            unfixed: unfixed.into_iter().collect(),
        });
    }
    out.sort_by(|a, b| (&a.file, &a.name, &a.from).cmp(&(&b.file, &b.name, &b.from)));
    out
}
/// The text printed for `--fix-suggestions`, as diff-style lines.
pub fn render_fix_suggestions(list: &[FixSuggestion]) -> String {
    if list.is_empty() {
        return "Fix suggestions: no vulnerable packages.\n".to_owned();
    }
    let mut s = String::from("Fix suggestions (edits to apply with your package manager):\n");
    let mut file = "";
    for f in list {
        if f.file != file {
            s.push_str(&format!("{}\n", f.file));
            file = &f.file;
        }
        if let Some(to) = &f.to {
            s.push_str(&format!("  - {} {}\n", f.name, f.from));
            s.push_str(&format!(
                "  + {} {}   # fixes {}\n",
                f.name,
                to,
                f.fixes.join(", ")
            ));
        }
        if !f.unfixed.is_empty() {
            s.push_str(&format!(
                "  ! {} {}: no fixed version known for {}\n",
                f.name,
                f.from,
                f.unfixed.join(", ")
            ));
        }
    }
    s.push_str("bellu-scan does not edit files; lockfile checksums change with the edit.\n");
    s
}
