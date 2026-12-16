//! CVSS v4.0 base scoring, written from the FIRST CVSS v4.0 specification
//! (section 8: MacroVectors, severity distance, interpolation; Req 15.9).
//!
//! A vector is reduced to six equivalence classes (EQ1 to EQ6, Tables 24 to
//! 30). The MacroVector they name has a published score (see
//! [`crate::cvss4_table`]). The score of the vector itself is that score minus
//! the mean, over the EQ dimensions that have a lower MacroVector, of "score
//! gap to the lower MacroVector times the share of this MacroVector's depth
//! the vector has descended". The share is the severity distance from a
//! highest-severity vector of the MacroVector divided by its depth.
//!
//! Threat and environmental metrics are honoured when present (`E`, `CR`,
//! `IR`, `AR`, `M*`); supplemental metrics are validated and ignored. The
//! arithmetic follows the order of the FIRST calculator step by step, so a
//! score that lands on a .x5 boundary rounds the same way.
use std::collections::BTreeMap;
use std::sync::OnceLock;

use crate::cvss4_table::MACROVECTOR_SCORES;

const ABSENT: u8 = u8::MAX;
/// Scores in tenths by `[eq1][eq2][eq3][eq4][eq5][eq6]`, flattened.
static TABLE: OnceLock<[u8; 324]> = OnceLock::new();

fn table() -> &'static [u8; 324] {
    TABLE.get_or_init(|| {
        let mut t = [ABSENT; 324];
        for item in MACROVECTOR_SCORES.split_whitespace() {
            let Some((key, tenths)) = item.split_once(':') else {
                continue;
            };
            let d: Vec<usize> = key.bytes().map(|b| usize::from(b - b'0')).collect();
            if let ([a, b, c, e, f, g], Ok(v)) = (d.as_slice(), tenths.parse::<u8>()) {
                t[index([*a, *b, *c, *e, *f, *g])] = v;
            }
        }
        t
    })
}

fn index(l: [usize; 6]) -> usize {
    (((l[0] * 2 + l[1]) * 3 + l[2]) * 3 + l[3]) * 6 + l[4] * 2 + l[5]
}

/// Score of a MacroVector, `None` when it does not exist.
fn lookup(l: [usize; 6]) -> Option<f64> {
    if l[0] > 2 || l[1] > 1 || l[2] > 2 || l[3] > 2 || l[4] > 2 || l[5] > 1 {
        return None;
    }
    match table()[index(l)] {
        ABSENT => None,
        v => Some(f64::from(v) / 10.0),
    }
}

/// Severity level of one metric value in steps of 0.1, 0.0 being the most
/// severe, in the order of specification section 2. The severity distance
/// between two values of a metric is the difference of their levels. The
/// levels are the decimal literals the FIRST calculator uses (`SC` starts at
/// 0.1 because `H` is its most severe value), so the floating point steps
/// and the rounding of a score ending in 5 come out the same.
fn level(metric: &str, value: &str) -> Option<f64> {
    const STEPS: [f64; 4] = [0.0, 0.1, 0.2, 0.3];
    let order: &[&str] = match metric {
        "AV" => &["N", "A", "L", "P"],
        "PR" => &["N", "L", "H"],
        "UI" => &["N", "P", "A"],
        "AC" => &["L", "H"],
        "AT" => &["N", "P"],
        "VC" | "VI" | "VA" => &["H", "L", "N"],
        "SC" => &["", "H", "L", "N"],
        // `S` (safety) exists only as a modified subsequent value and is the
        // most severe one.
        "SI" | "SA" => &["S", "H", "L", "N"],
        "CR" | "IR" | "AR" => &["H", "M", "L"],
        _ => return None,
    };
    let at = order.iter().position(|v| *v == value)?;
    STEPS.get(at).copied()
}

