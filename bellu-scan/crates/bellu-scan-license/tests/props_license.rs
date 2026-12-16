//! Properties 71 (SPDX expression evaluation) and 72 (license normalization).
use std::collections::BTreeSet;

use bellu_scan_license::{
    Expr, NOASSERTION, Policy, Verdict, normalize, normalize_all, normalize_str,
};
use proptest::prelude::*;

// ---------------------------------------------------------------- P71

const IDS: [&str; 8] = [
    "MIT",
    "Apache-2.0",
    "GPL-3.0-only",
    "BSD-3-Clause",
    "ISC",
    "MPL-2.0",
    "LGPL-2.1-only",
    "Zlib",
];
const REFS: [&str; 3] = [
    "LicenseRef-a",
    "LicenseRef-B.1",
    "DocumentRef-d:LicenseRef-c",
];
const EXCEPTIONS: [&str; 2] = ["Classpath-exception-2.0", "LLVM-exception"];

fn names() -> Vec<&'static str> {
    IDS.iter().chain(REFS.iter()).copied().collect()
}

fn leaf() -> impl Strategy<Value = Expr> {
    prop_oneof![
        4 => proptest::sample::select(IDS.to_vec()).prop_map(|id| Expr::License { id: id.into(), plus: false }),
        1 => proptest::sample::select(IDS.to_vec()).prop_map(|id| Expr::License { id: id.into(), plus: true }),
        2 => proptest::sample::select(REFS.to_vec()).prop_map(|r| Expr::Ref(r.into())),
        2 => (proptest::sample::select(IDS.to_vec()), proptest::sample::select(EXCEPTIONS.to_vec()))
            .prop_map(|(id, e)| Expr::With {
                license: Box::new(Expr::License { id: id.into(), plus: false }),
                exception: e.into(),
            }),
    ]
}

/// Expressions in the shape the parser produces: no `And` directly inside an
/// `And`, no `Or` directly inside an `Or`, at least two operands.
fn expr() -> impl Strategy<Value = Expr> {
    leaf().prop_recursive(4, 24, 3, |inner| {
        prop_oneof![
            prop::collection::vec(inner.clone(), 2..4)
                .prop_map(|v| Expr::And(v.into_iter().map(strip_and).collect())),
            prop::collection::vec(inner, 2..4)
                .prop_map(|v| Expr::Or(v.into_iter().map(strip_or).collect())),
        ]
    })
}
/// Wraps a same-operator child so that it does not merge into its parent.
fn strip_and(e: Expr) -> Expr {
    match e {
        Expr::And(v) => Expr::Or(vec![Expr::And(v), Expr::Ref("LicenseRef-w".into())]),
        e => e,
    }
}
fn strip_or(e: Expr) -> Expr {
    match e {
        Expr::Or(v) => Expr::And(vec![Expr::Or(v), Expr::Ref("LicenseRef-w".into())]),
        e => e,
    }
}

/// Independent model of Req 28.3 to 28.5: a license is a name; `WITH` counts
/// its license; `OR` holds when one operand does, `AND` when all do.
fn holds(e: &Expr, set: &BTreeSet<&str>) -> bool {
    match e {
        Expr::License { id, .. } => set.contains(id.as_str()),
        Expr::Ref(r) => set.contains(r.as_str()),
        Expr::With { license, .. } => holds(license, set),
        Expr::And(v) => v.iter().all(|x| holds(x, set)),
        Expr::Or(v) => v.iter().any(|x| holds(x, set)),
    }
}
/// Denied: the expression cannot be satisfied without a denied license.
fn denied(e: &Expr, deny: &BTreeSet<&str>) -> bool {
    match e {
        Expr::License { id, .. } => deny.contains(id.as_str()),
        Expr::Ref(r) => deny.contains(r.as_str()),
        Expr::With { license, .. } => denied(license, deny),
        Expr::And(v) => v.iter().any(|x| denied(x, deny)),
        Expr::Or(v) => v.iter().all(|x| denied(x, deny)),
    }
}

