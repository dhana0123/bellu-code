//! The `--compliance` table (Req 25.3).
//!
//! For one framework the table has a row per control that at least one
//! selected rule maps to. `pass` counts the selected rules of the control
//! that reported no Finding; `fail` counts those with at least one reported
//! Finding. A rule is counted once per control, however many Findings it has.
use std::collections::{BTreeMap, BTreeSet};

use bellu_scan_finding::Finding;
use bellu_scan_rules::Framework;

/// A selected rule and the control tags it maps to.
#[derive(Debug, Clone)]
pub struct MappedRule {
    pub id: String,
    pub tags: Vec<String>,
}

/// One row of the table.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ControlRow {
    pub control: String,
    pub pass: usize,
    pub fail: usize,
}

/// Counts pass and fail per control of `framework`. Rows are sorted by
/// control id, numbers in numeric order (`2.2` before `10.1`).
pub fn compliance_rows(
    framework: Framework,
    rules: &[MappedRule],
    findings: &[Finding],
) -> Vec<ControlRow> {
    let failing: BTreeSet<&str> = findings.iter().map(Finding::rule_id).collect();
    let mut per_control: BTreeMap<ControlKey, (String, BTreeSet<&str>)> = BTreeMap::new();
    for rule in rules {
        for tag in &rule.tags {
            if let Some((f, control)) = Framework::split_tag(tag)
                && f == framework
            {
                per_control
                    .entry(ControlKey::new(control))
                    .or_insert_with(|| (control.to_owned(), BTreeSet::new()))
                    .1
                    .insert(rule.id.as_str());
            }
        }
    }
    per_control
        .into_values()
        .map(|(control, ids)| {
            let fail = ids.iter().filter(|id| failing.contains(**id)).count();
            ControlRow {
                control,
                pass: ids.len() - fail,
                fail,
            }
        })
        .collect()
}

/// Renders the table as text, starting with a blank line so it follows the
/// normal output.
pub fn render_compliance(framework: Framework, rows: &[ControlRow]) -> String {
    let mut out = format!("\nCompliance: {}\n", framework.tag_prefix());
    if rows.is_empty() {
        out.push_str("No selected rule maps to a control of this framework.\n");
        return out;
    }
    let width = rows
        .iter()
        .map(|r| r.control.len())
        .max()
        .unwrap_or(0)
        .max("CONTROL".len());
    out.push_str(&format!(
        "{:<width$}  {:>5}  {:>5}\n",
        "CONTROL", "PASS", "FAIL"
    ));
    for r in rows {
        out.push_str(&format!(
            "{:<width$}  {:>5}  {:>5}\n",
            r.control, r.pass, r.fail
        ));
    }
    out
}

/// Sort key: dot or dash separated parts, digits compared as numbers.
#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord)]
struct ControlKey(Vec<(u8, u64, String)>);

impl ControlKey {
    fn new(control: &str) -> Self {
        ControlKey(
            control
                .split(['.', '-', '_'])
                .map(|p| match p.parse::<u64>() {
                    Ok(n) => (0, n, String::new()),
                    Err(_) => (1, 0, p.to_owned()),
                })
                .collect(),
        )
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use bellu_scan_finding::{
        Details, Engine, FingerprintSource, LineRange, MisconfigurationDetails, NewFinding,
        RelPath, Severity,
    };

    fn finding(rule: &str) -> Finding {
        Finding::new(NewFinding {
            rule_id: rule.to_owned(),
            title: "t".to_owned(),
            description: "d".to_owned(),
            severity: Severity::High,
            file: RelPath::parse("a.tf").unwrap(),
            lines: LineRange::new(1, 1).unwrap(),
            evidence: "e".to_owned(),
            fingerprint: FingerprintSource::Snippet("e"),
            tags: Vec::new(),
            engines: vec![Engine::Iac],
            resolution: None,
            details: Details::Misconfiguration(MisconfigurationDetails {
                resource: None,
                resolution: "r".to_owned(),
            }),
        })
        .unwrap()
    }

    fn rule(id: &str, tags: &[&str]) -> MappedRule {
        MappedRule {
            id: id.to_owned(),
            tags: tags.iter().map(|t| (*t).to_owned()).collect(),
        }
    }

    #[test]
    fn counts_rules_once_per_control_and_orders_numerically() {
        let rules = [
            rule("iac.a", &["PCI-DSS:10.2", "PCI-DSS:2.2", "SOC2:CC6.1"]),
            rule("iac.b", &["PCI-DSS:2.2"]),
            rule("iac.c", &["NIST-800-53:AC-6"]),
        ];
        let findings = [finding("iac.a"), finding("iac.a")];
        let rows = compliance_rows(Framework::PciDss, &rules, &findings);
        assert_eq!(
            rows,
            vec![
                ControlRow {
                    control: "2.2".into(),
                    pass: 1,
                    fail: 1
                },
                ControlRow {
                    control: "10.2".into(),
                    pass: 0,
                    fail: 1
                },
            ]
        );
    }

    #[test]
    fn framework_without_mapped_rules_gives_a_note() {
        let text = render_compliance(Framework::Soc2, &[]);
        assert!(text.contains("Compliance: SOC2"), "{text}");
        assert!(text.contains("No selected rule"), "{text}");
    }
}
