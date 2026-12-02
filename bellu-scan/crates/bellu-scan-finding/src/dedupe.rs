//! Deduplication (Requirement 3.4–3.8) and output order (Requirement 2.15).

use std::cmp::{Ordering, Reverse};
use std::collections::BTreeMap;
use std::collections::btree_map::Entry;

use crate::finding::Finding;
use crate::kind::Kind;
use crate::location::RelPath;

/// Findings with equal keys are one Finding: same Kind, file, start_line,
/// end_line and evidence fingerprint. Rule id and Engine are not part of it.
#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Hash)]
pub struct DedupeKey {
    pub kind: Kind,
    pub file: RelPath,
    pub start_line: u32,
    pub end_line: u32,
    pub evidence_fingerprint: String,
}

impl DedupeKey {
    pub fn of(f: &Finding) -> Self {
        DedupeKey {
            kind: f.kind(),
            file: f.file().clone(),
            start_line: f.start_line(),
            end_line: f.end_line(),
            evidence_fingerprint: f.evidence_fingerprint().to_owned(),
        }
    }
}

/// Total order that picks the representative of a merge group: the Finding
/// whose non-merged fields are smallest, compared by `(rule_id, title)` and
/// then every other field that is not merged. Severity, tags and engines are
/// left out because the merge overwrites them, so the choice does not depend
/// on what has already been merged into a candidate.
fn representative_order(a: &Finding, b: &Finding) -> Ordering {
    a.rule_id()
        .cmp(b.rule_id())
        .then_with(|| a.title().cmp(b.title()))
        .then_with(|| a.stable_id().cmp(b.stable_id()))
        .then_with(|| a.description().cmp(b.description()))
        .then_with(|| a.evidence().cmp(b.evidence()))
        .then_with(|| a.resolution().cmp(&b.resolution()))
        .then_with(|| details_json(a).cmp(&details_json(b)))
}

fn details_json(f: &Finding) -> String {
    // Details holds only strings, numbers, booleans and lists; serializing
    // cannot fail. An empty string would only weaken the final tie-break.
    serde_json::to_string(f.details()).unwrap_or_default()
}

/// Merges Findings that share a [`DedupeKey`] into one Finding with the
/// highest Severity, the union of tags, and the sorted union of engines.
/// Other fields come from the representative (smallest `rule_id`, then
/// `title`, then the remaining fields), including its `stable_id`.
///
/// The merge is commutative, associative and idempotent, so the result is the
/// same for every input order and `dedupe(dedupe(x)) == dedupe(x)`. The output
/// is in key order; call [`sort_findings`] for the report order.
pub fn dedupe(findings: impl IntoIterator<Item = Finding>) -> Vec<Finding> {
    let mut groups: BTreeMap<DedupeKey, Finding> = BTreeMap::new();
    for f in findings {
        match groups.entry(DedupeKey::of(&f)) {
            Entry::Vacant(e) => {
                e.insert(f);
            }
            Entry::Occupied(mut e) => {
                let cur = e.get_mut();
                if representative_order(&f, cur) == Ordering::Less {
                    let mut f = f;
                    f.absorb(cur);
                    *cur = f;
                } else {
                    cur.absorb(&f);
                }
            }
        }
    }
    groups.into_values().collect()
}

/// Report order: Severity descending, then file, start_line and rule_id
/// ascending, with `stable_id` as the final tie-break so the order is total.
pub fn sort_findings(findings: &mut [Finding]) {
    findings.sort_by(output_order);
}