fn reversed(e: &Expr) -> Expr {
    match e {
        Expr::And(v) => Expr::And(v.iter().rev().map(reversed).collect()),
        Expr::Or(v) => Expr::Or(v.iter().rev().map(reversed).collect()),
        e => e.clone(),
    }
}

fn subset() -> impl Strategy<Value = BTreeSet<&'static str>> {
    prop::collection::btree_set(proptest::sample::select(names()), 0..6)
}

proptest! {
    #![proptest_config(ProptestConfig::with_cases(256))]

    // Feature: bellu-scan, Property 71: SPDX expression evaluation
    /// **Validates: Requirements 28.3, 28.4, 28.5, 28.7**
    #[test]
    fn prop71_policy_evaluates_expressions(
        e in expr(),
        allow in subset(),
        deny in subset(),
    ) {
        let al: Vec<&str> = allow.iter().copied().collect();
        let dl: Vec<&str> = deny.iter().copied().collect();
        let policy = Policy::new(&al, &dl).unwrap();
        let want = if !deny.is_empty() && denied(&e, &deny) {
            Verdict::Denied
        } else if !allow.is_empty() && !holds(&e, &allow) {
            Verdict::NotAllowed
        } else {
            Verdict::Permitted
        };
        prop_assert_eq!(policy.evaluate(Some(&e)), want);
        // Operand order never changes the verdict.
        prop_assert_eq!(policy.evaluate(Some(&reversed(&e))), want);
        // The verdict does not depend on how the expression was written.
        let reparsed = Expr::parse(&e.to_string()).unwrap();
        prop_assert_eq!(policy.evaluate(Some(&reparsed)), want);
        // Empty lists permit everything.
        prop_assert_eq!(Policy::default().evaluate(Some(&e)), Verdict::Permitted);
    }

    // Feature: bellu-scan, Property 71: SPDX expression evaluation
    /// **Validates: Requirements 28.5, 28.6**
    #[test]
    fn prop71_expression_display_parses_back(e in expr()) {
        let text = e.to_string();
        let parsed = Expr::parse(&text).unwrap();
        prop_assert_eq!(&parsed, &e);
        prop_assert_eq!(parsed.to_string(), text);
    }

    // Feature: bellu-scan, Property 71: SPDX expression evaluation
    /// **Validates: Requirements 28.5**
    #[test]
    fn prop71_parse_ignores_id_case_and_spacing(
        e in expr(),
        flips in prop::collection::vec(any::<bool>(), 400),
        pad in "[ \t]{1,3}",
    ) {
        // Lower-case every id and exception, widen every space; operators stay
        // upper-case as SPDX requires.
        let text = e.to_string();
        let mut i = 0;
        let mangled: String = text
            .split(' ')
            .map(|w| {
                i += 1;
                if matches!(w, "AND" | "OR" | "WITH") || w.contains("Ref-") || w.contains('(') {
                    w.to_owned()
                } else if flips[i % flips.len()] {
                    w.to_ascii_lowercase()
                } else {
                    w.to_owned()
                }
            })
            .collect::<Vec<_>>()
            .join(&pad);
        if let Ok(p) = Expr::parse(&mangled) {
            prop_assert_eq!(p, e);
        } else {
            prop_assert!(false, "does not parse: {mangled:?}");
        }
    }

    // Feature: bellu-scan, Property 71: SPDX expression evaluation
    /// **Validates: Requirements 28.7**
    #[test]
    fn prop71_list_values_are_valid_ids_only(
        id in proptest::sample::select(IDS.to_vec()),
        upper in any::<bool>(),
        junk in "[A-Za-z]{1,6}( (OR|AND) [A-Za-z]{1,6})?",
    ) {
        let v = if upper { id.to_ascii_uppercase() } else { id.to_ascii_lowercase() };
        prop_assert!(Policy::new(&[v.as_str()], &[] as &[&str]).is_ok());
        prop_assert!(Policy::new(&[] as &[&str], &[v.as_str()]).is_ok());
        // Anything that is not an SPDX id, LicenseRef or NOASSERTION is named in the error.
        let bad = format!("Not-An-Id-{junk}");
        prop_assert_eq!(
            Policy::new(&[v.as_str(), bad.as_str()], &[] as &[&str]).unwrap_err(),
            bad
        );
    }

    // Feature: bellu-scan, Property 71: SPDX expression evaluation
    /// **Validates: Requirements 28.4, 28.6**
    #[test]
    fn prop71_noassertion_is_matched_by_name(allow in any::<bool>(), listed in any::<bool>(), other in any::<bool>()) {
        let mut names: Vec<&str> = Vec::new();
        if listed { names.push("noassertion"); }
        if other { names.push("MIT"); }
        let (a, d): (&[&str], &[&str]) = if allow { (names.as_slice(), &[]) } else { (&[], names.as_slice()) };
        let p = Policy::new(a, d).unwrap();
        let want = if names.is_empty() {
            Verdict::Permitted
        } else if allow {
            if listed { Verdict::Permitted } else { Verdict::NotAllowed }
        } else if listed {
            Verdict::Denied
        } else {
            Verdict::Permitted
        };
        prop_assert_eq!(p.evaluate(None), want);
    }
}

