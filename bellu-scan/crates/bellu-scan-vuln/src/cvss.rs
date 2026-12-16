//! CVSS base scores for v2, v3.0, v3.1 and v4.0 vectors (Req 15.9, design
//! "Vuln_Engine", severity).
//!
//! Written from the FIRST specifications. For v2 and v3.x, temporal and
//! environmental metrics are accepted and ignored. v4.0 is scored by
//! [`crate::cvss4`] (MacroVectors and interpolation), which honours threat
//! and environmental metrics as the v4.0 specification defines.
use std::collections::BTreeMap;

/// The CVSS generation a vector belongs to.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Generation {
    V2,
    V30,
    V31,
    V40,
}

/// What [`base_score`] says about a vector string.
#[derive(Clone, Copy, Debug, PartialEq)]
pub enum Scored {
    /// A base score from 0.0 to 10.0.
    Score(f64),
    /// A `CVSS:4.x` vector of a minor version other than 4.0.
    Unsupported,
    /// Not a well-formed vector.
    Invalid,
}

/// Parses `vector` and computes its base score.
pub fn base_score(vector: &str) -> Scored {
    let v = vector.trim();
    let (generation, body) = if let Some(b) = v.strip_prefix("CVSS:3.1/") {
        (Generation::V31, b)
    } else if let Some(b) = v.strip_prefix("CVSS:3.0/") {
        (Generation::V30, b)
    } else if let Some(b) = v.strip_prefix("CVSS:4.0/") {
        (Generation::V40, b)
    } else if v.starts_with("CVSS:4.") {
        return Scored::Unsupported;
    } else if v.starts_with("CVSS:") {
        return Scored::Invalid;
    } else {
        let b = v.trim_start_matches('(').trim_end_matches(')');
        (Generation::V2, b.strip_prefix("CVSS2#").unwrap_or(b))
    };
    let Some(metrics) = split(body) else {
        return Scored::Invalid;
    };
    let score = match generation {
        Generation::V2 => v2(&metrics),
        Generation::V30 | Generation::V31 => v3(&metrics, generation == Generation::V31),
        Generation::V40 => crate::cvss4::in_order(body)
            .then(|| crate::cvss4::score(&metrics))
            .flatten(),
    };
    score.map_or(Scored::Invalid, Scored::Score)
}

fn split(body: &str) -> Option<BTreeMap<&str, &str>> {
    let mut out = BTreeMap::new();
    for part in body.split('/') {
        let (k, v) = part.split_once(':')?;
        if k.is_empty() || v.is_empty() || out.insert(k, v).is_some() {
            return None;
        }
    }
    Some(out)
}

fn pick(m: &BTreeMap<&str, &str>, key: &str, table: &[(&str, f64)]) -> Option<f64> {
    let value = m.get(key)?;
    table.iter().find(|(k, _)| k == value).map(|(_, w)| *w)
}

/// Round half up to one decimal, tolerant of binary noise.
fn round1(x: f64) -> f64 {
    ((x + 1e-9) * 10.0).round() / 10.0
}

fn v2(m: &BTreeMap<&str, &str>) -> Option<f64> {
    let av = pick(m, "AV", &[("L", 0.395), ("A", 0.646), ("N", 1.0)])?;
    let ac = pick(m, "AC", &[("H", 0.35), ("M", 0.61), ("L", 0.71)])?;
    let au = pick(m, "Au", &[("M", 0.45), ("S", 0.56), ("N", 0.704)])?;
    let cia = [("N", 0.0), ("P", 0.275), ("C", 0.660)];
    let c = pick(m, "C", &cia)?;
    let i = pick(m, "I", &cia)?;
    let a = pick(m, "A", &cia)?;
    let impact = 10.41 * (1.0 - (1.0 - c) * (1.0 - i) * (1.0 - a));
    let exploit = 20.0 * av * ac * au;
    let f = if impact == 0.0 { 0.0 } else { 1.176 };
    Some(round1(((0.6 * impact) + (0.4 * exploit) - 1.5) * f))
}

