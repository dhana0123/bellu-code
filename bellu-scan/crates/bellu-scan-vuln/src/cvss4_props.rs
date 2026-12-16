//! Property test for the own CVSS v4.0 scorer (Property 56). It lives in
//! `src` because `cvss4::score` is `pub(crate)`; the public `base_score` and
//! `assess` paths are covered in the same test.
use std::collections::BTreeMap;

use bellu_scan_finding::{Severity, cvss_band};
use proptest::prelude::*;

use crate::cvss::{Scored, base_score};
use crate::record::{BskgData, Cvss, Record, SeverityEntry};
use crate::severity::assess;

/// Every key in the order of the vector string, with the values it accepts.
const KEYS: [(&str, &[&str]); 32] = [
    ("AV", &["N", "A", "L", "P"]),
    ("AC", &["L", "H"]),
    ("AT", &["N", "P"]),
    ("PR", &["N", "L", "H"]),
    ("UI", &["N", "P", "A"]),
    ("VC", &["H", "L", "N"]),
    ("VI", &["H", "L", "N"]),
    ("VA", &["H", "L", "N"]),
    ("SC", &["H", "L", "N"]),
    ("SI", &["H", "L", "N"]),
    ("SA", &["H", "L", "N"]),
    ("E", &["X", "A", "P", "U"]),
    ("CR", &["X", "H", "M", "L"]),
    ("IR", &["X", "H", "M", "L"]),
    ("AR", &["X", "H", "M", "L"]),
    ("MAV", &["X", "N", "A", "L", "P"]),
    ("MAC", &["X", "L", "H"]),
    ("MAT", &["X", "N", "P"]),
    ("MPR", &["X", "N", "L", "H"]),
    ("MUI", &["X", "N", "P", "A"]),
    ("MVC", &["X", "H", "L", "N"]),
    ("MVI", &["X", "H", "L", "N"]),
    ("MVA", &["X", "H", "L", "N"]),
    ("MSC", &["X", "H", "L", "N"]),
    ("MSI", &["X", "S", "H", "L", "N"]),
    ("MSA", &["X", "S", "H", "L", "N"]),
    ("S", &["X", "N", "P"]),
    ("AU", &["X", "N", "Y"]),
    ("R", &["X", "A", "U", "I"]),
    ("V", &["X", "D", "C"]),
    ("RE", &["X", "L", "M", "H"]),
    ("U", &["X", "Clear", "Green", "Amber", "Red"]),
];
const MANDATORY: usize = 11;
const SUPPLEMENTAL: [&str; 6] = ["S", "AU", "R", "V", "RE", "U"];
const IMPACT: [&str; 6] = ["VC", "VI", "VA", "SC", "SI", "SA"];
const MODIFIED_IMPACT: [&str; 6] = ["MVC", "MVI", "MVA", "MSC", "MSI", "MSA"];

type Metrics = Vec<(&'static str, Option<&'static str>)>;

/// A well-formed vector in key order: the base metrics always, every other
/// metric present or absent.
fn vector_metrics() -> impl Strategy<Value = Metrics> {
    let slots: Vec<BoxedStrategy<(&'static str, Option<&'static str>)>> = KEYS
        .iter()
        .enumerate()
        .map(|(i, (key, values))| {
            let pick = prop::sample::select(values.to_vec());
            if i < MANDATORY {
                pick.prop_map(move |v| (*key, Some(v))).boxed()
            } else {
                prop::option::of(pick).prop_map(move |v| (*key, v)).boxed()
            }
        })
        .collect();
    (slots, prop::bool::weighted(0.25)).prop_map(|(mut m, zero)| {
        if zero {
            // Every effective impact metric is N.
            for (k, v) in &mut m {
                if IMPACT.contains(k)
                    || (MODIFIED_IMPACT.contains(k) && v.is_some_and(|x| x != "X"))
                {
                    *v = Some("N");
                }
            }
        }
        m
    })
}

fn text(m: &Metrics) -> String {
    let body: Vec<String> = m
        .iter()
        .filter_map(|(k, v)| v.map(|v| format!("{k}:{v}")))
        .collect();
    format!("CVSS:4.0/{}", body.join("/"))
}

fn score_of(vector: &str) -> Option<f64> {
    match base_score(vector) {
        Scored::Score(s) => Some(s),
        _ => None,
    }
}