// ---------------------------------------------------------------- P72

/// (spelling, SPDX expression it must map to).
const KNOWN: [(&str, &str); 22] = [
    ("MIT", "MIT"),
    ("MIT License", "MIT"),
    ("The MIT Licence", "MIT"),
    ("Expat", "MIT"),
    ("Apache-2.0", "Apache-2.0"),
    ("Apache License, Version 2.0", "Apache-2.0"),
    ("Apache Software License", "Apache-2.0"),
    ("ASL 2.0", "Apache-2.0"),
    ("BSD", "BSD-3-Clause"),
    ("New BSD License", "BSD-3-Clause"),
    ("Simplified BSD License", "BSD-2-Clause"),
    ("GPL-2.0", "GPL-2.0-only"),
    ("GPL-2.0+", "GPL-2.0-or-later"),
    ("GPLv3", "GPL-3.0-only"),
    ("LGPL 3", "LGPL-3.0-only"),
    ("Mozilla Public License 2.0", "MPL-2.0"),
    ("Eclipse Public License 2.0", "EPL-2.0"),
    ("Python Software Foundation License", "PSF-2.0"),
    ("CC0 1.0 Universal", "CC0-1.0"),
    ("Boost Software License 1.0", "BSL-1.0"),
    ("Unlicense", "Unlicense"),
    ("ISC", "ISC"),
];

fn recase(s: &str, flips: &[bool]) -> String {
    s.chars()
        .zip(flips.iter().cycle())
        .map(|(c, up)| {
            if *up {
                c.to_ascii_uppercase()
            } else {
                c.to_ascii_lowercase()
            }
        })
        .collect()
}
/// Surrounds the text with white space and widens every inner space.
fn respace(s: &str, lead: &str, inner: &str, trail: &str) -> String {
    format!(
        "{lead}{}{trail}",
        s.split(' ').collect::<Vec<_>>().join(inner)
    )
}

fn raw_text() -> impl Strategy<Value = String> {
    prop_oneof![
        "\\PC{0,40}",
        "[A-Za-z0-9 ,.()/:+_-]{0,40}",
        proptest::sample::select(KNOWN.to_vec()).prop_map(|(s, _)| s.to_owned()),
        (
            proptest::sample::select(KNOWN.to_vec()),
            proptest::sample::select(vec![" OR ", " AND ", " or ", " WITH "]),
            "[A-Za-z0-9 .-]{0,12}"
        )
            .prop_map(|((a, _), op, b)| format!("{a}{op}{b}")),
        proptest::sample::select(vec![
            "",
            "none",
            "UNKNOWN",
            "NOASSERTION",
            "(",
            ")",
            "OR",
            "MIT OR",
            "http://x.y/z",
        ])
        .prop_map(str::to_owned),
    ]
}

