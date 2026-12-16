//! Property test for compliance counts and control tags (Property 73).
use std::collections::{BTreeMap, BTreeSet};

use bellu_scan_core::{MappedRule, compliance_rows, render_compliance};
use bellu_scan_finding::{
    Details, Engine, Finding, FingerprintSource, LineRange, MisconfigurationDetails, NewFinding,
    RelPath, Severity,
};
use bellu_scan_rules::{Framework, check_control_tag};
use proptest::prelude::*;

const PREFIXES: [&str; 5] = ["CIS", "NIST-800-53", "PCI-DSS", "SOC2", "HIPAA"];
const CONTROLS: [&str; 8] = [
    "1.1",
    "2.2",
    "10.1",
    "10.2",
    "CC6.1",
    "AC-6",
    "K8S-5.2.1",
    "K8S-5.10",
];
/// Strings that are not a valid control id.
const BAD_CONTROLS: [&str; 4] = ["", "a b", "x:y", "6/5"];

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

fn tag() -> impl Strategy<Value = String> {
    (
        0usize..PREFIXES.len(),
        prop_oneof![
            8 => prop::sample::select(CONTROLS.to_vec()),
            1 => prop::sample::select(BAD_CONTROLS.to_vec()),
        ],
    )
        .prop_map(|(p, c)| format!("{}:{c}", PREFIXES[p]))
}

/// The sort order the table promises: digit runs compare as numbers.
fn key(control: &str) -> Vec<(u8, u64, String)> {
    control
        .split(['.', '-', '_'])
        .map(|p| match p.parse::<u64>() {
            Ok(n) => (0, n, String::new()),
            Err(_) => (1, 0, p.to_owned()),
        })
        .collect()
}

fn framework() -> impl Strategy<Value = Framework> {
    prop::sample::select(Framework::ALL.to_vec())
}

proptest! {
    #![proptest_config(ProptestConfig::with_cases(300))]

    // Feature: bellu-scan, Property 73: Compliance counts and tags
    /// **Validates: Requirements 25.1, 25.2, 25.3, 25.6**
    #[test]
    fn prop73_compliance_counts_and_tags(
        framework in framework(),
        tags in prop::collection::vec(prop::collection::vec(tag(), 0..5), 0..9),
        failing in prop::collection::vec((0usize..10, 1usize..4), 0..8),
    ) {
        let rules: Vec<MappedRule> = tags
            .iter()
            .enumerate()
            .map(|(i, t)| MappedRule { id: format!("iac.r{i}"), tags: t.clone() })
            .collect();
        let findings: Vec<Finding> = failing
            .iter()
            .flat_map(|(r, n)| (0..*n).map(move |_| finding(&format!("iac.r{r}"))))
            .collect();
        let failing_ids: BTreeSet<String> =
            failing.iter().map(|(r, _)| format!("iac.r{r}")).collect();

        // The model: control -> the selected rules that carry the tag.
        let mut model: BTreeMap<String, BTreeSet<String>> = BTreeMap::new();
        for r in &rules {
            for t in &r.tags {
                let Some((prefix, control)) = t.split_once(':') else { continue };
                let valid = !control.is_empty()
                    && control.chars().all(|c| c.is_ascii_alphanumeric() || ".-_".contains(c));
                if prefix == framework.tag_prefix() && valid {
                    model.entry(control.to_owned()).or_default().insert(r.id.clone());
                }
            }
        }

        let rows = compliance_rows(framework, &rules, &findings);

        // One row per mapped control, each control once, in numeric order.
        let controls: Vec<&str> = rows.iter().map(|r| r.control.as_str()).collect();
        let unique: BTreeSet<&str> = controls.iter().copied().collect();
        prop_assert_eq!(unique.len(), controls.len());
        let want_controls: BTreeSet<&str> = model.keys().map(String::as_str).collect();
        prop_assert_eq!(&unique, &want_controls);
        prop_assert!(rows.windows(2).all(|w| key(&w[0].control) < key(&w[1].control)));

        // pass + fail is the number of rules of the control; fail is the
        // number of those with a reported Finding, however many it has.
        for row in &rows {
            let ids = &model[&row.control];
            let fail = ids.iter().filter(|id| failing_ids.contains(*id)).count();
            prop_assert_eq!(row.fail, fail, "{}", &row.control);
            prop_assert_eq!(row.pass + row.fail, ids.len(), "{}", &row.control);
        }

        // The rendered table has one line of three columns per row.
        let text = render_compliance(framework, &rows);
        prop_assert!(text.starts_with('\n'));
        let header = format!("Compliance: {}", framework.tag_prefix());
        prop_assert!(text.contains(&header));
        if rows.is_empty() {
            prop_assert!(text.contains("No selected rule"));
        } else {
            let lines: Vec<Vec<&str>> =
                text.lines().skip(2).map(|l| l.split_whitespace().collect()).collect();
            prop_assert_eq!(lines.len(), rows.len() + 1);
            prop_assert_eq!(&lines[0], &vec!["CONTROL", "PASS", "FAIL"]);
            for (line, row) in lines[1..].iter().zip(&rows) {
                prop_assert_eq!(
                    line.clone(),
                    vec![row.control.clone(), row.pass.to_string(), row.fail.to_string()]
                );
            }
        }
    }

    // Feature: bellu-scan, Property 73: Compliance counts and tags
    /// **Validates: Requirements 25.1, 25.2, 25.3, 25.6**
    #[test]
    fn prop73_control_tag_validation(
        prefix in prop_oneof![
            4 => prop::sample::select(PREFIXES.to_vec()).prop_map(str::to_owned),
            1 => "[A-Za-z0-9-]{0,6}",
        ],
        control in "[A-Za-z0-9._ :/\\-]{0,8}",
        no_colon in any::<bool>(),
    ) {
        let tag = if no_colon { prefix.clone() } else { format!("{prefix}:{control}") };
        let known = Framework::ALL.iter().find(|f| f.tag_prefix() == prefix);
        let valid_control = !control.is_empty()
            && control.chars().all(|c| c.is_ascii_alphanumeric() || ".-_".contains(c));
        let want = (!no_colon && valid_control).then_some(()).and(known);
        prop_assert_eq!(
            Framework::split_tag(&tag),
            want.map(|f| (*f, control.as_str())),
            "{}", &tag
        );
        prop_assert_eq!(check_control_tag(&tag).is_ok(), want.is_some());
        if let Err(message) = check_control_tag(&tag) {
            prop_assert!(message.contains(&tag));
        }
        for f in Framework::ALL {
            prop_assert_eq!(Framework::parse_flag(f.flag_value()), Some(f));
        }
    }
}
