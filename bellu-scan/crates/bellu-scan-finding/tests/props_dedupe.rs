//! Property tests for deduplication and CVSS bands (Requirement 3).
use std::collections::{BTreeMap, BTreeSet};

use bellu_scan_finding::{
    CodeDetails, DedupeKey, Details, Engine, Finding, FingerprintSource, LineRange, NewFinding,
    RelPath, SecretDetails, Severity, WARN_INVALID_CVSS, cvss_band, dedupe, severity_from_cvss,
};
use proptest::prelude::*;

const ENGINES: [Engine; 8] = [
    Engine::Ai,
    Engine::Code,
    Engine::Crypto,
    Engine::Iac,
    Engine::License,
    Engine::Sbom,
    Engine::Secrets,
    Engine::Vuln,
];
const SEVERITIES: [Severity; 5] = [
    Severity::Info,
    Severity::Low,
    Severity::Medium,
    Severity::High,
    Severity::Critical,
];
const TAGS: [&str; 6] = [
    "CWE-327",
    "CWE-328",
    "CWE-798",
    "A02:2021",
    "CVE-2024-0001",
    "owasp-a03",
];

/// What every member of a merge group shares (the DedupeKey inputs).
#[derive(Debug, Clone)]
struct Key {
    secret: bool,
    file: String,
    start: u32,
    len: u32,
    evidence: String,
}

/// What may differ between members of a group.
#[derive(Debug, Clone)]
struct Member {
    rule: String,
    severity: Severity,
    tags: Vec<String>,
    engines: Vec<Engine>,
    /// Extra whitespace around a code snippet; the fingerprint normalizes it.
    pad: bool,
}

fn key() -> impl Strategy<Value = Key> {
    (
        any::<bool>(),
        "[a-c]{1,2}(/[a-c]{1,2})?\\.py",
        1u32..50,
        0u32..3,
        "[a-z]{1,6}\\(x\\)|[A-Z0-9]{9,20}",
    )
        .prop_map(|(secret, file, start, len, evidence)| Key {
            secret,
            file,
            start,
            len,
            evidence,
        })
}

fn member() -> impl Strategy<Value = Member> {
    (
        "[a-c]\\.[a-c]{1,3}",
        prop::sample::select(SEVERITIES.to_vec()),
        prop::sample::subsequence(TAGS.to_vec(), 0..=3),
        prop::sample::subsequence(ENGINES.to_vec(), 1..=3),
        any::<bool>(),
    )
        .prop_map(|(rule, severity, tags, engines, pad)| Member {
            rule,
            severity,
            tags: tags.into_iter().map(str::to_owned).collect(),
            engines,
            pad,
        })
}

fn build(k: &Key, m: &Member) -> Finding {
    let lines = LineRange::new(k.start, k.start + k.len).unwrap();
    let file = RelPath::parse(&k.file).unwrap();
    let (evidence, details, snippet);
    let fingerprint = if k.secret {
        evidence = format!("KEY={}", k.evidence);
        details = Details::Secret(SecretDetails {
            redacted: String::new(),
            verification: None,
            ..Default::default()
        });
        FingerprintSource::Secret(&k.evidence)
    } else {
        snippet = if m.pad {
            format!("  {}\t", k.evidence)
        } else {
            k.evidence.clone()
        };
        evidence = snippet.clone();
        details = Details::Code(CodeDetails {
            language: "python".into(),
            cwe: "CWE-327".into(),
            trace: vec![],
            context: None,
            fix: None,
        });
        FingerprintSource::Snippet(&snippet)
    };
    Finding::new(NewFinding {
        rule_id: m.rule.clone(),
        title: format!("title {}", m.rule),
        description: format!("desc {}", m.rule),
        severity: m.severity,
        file,
        lines,
        evidence,
        fingerprint,
        tags: m.tags.clone(),
        engines: m.engines.clone(),
        resolution: None,
        details,
    })
    .unwrap()
}

/// Several groups of Findings that share a DedupeKey within the group, plus
/// keys that may collide across groups by chance (unrelated Findings).
fn groups() -> impl Strategy<Value = Vec<(Key, Vec<Member>)>> {
    prop::collection::vec((key(), prop::collection::vec(member(), 1..5)), 0..6)
}

fn flatten(gs: &[(Key, Vec<Member>)]) -> Vec<Finding> {
    gs.iter()
        .flat_map(|(k, ms)| ms.iter().map(move |m| build(k, m)))
        .collect()
}