/// The values each metric key may carry (specification sections 2 and 3).
/// `X` means "not defined".
fn allowed(key: &str) -> Option<&'static [&'static str]> {
    Some(match key {
        "AV" => &["N", "A", "L", "P"],
        "AC" => &["L", "H"],
        "AT" => &["N", "P"],
        "PR" => &["N", "L", "H"],
        "UI" => &["N", "P", "A"],
        "VC" | "VI" | "VA" | "SC" | "SI" | "SA" => &["H", "L", "N"],
        "E" => &["X", "A", "P", "U"],
        "CR" | "IR" | "AR" => &["X", "H", "M", "L"],
        "MAV" => &["X", "N", "A", "L", "P"],
        "MAC" => &["X", "L", "H"],
        "MAT" => &["X", "N", "P"],
        "MPR" => &["X", "N", "L", "H"],
        "MUI" => &["X", "N", "P", "A"],
        "MVC" | "MVI" | "MVA" | "MSC" => &["X", "H", "L", "N"],
        "MSI" | "MSA" => &["X", "S", "H", "L", "N"],
        "S" => &["X", "N", "P"],
        "AU" => &["X", "N", "Y"],
        "R" => &["X", "A", "U", "I"],
        "V" => &["X", "D", "C"],
        "RE" => &["X", "L", "M", "H"],
        "U" => &["X", "Clear", "Green", "Amber", "Red"],
        _ => return None,
    })
}

/// Every metric key in the fixed order of the vector string (specification
/// "Vector String": base, threat, environmental, supplemental).
const ORDER: [&str; 32] = [
    "AV", "AC", "AT", "PR", "UI", "VC", "VI", "VA", "SC", "SI", "SA", "E", "CR", "IR", "AR", "MAV",
    "MAC", "MAT", "MPR", "MUI", "MVC", "MVI", "MVA", "MSC", "MSI", "MSA", "S", "AU", "R", "V",
    "RE", "U",
];

/// True when the metric keys of `body` follow the fixed order. Unknown keys
/// are left to [`score`] to reject.
pub(crate) fn in_order(body: &str) -> bool {
    let mut last = 0;
    for part in body.split('/') {
        let key = part.split_once(':').map_or(part, |(k, _)| k);
        if let Some(at) = ORDER.iter().position(|k| *k == key) {
            if at < last {
                return false;
            }
            last = at;
        }
    }
    true
}

const MANDATORY: [&str; 11] = [
    "AV", "AC", "AT", "PR", "UI", "VC", "VI", "VA", "SC", "SI", "SA",
];

/// Effective value of a base metric: its `M` override when set, else the base
/// value. The modified keys of the exposure metrics follow the base names
/// (`MAV` for `AV`); the impact ones use `MVC`, `MVI`, `MVA`.
fn effective<'a>(m: &BTreeMap<&str, &'a str>, key: &str) -> &'a str {
    let modified = match key {
        "VC" => "MVC",
        "VI" => "MVI",
        "VA" => "MVA",
        other => &format!("M{other}"),
    };
    match m.get(modified) {
        Some(v) if *v != "X" => v,
        _ => m.get(key).copied().unwrap_or("X"),
    }
}

/// An optional metric (`E`, `CR`, ...) where `X` and absence mean the worst
/// case.
fn or_worst<'a>(m: &BTreeMap<&str, &'a str>, key: &str, worst: &'a str) -> &'a str {
    match m.get(key) {
        Some(v) if *v != "X" => v,
        _ => worst,
    }
}

