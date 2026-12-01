//! Severity, score, KEV and EPSS of an alias group (Req 15.7 to 15.10, 16.5).
//!
//! Score: the highest of every member's BSKG score and every parseable CVSS
//! v2, v3.0, v3.1 or v4.0 vector (the group maximum is kept); v4.0 is scored
//! locally ([`crate::cvss`]). An unparseable vector adds nothing. Severity: the band of that
//! score; else the strongest label of the members; else medium. A KEV
//! listing raises the result to at least high.
use bellu_scan_finding::{Severity, cvss_band};

use crate::cvss::{Scored, base_score};
use crate::record::Record;

/// Tag for `MAL-` advisories (Req 16.5).
pub const TAG_MALICIOUS: &str = "malicious-package";

/// The merged view of one group.
#[derive(Clone, Debug, PartialEq)]
pub struct Assessment {
    pub severity: Severity,
    /// Highest score of the group.
    pub score: Option<f64>,
    /// The vector of the member that gave `score`, when it has one.
    pub vector: Option<String>,
    /// `Some(true)` when any member is KEV-listed, `Some(false)` when BSKG
    /// said no, `None` when no member carries KEV data.
    pub kev: Option<bool>,
    /// Highest EPSS score; `None` when no member carries one.
    pub epss: Option<f64>,
    /// An id of the group starts with `MAL-`.
    pub malicious: bool,
}

/// A severity label as OSV records write it.
pub fn parse_label(s: &str) -> Option<Severity> {
    match s.trim().to_ascii_lowercase().as_str() {
        "critical" => Some(Severity::Critical),
        "high" | "important" => Some(Severity::High),
        "medium" | "moderate" => Some(Severity::Medium),
        "low" | "negligible" | "minor" => Some(Severity::Low),
        _ => None,
    }
}

fn label_of(r: &Record) -> Option<Severity> {
    let from_db = r
        .database_specific
        .as_ref()
        .and_then(|v| v.get("severity"))
        .and_then(|v| v.as_str())
        .and_then(parse_label);
    let from_entries = r
        .severity
        .iter()
        .filter(|e| !e.kind.to_ascii_uppercase().starts_with("CVSS"))
        .filter_map(|e| parse_label(&e.score))
        .max();
    from_db.into_iter().chain(from_entries).max()
}

/// Scores and vectors one record offers.
fn candidates(r: &Record) -> Vec<(f64, Option<String>)> {
    let mut out = Vec::new();
    if let Some(c) = r.bskg.as_ref().and_then(|b| b.cvss.as_ref()) {
        let parsed = c.vector.as_deref().map(base_score);
        match (c.score.filter(|s| s.is_finite()), parsed) {
            (Some(s), _) => out.push((s, c.vector.clone())),
            (None, Some(Scored::Score(s))) => out.push((s, c.vector.clone())),
            _ => {}
        }
    }
    for e in &r.severity {
        if let Scored::Score(s) = base_score(&e.score) {
            out.push((s, Some(e.score.clone())));
        }
    }
    out
}

/// Merges the members of one group.
pub fn assess(members: &[&Record]) -> Assessment {
    let mut best: Option<(f64, Option<String>)> = None;
    let mut label: Option<Severity> = None;
    let mut kev: Option<bool> = None;
    let mut epss: Option<f64> = None;
    let mut malicious = false;
    for r in members {
        for (s, v) in candidates(r) {
            if best.as_ref().is_none_or(|(b, _)| s > *b) {
                best = Some((s, v));
            }
        }
        label = label.max(label_of(r));
        if let Some(k) = r.bskg.as_ref().and_then(|b| b.kev) {
            kev = Some(kev.unwrap_or(false) || k);
        }
        if let Some(e) = r
            .bskg
            .as_ref()
            .and_then(|b| b.epss.as_ref())
            .and_then(|e| e.score)
            .filter(|e| e.is_finite())
        {
            epss = Some(epss.map_or(e, |x: f64| x.max(e)));
        }
        malicious |=
            r.osv.id.starts_with("MAL-") || r.osv.aliases.iter().any(|a| a.starts_with("MAL-"));
    }
    let (score, vector) = match best {
        Some((s, v)) => (Some(s), v),
        None => (None, None),
    };
    let mut severity = score
        .and_then(cvss_band)
        .or(label)
        .unwrap_or(Severity::Medium);
    if kev == Some(true) {
        severity = severity.max(Severity::High);
    }
    if malicious {
        severity = Severity::Critical;
    }
    Assessment {
        severity,
        score,
        vector,
        kev,
        epss,
        malicious,
    }
}

#[cfg(test)]
mod tests {
    use serde_json::json;

    use super::*;
    use crate::record::{BskgData, Cvss, Epss, SeverityEntry};

    const V3_HIGH: &str = "CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H"; // 9.8
    const V3_MED: &str = "CVSS:3.1/AV:N/AC:L/PR:N/UI:R/S:C/C:L/I:L/A:N"; // 6.1

    fn rec(id: &str) -> Record {
        let mut r = Record::default();
        r.osv.id = id.to_owned();
        r
    }

    fn with_vector(mut r: Record, v: &str) -> Record {
        r.severity.push(SeverityEntry {
            kind: "CVSS_V3".into(),
            score: v.into(),
        });
        r
    }