fn v3(m: &BTreeMap<&str, &str>, v31: bool) -> Option<f64> {
    let av = pick(
        m,
        "AV",
        &[("N", 0.85), ("A", 0.62), ("L", 0.55), ("P", 0.2)],
    )?;
    let ac = pick(m, "AC", &[("L", 0.77), ("H", 0.44)])?;
    let changed = match *m.get("S")? {
        "U" => false,
        "C" => true,
        _ => return None,
    };
    let pr = if changed {
        pick(m, "PR", &[("N", 0.85), ("L", 0.68), ("H", 0.5)])?
    } else {
        pick(m, "PR", &[("N", 0.85), ("L", 0.62), ("H", 0.27)])?
    };
    let ui = pick(m, "UI", &[("N", 0.85), ("R", 0.62)])?;
    let cia = [("H", 0.56), ("L", 0.22), ("N", 0.0)];
    let c = pick(m, "C", &cia)?;
    let i = pick(m, "I", &cia)?;
    let a = pick(m, "A", &cia)?;
    let iss = 1.0 - (1.0 - c) * (1.0 - i) * (1.0 - a);
    let impact = if changed {
        7.52 * (iss - 0.029) - 3.25 * (iss - 0.02).powi(15)
    } else {
        6.42 * iss
    };
    if impact <= 0.0 {
        return Some(0.0);
    }
    let exploit = 8.22 * av * ac * pr * ui;
    let raw = if changed {
        1.08 * (impact + exploit)
    } else {
        impact + exploit
    };
    Some(roundup(raw.min(10.0), v31))
}