proptest! {
    #![proptest_config(ProptestConfig::with_cases(256))]

    // Feature: bellu-scan, Property 8: Deduplication merge semantics
    /// **Validates: Requirements 3.4, 3.5, 3.6**
    #[test]
    fn prop8_merge_semantics(gs in groups()) {
        let input = flatten(&gs);
        let mut want: BTreeMap<DedupeKey, (Severity, BTreeSet<String>, BTreeSet<Engine>)> = BTreeMap::new();
        for f in &input {
            let e = want.entry(DedupeKey::of(f)).or_insert((Severity::Info, BTreeSet::new(), BTreeSet::new()));
            e.0 = e.0.max(f.severity());
            e.1.extend(f.tags().iter().cloned());
            e.2.extend(f.engines().iter().copied());
        }
        let out = dedupe(input);
        prop_assert_eq!(out.len(), want.len(), "one Finding per key");
        for f in &out {
            let (sev, tags, engines) = &want[&DedupeKey::of(f)];
            prop_assert_eq!(f.severity(), *sev, "highest severity");
            prop_assert_eq!(f.tags(), tags, "tag union");
            prop_assert_eq!(f.engines(), engines, "engine union");
            let names: Vec<&str> = f.engines().iter().map(|e| e.as_str()).collect();
            let mut sorted = names.clone();
            sorted.sort_unstable();
            sorted.dedup();
            prop_assert_eq!(names, sorted, "engines alphabetical and distinct");
        }
    }

    // Feature: bellu-scan, Property 9: Deduplication idempotence
    /// **Validates: Requirements 3.7**
    #[test]
    fn prop9_idempotence(gs in groups()) {
        let once = dedupe(flatten(&gs));
        prop_assert_eq!(dedupe(once.clone()), once);
    }

    // Feature: bellu-scan, Property 10: Deduplication confluence
    /// **Validates: Requirements 3.8**
    #[test]
    fn prop10_confluence((input, shuffled) in groups().prop_flat_map(|gs| {
        let v = flatten(&gs);
        (Just(v.clone()), Just(v).prop_shuffle())
    })) {
        prop_assert_eq!(dedupe(shuffled), dedupe(input));
    }

    // Feature: bellu-scan, Property 11: CVSS severity mapping
    /// **Validates: Requirements 3.1, 3.2, 3.3**
    #[test]
    fn prop11_published_scores_follow_table(tenths in 0u32..=100) {
        // Oracle in integer tenths, independent of the float comparisons.
        let want = match tenths {
            90..=100 => Severity::Critical,
            70..=89 => Severity::High,
            40..=69 => Severity::Medium,
            1..=39 => Severity::Low,
            _ => Severity::Info,
        };
        let score = f64::from(tenths) / 10.0;
        prop_assert_eq!(cvss_band(score), Some(want));
        prop_assert_eq!(severity_from_cvss(Some(score), Severity::Info, "CVE-1"), (want, None));
    }

    // Feature: bellu-scan, Property 11: CVSS severity mapping
    /// **Validates: Requirements 3.1, 3.2, 3.3**
    #[test]
    fn prop11_any_finite_score_in_range_has_a_band(score in 0.0f64..=10.0) {
        let band = cvss_band(score);
        prop_assert!(band.is_some());
        // Bands are monotone: a score never maps below the band of its
        // published (floored to one decimal) value.
        let floored = (score * 10.0).floor() / 10.0;
        prop_assert!(band >= cvss_band(floored));
    }

    // Feature: bellu-scan, Property 11: CVSS severity mapping
    /// **Validates: Requirements 3.1, 3.2, 3.3**
    #[test]
    fn prop11_invalid_scores_use_label_and_warn(
        score in prop_oneof![
            Just(f64::NAN),
            Just(f64::INFINITY),
            Just(f64::NEG_INFINITY),
            -1.0e9f64..-1.0e-9,
            10.000_001f64..1.0e9,
        ],
        label in prop::sample::select(SEVERITIES.to_vec()),
        id in "(CVE-20[0-9]{2}-[0-9]{4,6}|GHSA-[a-z0-9]{4}|[a-z]+\\.[a-z]+)",
    ) {
        prop_assert_eq!(cvss_band(score), None);
        let (sev, warning) = severity_from_cvss(Some(score), label, &id);
        prop_assert_eq!(sev, label);
        let w = warning.expect("warning for an invalid score");
        prop_assert_eq!(w.code.as_str(), WARN_INVALID_CVSS);
        prop_assert_eq!(w.rule_id.as_deref(), Some(id.as_str()));
        prop_assert!(w.message.contains(&id));
    }
}