/// The comparison used by [`sort_findings`].
pub fn output_order(a: &Finding, b: &Finding) -> Ordering {
    let key = |f: &Finding| (Reverse(f.severity()), f.file().clone(), f.start_line());
    key(a)
        .cmp(&key(b))
        .then_with(|| a.rule_id().cmp(b.rule_id()))
        .then_with(|| a.stable_id().cmp(b.stable_id()))
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::details::{CodeDetails, Details, SecretDetails};
    use crate::finding::NewFinding;
    use crate::ids::FingerprintSource;
    use crate::kind::Engine;
    use crate::location::LineRange;
    use crate::severity::Severity;

    fn code(
        rule: &str,
        file: &str,
        line: u32,
        snippet: &str,
        sev: Severity,
        tags: &[&str],
        engine: Engine,
    ) -> Finding {
        Finding::new(NewFinding {
            rule_id: rule.into(),
            title: format!("title {rule}"),
            description: format!("desc {rule}"),
            severity: sev,
            file: RelPath::parse(file).unwrap(),
            lines: LineRange::line(line).unwrap(),
            evidence: snippet.into(),
            fingerprint: FingerprintSource::Snippet(snippet),
            tags: tags.iter().map(|t| (*t).to_owned()).collect(),
            engines: vec![engine],
            resolution: None,
            details: Details::Code(CodeDetails {
                language: "python".into(),
                cwe: "CWE-327".into(),
                trace: vec![],
                context: None,
                fix: None,
            }),
        })
        .unwrap()
    }

    fn secret(rule: &str, value: &str, sev: Severity) -> Finding {
        Finding::new(NewFinding {
            rule_id: rule.into(),
            title: "t".into(),
            description: format!("desc {rule}"),
            severity: sev,
            file: RelPath::parse(".env").unwrap(),
            lines: LineRange::line(3).unwrap(),
            evidence: format!("KEY={value}"),
            fingerprint: FingerprintSource::Secret(value),
            tags: vec![],
            engines: vec![Engine::Secrets],
            resolution: None,
            details: Details::Secret(SecretDetails {
                redacted: String::new(),
                verification: None,
                ..Default::default()
            }),
        })
        .unwrap()
    }

    fn sample() -> Vec<Finding> {
        vec![
            code(
                "crypto.md5",
                "a.py",
                4,
                "md5(x)",
                Severity::Medium,
                &["CWE-327"],
                Engine::Crypto,
            ),
            code(
                "code.weak-hash",
                "a.py",
                4,
                "  md5(x)\t",
                Severity::High,
                &["CWE-328", "CWE-327"],
                Engine::Code,
            ),
            code(
                "code.weak-hash",
                "a.py",
                9,
                "md5(x)",
                Severity::Low,
                &[],
                Engine::Code,
            ),
            code(
                "code.other",
                "b.py",
                4,
                "md5(x)",
                Severity::Low,
                &[],
                Engine::Code,
            ),
            secret("secrets.b", "AKIAIOSFODNN7EXAMPLE", Severity::High),
            secret("secrets.a", "AKIAIOSFODNN7EXAMPLE", Severity::Critical),
        ]
    }

    #[test]
    fn same_evidence_from_two_engines_merges() {
        let out = dedupe(sample());
        assert_eq!(out.len(), 4);
        let merged = out
            .iter()
            .find(|f| f.file().as_str() == "a.py" && f.start_line() == 4)
            .unwrap();
        assert_eq!(merged.severity(), Severity::High, "highest severity kept");
        let engines: Vec<_> = merged.engines().iter().map(|e| e.as_str()).collect();
        assert_eq!(engines, ["code", "crypto"], "alphabetical");
        let tags: Vec<_> = merged.tags().iter().map(String::as_str).collect();
        assert_eq!(tags, ["CWE-327", "CWE-328"], "union without duplicates");
        assert_eq!(
            merged.rule_id(),
            "code.weak-hash",
            "smallest rule_id is the representative"
        );
    }

    #[test]
    fn secrets_merge_on_value_not_rule() {
        let out = dedupe(sample());
        let s: Vec<_> = out.iter().filter(|f| f.kind() == Kind::Secret).collect();
        assert_eq!(s.len(), 1);
        assert_eq!(s[0].rule_id(), "secrets.a");
        assert_eq!(s[0].severity(), Severity::Critical);
    }

    #[test]
    fn different_line_file_or_kind_stays_separate() {
        let a = code("r", "a.py", 1, "x", Severity::Low, &[], Engine::Code);
        let b = code("r", "a.py", 2, "x", Severity::Low, &[], Engine::Code);
        let c = code("r", "c.py", 1, "x", Severity::Low, &[], Engine::Code);
        let d = code("r", "a.py", 1, "y", Severity::Low, &[], Engine::Code);
        assert_eq!(dedupe([a, b, c, d]).len(), 4);
    }

    #[test]
    fn dedupe_is_idempotent_and_order_independent() {
        let once = dedupe(sample());
        assert_eq!(dedupe(once.clone()), once);
        let mut rev = sample();
        rev.reverse();
        assert_eq!(dedupe(rev), once);
        let mut rot = sample();
        rot.rotate_left(2);
        assert_eq!(dedupe(rot), once);
        assert!(dedupe(Vec::new()).is_empty());
    }

    #[test]
    fn output_sort_order() {
        let mut v = vec![
            code("r.b", "b.py", 1, "1", Severity::High, &[], Engine::Code),
            code("r.a", "b.py", 1, "2", Severity::High, &[], Engine::Code),
            code("r.a", "a.py", 7, "3", Severity::High, &[], Engine::Code),
            code("r.a", "a.py", 2, "4", Severity::High, &[], Engine::Code),
            code("r.z", "z.py", 1, "5", Severity::Critical, &[], Engine::Code),
            code("r.a", "a.py", 1, "6", Severity::Info, &[], Engine::Code),
        ];
        sort_findings(&mut v);
        let got: Vec<_> = v
            .iter()
            .map(|f| {
                (
                    f.severity().as_str(),
                    f.file().as_str(),
                    f.start_line(),
                    f.rule_id(),
                )
            })
            .collect();
        assert_eq!(
            got,
            [
                ("critical", "z.py", 1, "r.z"),
                ("high", "a.py", 2, "r.a"),
                ("high", "a.py", 7, "r.a"),
                ("high", "b.py", 1, "r.a"),
                ("high", "b.py", 1, "r.b"),
                ("info", "a.py", 1, "r.a"),
            ]
        );
    }
}