fn record_with(vector: &str, kev: Option<bool>, other: Option<f64>) -> Vec<Record> {
    let mut a = Record::default();
    a.osv.id = "GHSA-a".to_owned();
    a.severity.push(SeverityEntry {
        kind: "CVSS_V4".to_owned(),
        score: vector.to_owned(),
    });
    a.bskg = Some(BskgData {
        kev,
        ..BskgData::default()
    });
    let mut out = vec![a];
    if let Some(score) = other {
        let mut b = Record::default();
        b.osv.id = "GHSA-b".to_owned();
        b.osv.aliases.push("GHSA-a".to_owned());
        b.bskg = Some(BskgData {
            cvss: Some(Cvss {
                score: Some(score),
                vector: None,
            }),
            ..BskgData::default()
        });
        out.push(b);
    }
    out
}

proptest! {
    #![proptest_config(ProptestConfig::with_cases(300))]

    // Feature: bellu-scan, Property 56: CVSS v4.0 score and band mapping
    /// **Validates: Requirements 15.7, 15.9, 15.10, 15.11**
    #[test]
    fn prop56_cvss_v4_score_and_band_mapping(
        metrics in vector_metrics(),
        kev in prop::option::of(any::<bool>()),
        other_tenths in prop::option::of(0u32..=100),
        a in 0usize..MANDATORY,
        b in 0usize..MANDATORY,
        bad_value in prop::sample::select(vec!["Q", "", "n", "NN"]),
    ) {
        let vector = text(&metrics);

        // Range and precision: a score from 0.0 to 10.0 with one decimal.
        let score = score_of(&vector)
            .unwrap_or_else(|| panic!("well-formed vector without a score: {vector}"));
        prop_assert!((0.0..=10.0).contains(&score), "{vector}: {score}");
        prop_assert_eq!((score * 10.0).round() / 10.0, score, "{}", vector);

        // The same score through the pub(crate) scorer.
        let map: BTreeMap<&str, &str> = metrics
            .iter()
            .filter_map(|(k, v)| v.map(|v| (*k, v)))
            .collect();
        prop_assert_eq!(crate::cvss4::score(&map), Some(score));

        // Every effective impact metric N gives 0.0.
        let effective_n = IMPACT.iter().zip(MODIFIED_IMPACT).all(|(base, modified)| {
            let get = |key: &str| map.get(key).copied();
            match get(modified) {
                Some(v) if v != "X" => v == "N",
                _ => get(base) == Some("N"),
            }
        });
        if effective_n {
            prop_assert_eq!(score, 0.0, "{}", vector);
        }

        // Supplemental metrics never change the score.
        let without: Metrics = metrics
            .iter()
            .map(|(k, v)| (*k, if SUPPLEMENTAL.contains(k) { None } else { *v }))
            .collect();
        prop_assert_eq!(score_of(&text(&without)), Some(score));

        // Band of the group's highest score; KEV raises it to at least high.
        let other = other_tenths.map(|t| f64::from(t) / 10.0);
        let records = record_with(&vector, kev, other);
        let refs: Vec<&Record> = records.iter().collect();
        let assessment = assess(&refs);
        let top = other.map_or(score, |o| o.max(score));
        prop_assert_eq!(assessment.score, Some(top));
        if top > 0.0 {
            let mut want = cvss_band(top).unwrap();
            if kev == Some(true) {
                want = want.max(Severity::High);
            }
            prop_assert_eq!(assessment.severity, want, "{} kev={:?}", vector, kev);
        }

        // Malformed vectors add no score.
        let swap = {
            let (lo, hi) = if a == b { (a, (a + 1) % MANDATORY) } else { (a, b) };
            let mut m = metrics.clone();
            m.swap(lo.min(hi), lo.max(hi));
            m
        };
        let mut unknown_value = metrics.clone();
        unknown_value[a].1 = Some(bad_value);
        let mut missing = metrics.clone();
        missing[a].1 = None;
        let malformed = [
            format!("{vector}/ZZ:N"),
            format!("{vector}/AV:N"),
            text(&swap),
            text(&unknown_value),
            text(&missing),
        ];
        for bad in &malformed {
            prop_assert_eq!(base_score(bad), Scored::Invalid, "{}", bad);
            let records = record_with(bad, None, None);
            let refs: Vec<&Record> = records.iter().collect();
            prop_assert_eq!(assess(&refs).score, None, "{}", bad);
        }
    }
}