/// The v3 "round up" function. v3.1 works on an integer to avoid binary
/// floating point noise; v3.0 uses the plain ceiling.
fn roundup(x: f64, v31: bool) -> f64 {
    if v31 {
        let n = (x * 100_000.0).round() as i64;
        if n % 10_000 == 0 {
            n as f64 / 100_000.0
        } else {
            ((n / 10_000) + 1) as f64 / 10.0
        }
    } else {
        (x * 10.0).ceil() / 10.0
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn score(v: &str) -> f64 {
        match base_score(v) {
            Scored::Score(s) => s,
            other => panic!("{v}: {other:?}"),
        }
    }

    #[test]
    fn v3_known_scores() {
        assert_eq!(score("CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:C/C:H/I:H/A:H"), 10.0);
        assert_eq!(score("CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H"), 9.8);
        assert_eq!(score("CVSS:3.1/AV:N/AC:L/PR:N/UI:R/S:C/C:L/I:L/A:N"), 6.1);
        assert_eq!(score("CVSS:3.0/AV:N/AC:L/PR:L/UI:N/S:U/C:H/I:N/A:N"), 6.5);
        assert_eq!(score("CVSS:3.1/AV:L/AC:L/PR:L/UI:N/S:U/C:N/I:N/A:N"), 0.0);
        assert_eq!(score("CVSS:3.1/AV:P/AC:H/PR:H/UI:R/S:U/C:L/I:N/A:N"), 1.6);
    }

    #[test]
    fn temporal_and_environmental_metrics_are_ignored() {
        // Reference check: a public CVSS v3 example vector.
        let v = "CVSS:3.0/AV:N/AC:L/PR:N/UI:N/S:C/C:H/I:H/A:H/E:U/RL:T/RC:U/CR:L/IR:L/AR:H/MAV:P/MAC:H/MPR:H/MUI:R/MS:C/MC:H/MI:H/MA:H";
        assert_eq!(score(v), 10.0);
        assert_eq!(score(&v.replace("CVSS:3.0", "CVSS:3.1")), 10.0);
    }

    #[test]
    fn v2_known_scores() {
        assert_eq!(score("AV:N/AC:L/Au:N/C:P/I:P/A:P"), 7.5);
        assert_eq!(score("AV:N/AC:L/Au:N/C:C/I:C/A:C"), 10.0);
        assert_eq!(score("AV:N/AC:M/Au:N/C:N/I:N/A:N"), 0.0);
        // Reference check: a public CVSS v2 example vector scores 5.4.
        assert_eq!(
            score("AV:L/AC:M/Au:N/C:N/I:P/A:C/E:H/RL:U/RC:C/CDP:LM/TD:M/CR:L/IR:M/AR:H"),
            5.4
        );
        assert_eq!(score("(AV:N/AC:L/Au:N/C:P/I:P/A:P)"), 7.5);
    }

    #[test]
    fn v4_spec_example_vectors() {
        // Vectors from the FIRST CVSS v4.0 examples and calculator; scores as
        // the FIRST calculator shows them.
        for (v, want) in [
            // Calculator default (every base metric at its worst, no
            // subsequent impact).
            (
                "CVSS:4.0/AV:N/AC:L/AT:N/PR:N/UI:N/VC:H/VI:H/VA:H/SC:N/SI:N/SA:N",
                9.3,
            ),
            // Highest MacroVector, and no impact at all.
            (
                "CVSS:4.0/AV:N/AC:L/AT:N/PR:N/UI:N/VC:H/VI:H/VA:H/SC:H/SI:H/SA:H",
                10.0,
            ),
            (
                "CVSS:4.0/AV:N/AC:L/AT:N/PR:N/UI:N/VC:N/VI:N/VA:N/SC:N/SI:N/SA:N",
                0.0,
            ),
            // Confidentiality-only network flaw (Heartbleed-style).
            (
                "CVSS:4.0/AV:N/AC:L/AT:N/PR:N/UI:N/VC:H/VI:N/VA:N/SC:N/SI:N/SA:N",
                8.7,
            ),
            (
                "CVSS:4.0/AV:N/AC:L/AT:N/PR:N/UI:N/VC:N/VI:N/VA:N/SC:H/SI:H/SA:H",
                7.9,
            ),
            (
                "CVSS:4.0/AV:P/AC:H/AT:P/PR:H/UI:A/VC:L/VI:N/VA:N/SC:N/SI:N/SA:N",
                1.0,
            ),
            (
                "CVSS:4.0/AV:L/AC:L/AT:N/PR:L/UI:P/VC:N/VI:H/VA:H/SC:N/SI:L/SA:L",
                5.2,
            ),
            // Threat metric: unreported exploit maturity lowers the score.
            (
                "CVSS:4.0/AV:N/AC:L/AT:N/PR:N/UI:N/VC:H/VI:H/VA:H/SC:H/SI:H/SA:H/E:U",
                9.1,
            ),
            // Environmental: safety impact on the subsequent system.
            (
                "CVSS:4.0/AV:N/AC:L/AT:N/PR:N/UI:N/VC:H/VI:H/VA:H/SC:H/SI:H/SA:H/MVI:L/MSA:S",
                9.8,
            ),
            (
                "CVSS:4.0/AV:N/AC:H/AT:N/PR:H/UI:N/VC:N/VI:N/VA:H/SC:H/SI:H/SA:H/CR:L/IR:L/AR:L",
                5.8,
            ),
            // Exact value 4.95: the FIRST calculator's floating point steps
            // give 4.9499..., so it shows 4.9 (go-cvss shows 5.0).
            (
                "CVSS:4.0/AV:L/AC:H/AT:N/PR:H/UI:N/VC:N/VI:N/VA:N/SC:H/SI:H/SA:H",
                4.9,
            ),
            // Supplemental metrics change nothing.
            (
                "CVSS:4.0/AV:N/AC:L/AT:N/PR:N/UI:N/VC:H/VI:H/VA:H/SC:N/SI:N/SA:N/S:P/AU:Y/R:A/V:D/RE:L/U:Red",
                9.3,
            ),
        ] {
            assert_eq!(score(v), want, "{v}");
        }
    }

    #[test]
    fn v4_spec_invalid_vectors_and_garbage_are_invalid() {
        assert_eq!(
            base_score("CVSS:4.1/AV:N/AC:L/AT:N/PR:N/UI:N/VC:H/VI:H/VA:H/SC:N/SI:N/SA:N"),
            Scored::Unsupported
        );
        for bad in [
            "",
            "nonsense",
            "CVSS:3.1/AV:N",
            "CVSS:3.1/AV:X/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H",
            "CVSS:3.1/AV:N/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H",
            "CVSS:2.0/AV:N/AC:L/Au:N/C:P/I:P/A:P",
            "AV:N/AC:L/Au:N/C:P/I:P",
            // Invalid examples of the v4.0 specification ("Vector String").
            "AV:N/AC:L/AT:N/PR:N/UI:N/VC:N/VI:L/VA:N/SC:N/SI:N/SA:N",
            "CVSS:4.0/AC:L/AV:N/PR:H/UI:N/VC:L/VI:L/VA:N/SC:N/SI:N/SA:N",
            "CVSS:4.0/AV:N/AC:L/AT:N/PR:N/UI:N/VC:N/VI:L/SC:N/SI:N/SA:N",
            "CVSS:4.0/AV:F/AC:L/AT:N/PR:N/UI:N/VC:N/VI:L/VA:N/SC:N/SI:N/SA:N",
            "CVSS:4.0/AV:N/AC:L/AT:N/PR:N/ui:N/VC:N/VI:L/VA:N/SC:N/SI:N/SA:N",
            "CVSS:4.0/AV:N/AC:L/AT:N/PR:N/UI:N/VC:N/VI:N/VA:N/SC:N/SI:N/SA:N/E:A/E:X",
            "CVSS:4.0/AV:N/AC:L/AT:N/PR:N/UI:N/VC:H/VI:H/VA:H/SC:N/SI:S/SA:N",
        ] {
            assert_eq!(base_score(bad), Scored::Invalid, "{bad}");
        }
    }
}