/// Highest-severity vectors per EQ level (Tables 24 to 30).
fn eq1_max(l: usize) -> &'static [&'static str] {
    match l {
        0 => &["AV:N/PR:N/UI:N"],
        1 => &["AV:A/PR:N/UI:N", "AV:N/PR:L/UI:N", "AV:N/PR:N/UI:P"],
        _ => &["AV:P/PR:N/UI:N", "AV:A/PR:L/UI:P"],
    }
}
fn eq2_max(l: usize) -> &'static [&'static str] {
    match l {
        0 => &["AC:L/AT:N"],
        _ => &["AC:H/AT:N", "AC:L/AT:P"],
    }
}
fn eq36_max(eq3: usize, eq6: usize) -> &'static [&'static str] {
    match (eq3, eq6) {
        (0, 0) => &["VC:H/VI:H/VA:H/CR:H/IR:H/AR:H"],
        (0, _) => &[
            "VC:H/VI:H/VA:L/CR:M/IR:M/AR:H",
            "VC:H/VI:H/VA:H/CR:M/IR:M/AR:M",
        ],
        (1, 0) => &[
            "VC:L/VI:H/VA:H/CR:H/IR:H/AR:H",
            "VC:H/VI:L/VA:H/CR:H/IR:H/AR:H",
        ],
        (1, _) => &[
            "VC:L/VI:H/VA:L/CR:H/IR:M/AR:H",
            "VC:L/VI:H/VA:H/CR:H/IR:M/AR:M",
            "VC:H/VI:L/VA:H/CR:M/IR:H/AR:M",
            "VC:H/VI:L/VA:L/CR:M/IR:H/AR:H",
            "VC:L/VI:L/VA:H/CR:H/IR:H/AR:M",
        ],
        _ => &["VC:L/VI:L/VA:L/CR:H/IR:H/AR:H"],
    }
}
fn eq4_max(l: usize) -> &'static [&'static str] {
    match l {
        0 => &["SC:H/SI:S/SA:S"],
        1 => &["SC:H/SI:H/SA:H"],
        _ => &["SC:L/SI:L/SA:L"],
    }
}

/// Depth of a MacroVector plus one: the severity distance from its
/// highest-severity vector to its lowest-severity one, counted as the FIRST
/// calculator counts it (`max_severity`).
fn depth1(l: usize) -> f64 {
    [1.0, 4.0, 5.0][l]
}
fn depth2(l: usize) -> f64 {
    [1.0, 2.0][l]
}
fn depth36(eq3: usize, eq6: usize) -> f64 {
    match (eq3, eq6) {
        (0, 0) => 7.0,
        (0, _) => 6.0,
        (1, _) => 8.0,
        _ => 10.0,
    }
}
fn depth4(l: usize) -> f64 {
    [6.0, 5.0, 4.0][l]
}

/// Per-metric severity distances of `vector` from one highest-severity
/// vector, appended to `out` in the order of `max`.
fn distances(vector: &BTreeMap<&str, f64>, max: &str, out: &mut Vec<f64>) {
    for part in max.split('/') {
        if let Some((k, v)) = part.split_once(':') {
            let mine = vector.get(k).copied().unwrap_or(0.0);
            out.push(mine - level(k, v).unwrap_or(0.0));
        }
    }
}

/// Sum of severity distances per class (EQ1, EQ2, EQ3+EQ6, EQ4) from the
/// first combination of highest-severity vectors the vector does not exceed
/// in any metric; the last combination when none qualifies.
fn class_distances(vector: &BTreeMap<&str, f64>, macro_vector: [usize; 6]) -> [f64; 4] {
    let [eq1, eq2, eq3, eq4, _, eq6] = macro_vector;
    let mut found = [0.0; 4];
    for m1 in eq1_max(eq1) {
        for m2 in eq2_max(eq2) {
            for m36 in eq36_max(eq3, eq6) {
                for m4 in eq4_max(eq4) {
                    let mut all = Vec::with_capacity(14);
                    let mut sums = [0.0; 4];
                    for (slot, max) in [m1, m2, m36, m4].into_iter().enumerate() {
                        let start = all.len();
                        distances(vector, max, &mut all);
                        sums[slot] = all[start..].iter().fold(0.0, |acc, d| acc + d);
                    }
                    found = sums;
                    if all.iter().all(|d| *d >= 0.0) {
                        return found;
                    }
                }
            }
        }
    }
    found
}

/// Score of the lower MacroVector one step down the given dimension, `None`
/// when it does not exist.
fn lower(l: [usize; 6], dim: usize) -> Option<f64> {
    let mut n = l;
    n[dim] += 1;
    lookup(n)
}