    fn bskg(mut r: Record, f: impl FnOnce(&mut BskgData)) -> Record {
        let mut b = BskgData::default();
        f(&mut b);
        r.bskg = Some(b);
        r
    }

    #[test]
    fn group_takes_the_highest_score() {
        let a = with_vector(rec("A"), V3_MED);
        let b = with_vector(rec("B"), V3_HIGH);
        let x = assess(&[&a, &b]);
        assert_eq!(x.score, Some(9.8));
        assert_eq!(x.severity, Severity::Critical);
        assert_eq!(x.vector.as_deref(), Some(V3_HIGH));
    }

    #[test]
    fn bskg_score_and_local_v4_score_compete_for_the_maximum() {
        const V4: &str = "CVSS:4.0/AV:N/AC:L/AT:N/PR:N/UI:N/VC:H/VI:H/VA:H/SC:N/SI:N/SA:N"; // 9.3
        let r = bskg(with_vector(rec("A"), V4), |b| {
            b.cvss = Some(Cvss {
                score: Some(8.7),
                vector: None,
            })
        });
        let x = assess(&[&r]);
        assert_eq!(x.score, Some(9.3));
        assert_eq!(x.vector.as_deref(), Some(V4));
        assert_eq!(x.severity, Severity::Critical);
        let only_bskg = bskg(rec("B"), |b| {
            b.cvss = Some(Cvss {
                score: Some(8.7),
                vector: None,
            })
        });
        assert_eq!(assess(&[&only_bskg]).severity, Severity::High);
    }
    #[test]
    fn v4_vector_bands_follow_the_score() {
        // 1.0: low; 5.2: medium (FIRST examples).
        let low = with_vector(
            rec("A"),
            "CVSS:4.0/AV:P/AC:H/AT:P/PR:H/UI:A/VC:L/VI:N/VA:N/SC:N/SI:N/SA:N",
        );
        assert_eq!(assess(&[&low]).severity, Severity::Low);
        let mut med = with_vector(
            rec("B"),
            "CVSS:4.0/AV:L/AC:L/AT:N/PR:L/UI:P/VC:N/VI:H/VA:H/SC:N/SI:L/SA:L",
        );
        // The score wins over a label.
        med.database_specific = Some(json!({"severity": "CRITICAL"}));
        assert_eq!(assess(&[&med]).severity, Severity::Medium);
        assert_eq!(assess(&[&med]).score, Some(5.2));
    }
    #[test]
    fn no_score_and_no_label_is_medium() {
        let x = assess(&[&rec("A")]);
        assert_eq!(x.severity, Severity::Medium);
        assert_eq!((x.score, x.kev, x.epss), (None, None, None));
    }

    #[test]
    fn unparseable_vector_is_ignored_not_fatal() {
        let r = with_vector(rec("A"), "CVSS:3.1/garbage");
        assert_eq!(assess(&[&r]).severity, Severity::Medium);
    }

    #[test]
    fn score_wins_over_label() {
        let mut r = with_vector(rec("A"), V3_MED);
        r.database_specific = Some(json!({"severity": "CRITICAL"}));
        assert_eq!(assess(&[&r]).severity, Severity::Medium);
    }

    #[test]
    fn kev_raises_to_high_but_never_lowers() {
        let low = bskg(
            with_vector(rec("A"), "CVSS:3.1/AV:P/AC:H/PR:H/UI:R/S:U/C:L/I:N/A:N"),
            |b| b.kev = Some(true),
        );
        let x = assess(&[&low]);
        assert_eq!((x.severity, x.kev), (Severity::High, Some(true)));
        let crit = bskg(with_vector(rec("B"), V3_HIGH), |b| b.kev = Some(true));
        assert_eq!(assess(&[&crit]).severity, Severity::Critical);
    }

    #[test]
    fn kev_and_epss_stay_absent_without_data() {
        let osv_only = with_vector(rec("A"), V3_MED);
        let x = assess(&[&osv_only]);
        assert_eq!((x.kev, x.epss), (None, None));
        let no = bskg(rec("A"), |b| b.kev = Some(false));
        assert_eq!(assess(&[&no]).kev, Some(false));
    }

    #[test]
    fn kev_true_in_any_member_and_epss_max() {
        let a = bskg(rec("A"), |b| {
            b.kev = Some(false);
            b.epss = Some(Epss {
                score: Some(0.2),
                percentile: None,
            });
        });
        let b = bskg(rec("B"), |b| {
            b.kev = Some(true);
            b.epss = Some(Epss {
                score: Some(0.7),
                percentile: None,
            });
        });
        let x = assess(&[&a, &b]);
        assert_eq!((x.kev, x.epss), (Some(true), Some(0.7)));
    }

    #[test]
    fn mal_ids_are_critical_and_flagged() {
        let x = assess(&[&rec("MAL-2024-1")]);
        assert!(x.malicious);
        assert_eq!(x.severity, Severity::Critical);
    }

    #[test]
    fn labels() {
        assert_eq!(parse_label("MODERATE"), Some(Severity::Medium));
        assert_eq!(parse_label("nope"), None);
    }
}