proptest! {
    #![proptest_config(ProptestConfig::with_cases(512))]

    // Feature: bellu-scan, Property 72: License normalization
    /// **Validates: Requirements 28.2, 28.6, 28.8**
    #[test]
    fn prop72_result_is_a_valid_expression_and_a_fixed_point(raw in raw_text()) {
        let out = normalize_str(&raw);
        match normalize(&raw) {
            None => prop_assert_eq!(&out, NOASSERTION),
            Some(e) => {
                prop_assert_eq!(&e.to_string(), &out);
                prop_assert!(Expr::parse(&out).is_ok(), "{out:?} does not parse");
            }
        }
        prop_assert_eq!(normalize_str(&out), out);
    }

    // Feature: bellu-scan, Property 72: License normalization
    /// **Validates: Requirements 28.2**
    #[test]
    fn prop72_known_names_map_to_spdx_ignoring_case_and_spacing(
        k in 0usize..KNOWN.len(),
        flips in prop::collection::vec(any::<bool>(), 1..8),
        lead in "[ \t]{0,3}",
        inner in "[ \t]{1,3}",
        trail in "[ \t]{0,3}",
    ) {
        let (name, want) = KNOWN[k];
        prop_assert_eq!(normalize_str(name), want);
        let varied = respace(&recase(name, &flips), &lead, &inner, &trail);
        prop_assert_eq!(normalize_str(&varied), want, "{:?}", varied);
    }

    // Feature: bellu-scan, Property 72: License normalization
    /// **Validates: Requirements 28.2, 28.6**
    #[test]
    fn prop72_expressions_normalize_per_operand(
        a in 0usize..KNOWN.len(),
        b in 0usize..KNOWN.len(),
        and in any::<bool>(),
        flips in prop::collection::vec(any::<bool>(), 1..8),
    ) {
        let (op, sep) = if and { ("AND", " and ") } else { ("OR", " or ") };
        let want = format!("{} {op} {}", KNOWN[a].1, KNOWN[b].1);
        let raw = format!("{}{sep}{}", recase(KNOWN[a].0, &flips), recase(KNOWN[b].0, &flips));
        prop_assert_eq!(normalize_str(&raw), want);
    }

    // Feature: bellu-scan, Property 72: License normalization
    /// **Validates: Requirements 28.2, 28.6**
    #[test]
    fn prop72_several_licenses_combine_without_repeats(
        picks in prop::collection::vec(0usize..KNOWN.len(), 0..5),
        blanks in 0usize..3,
    ) {
        let mut raws: Vec<&str> = picks.iter().map(|i| KNOWN[*i].0).collect();
        raws.extend(std::iter::repeat_n("", blanks));
        let all = normalize_all(&raws);
        match &all {
            None => prop_assert!(picks.is_empty()),
            Some(e) => prop_assert!(Expr::parse(&e.to_string()).is_ok()),
        }
        // Each distinct license appears once, in first-seen order.
        let mut seen: Vec<&str> = Vec::new();
        for i in &picks {
            if !seen.contains(&KNOWN[*i].1) { seen.push(KNOWN[*i].1); }
        }
        if let Some(e) = &all {
            let leaves: Vec<String> = match e {
                Expr::And(v) => v.iter().map(ToString::to_string).collect(),
                one => vec![one.to_string()],
            };
            prop_assert_eq!(leaves, seen.iter().map(ToString::to_string).collect::<Vec<_>>());
        }
        // Repeating the list changes nothing.
        let twice: Vec<&str> = raws.iter().chain(raws.iter()).copied().collect();
        prop_assert_eq!(normalize_all(&twice), all);
    }
}