/// Scores the metrics of a v4.0 vector; `None` when it is malformed.
pub(crate) fn score(m: &BTreeMap<&str, &str>) -> Option<f64> {
    for (k, v) in m {
        if !allowed(k)?.contains(v) {
            return None;
        }
    }
    if MANDATORY.iter().any(|k| !m.contains_key(k)) {
        return None;
    }
    let get = |k: &str| effective(m, k);
    let (av, ac, at, pr, ui) = (get("AV"), get("AC"), get("AT"), get("PR"), get("UI"));
    let (vc, vi, va) = (get("VC"), get("VI"), get("VA"));
    let (sc, sa) = (get("SC"), effective(m, "SA"));
    let si = effective(m, "SI");
    let e = or_worst(m, "E", "A");
    let (cr, ir, ar) = (
        or_worst(m, "CR", "H"),
        or_worst(m, "IR", "H"),
        or_worst(m, "AR", "H"),
    );
    // No impact on the vulnerable or the subsequent system: score 0.
    if [vc, vi, va, sc, si, sa].iter().all(|v| *v == "N") {
        return Some(0.0);
    }
    let eq1 = if av == "N" && pr == "N" && ui == "N" {
        0
    } else if (av == "N" || pr == "N" || ui == "N") && av != "P" {
        1
    } else {
        2
    };
    let eq2 = usize::from(!(ac == "L" && at == "N"));
    let eq3 = if vc == "H" && vi == "H" {
        0
    } else if vc == "H" || vi == "H" || va == "H" {
        1
    } else {
        2
    };
    let eq4 = if si == "S" || sa == "S" {
        0
    } else if sc == "H" || si == "H" || sa == "H" {
        1
    } else {
        2
    };
    let eq5 = match e {
        "A" => 0,
        "P" => 1,
        _ => 2,
    };
    let eq6 = usize::from(
        !((cr == "H" && vc == "H") || (ir == "H" && vi == "H") || (ar == "H" && va == "H")),
    );
    let mv = [eq1, eq2, eq3, eq4, eq5, eq6];
    let own = lookup(mv)?;

    let vector: BTreeMap<&str, f64> = [
        ("AV", av),
        ("PR", pr),
        ("UI", ui),
        ("AC", ac),
        ("AT", at),
        ("VC", vc),
        ("VI", vi),
        ("VA", va),
        ("CR", cr),
        ("IR", ir),
        ("AR", ar),
        ("SC", sc),
        ("SI", si),
        ("SA", sa),
    ]
    .into_iter()
    .filter_map(|(k, v)| Some((k, level(k, v)?)))
    .collect();
    let [d1, d2, d36, d4] = class_distances(&vector, mv);

    // Lower MacroVector per dimension; for EQ3+EQ6 at 00 the higher of the
    // two neighbours (01 and 10).
    let eq36_lower = match (eq3, eq6) {
        (0, 0) => match (lower(mv, 5), lower(mv, 2)) {
            (Some(a), Some(b)) => Some(if a > b { a } else { b }),
            (a, b) => a.or(b),
        },
        (1, 0) => lower(mv, 5),
        (2, _) => None,
        _ => lower(mv, 2),
    };
    let step = 0.1;
    let dims = [
        (lower(mv, 0), d1 / (depth1(eq1) * step)),
        (lower(mv, 1), d2 / (depth2(eq2) * step)),
        (eq36_lower, d36 / (depth36(eq3, eq6) * step)),
        (lower(mv, 3), d4 / (depth4(eq4) * step)),
        // EQ5 has a single metric: its share is always 0, but the dimension
        // still counts towards the mean.
        (lower(mv, 4), 0.0),
    ];
    let mut sum = 0.0;
    let mut n = 0_u32;
    for (next, share) in dims {
        if let Some(next) = next {
            sum += (own - next) * share;
            n += 1;
        }
    }
    let mean = if n == 0 { 0.0 } else { sum / f64::from(n) };
    let value = (own - mean).clamp(0.0, 10.0);
    Some((value * 10.0).round() / 10.0)
}
