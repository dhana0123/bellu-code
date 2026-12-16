//! CVSS base score → Severity bands (Requirement 3.1–3.3).
//!
//! The same bands apply to CVSS v3.x and v4.0 base scores. Scores are
//! published with one decimal; a value between two bands (for example 3.95)
//! falls into the lower band's upper edge, so `0.0 < s < 4.0` is low and so on.

use crate::report::Warning;
use crate::severity::Severity;

/// Warning code for a CVSS score that was ignored.
pub const WARN_INVALID_CVSS: &str = "invalid_cvss";

/// Maps a CVSS v3/v4 base score to its Severity band:
///
/// | score        | severity |
/// |--------------|----------|
/// | 9.0 – 10.0   | critical |
/// | 7.0 – 8.9    | high     |
/// | 4.0 – 6.9    | medium   |
/// | 0.1 – 3.9    | low      |
/// | 0.0          | info     |
///
/// Returns `None` for NaN, infinities and scores outside 0.0–10.0; the caller
/// then keeps the advisory's or Rule's own Severity (see [`severity_from_cvss`]).
pub fn cvss_band(score: f64) -> Option<Severity> {
    if !(0.0..=10.0).contains(&score) {
        return None; // also catches NaN: every comparison with NaN is false
    }
    Some(if score >= 9.0 {
        Severity::Critical
    } else if score >= 7.0 {
        Severity::High
    } else if score >= 4.0 {
        Severity::Medium
    } else if score > 0.0 {
        Severity::Low
    } else {
        Severity::Info
    })
}

/// Severity for an advisory or Rule `id` with an optional CVSS base score
/// and the Severity its source declares (`label`).
///
/// A valid score wins. With no score, the label is used silently. With an
/// invalid score (NaN or outside 0.0–10.0) the label is used and a warning
/// naming `id` is returned (Requirement 3.3).
pub fn severity_from_cvss(
    score: Option<f64>,
    label: Severity,
    id: &str,
) -> (Severity, Option<Warning>) {
    let Some(score) = score else {
        return (label, None);
    };
    match cvss_band(score) {
        Some(sev) => (sev, None),
        None => (
            label,
            Some(
                Warning::new(
                    WARN_INVALID_CVSS,
                    format!("{id}: CVSS score {score} is not in 0.0-10.0; using severity {label}"),
                )
                .with_rule_id(id),
            ),
        ),
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn band_edges() {
        let cases = [
            (10.0, Severity::Critical),
            (9.0, Severity::Critical),
            (8.9, Severity::High),
            (7.0, Severity::High),
            (6.9, Severity::Medium),
            (4.0, Severity::Medium),
            (3.9, Severity::Low),
            (0.1, Severity::Low),
            (0.0, Severity::Info),
            (-0.0, Severity::Info),
        ];
        for (score, want) in cases {
            assert_eq!(cvss_band(score), Some(want), "{score}");
        }
    }

    #[test]
    fn between_published_values_goes_to_lower_band() {
        assert_eq!(cvss_band(8.95), Some(Severity::High));
        assert_eq!(cvss_band(3.95), Some(Severity::Low));
        assert_eq!(cvss_band(0.05), Some(Severity::Low));
    }

    #[test]
    fn invalid_scores_are_rejected() {
        for s in [
            f64::NAN,
            f64::INFINITY,
            f64::NEG_INFINITY,
            -0.1,
            10.1,
            100.0,
        ] {
            assert_eq!(cvss_band(s), None, "{s}");
        }
    }

    #[test]
    fn severity_from_cvss_prefers_valid_score() {
        assert_eq!(
            severity_from_cvss(Some(9.8), Severity::Low, "CVE-1"),
            (Severity::Critical, None)
        );
        assert_eq!(
            severity_from_cvss(None, Severity::Medium, "CVE-1"),
            (Severity::Medium, None)
        );
    }

    #[test]
    fn invalid_score_uses_label_and_warns_with_id() {
        let (sev, w) = severity_from_cvss(Some(f64::NAN), Severity::High, "GHSA-xxxx");
        assert_eq!(sev, Severity::High);
        let w = w.unwrap();
        assert_eq!(w.code, WARN_INVALID_CVSS);
        assert_eq!(w.rule_id.as_deref(), Some("GHSA-xxxx"));
        assert!(w.message.contains("GHSA-xxxx"));
        let (sev, w) = severity_from_cvss(Some(11.0), Severity::Low, "rule.x");
        assert_eq!(sev, Severity::Low);
        assert!(w.unwrap().message.contains("rule.x"));
    }
}
