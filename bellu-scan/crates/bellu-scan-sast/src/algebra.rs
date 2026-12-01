//! Match algebra over `(span, bindings)` sets (design: SAST_Engine "Pattern
//! matching"; Study_Note sast.md finding 2).
//!
//! Every matcher returns a normalized set (sorted, no duplicates). The
//! operators are set operations, so their results do not depend on operand
//! order, which keeps nesting predictable (Req 17.6):
//!
//! - `any` is the union;
//! - `all` joins sets on equal span and compatible bindings;
//! - `inside` keeps matches contained in a span of the inner set;
//! - `not` removes matches that overlap a span of the inner set (or, for
//!   `not inside`, lie in one) with compatible bindings.
use std::collections::{BTreeMap, HashMap};

/// Metavariable name (with the `$`) to the source text it is bound to.
pub type Bindings = BTreeMap<String, String>;

/// One match: a byte span of the source and the metavariables it binds.
#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Hash)]
pub struct Match {
    pub start: usize,
    pub end: usize,
    pub bindings: Bindings,
}

impl Match {
    pub fn new(start: usize, end: usize, bindings: Bindings) -> Self {
        Match {
            start,
            end,
            bindings,
        }
    }

    fn contains(&self, inner: &Match) -> bool {
        self.start <= inner.start && inner.end <= self.end
    }

    fn overlaps(&self, other: &Match) -> bool {
        self.start < other.end && other.start < self.end
    }
}

/// True when no metavariable bound on both sides has two different values.
pub fn compatible(a: &Bindings, b: &Bindings) -> bool {
    let (small, big) = if a.len() <= b.len() { (a, b) } else { (b, a) };
    small.iter().all(|(k, v)| big.get(k).is_none_or(|w| w == v))
}

/// The union of two compatible binding sets; `None` when they disagree.
pub fn merge(a: &Bindings, b: &Bindings) -> Option<Bindings> {
    if !compatible(a, b) {
        return None;
    }
    let mut out = a.clone();
    out.extend(b.iter().map(|(k, v)| (k.clone(), v.clone())));
    Some(out)
}

/// Sorts and removes duplicates.
pub fn normalize(mut v: Vec<Match>) -> Vec<Match> {
    v.sort();
    v.dedup();
    v
}

/// `any`: union of the operand sets.
pub fn union(sets: impl IntoIterator<Item = Vec<Match>>) -> Vec<Match> {
    normalize(sets.into_iter().flatten().collect())
}

/// `all` over positive terms: same span, compatible bindings, merged.
pub fn join(a: &[Match], b: &[Match]) -> Vec<Match> {
    let mut by_span: HashMap<(usize, usize), Vec<&Match>> = HashMap::new();
    for m in b {
        by_span.entry((m.start, m.end)).or_default().push(m);
    }
    let mut out = Vec::new();
    for x in a {
        let Some(peers) = by_span.get(&(x.start, x.end)) else {
            continue;
        };
        for y in peers {
            if let Some(bindings) = merge(&x.bindings, &y.bindings) {
                out.push(Match::new(x.start, x.end, bindings));
            }
        }
    }
    normalize(out)
}

/// `inside`: each match contained in a compatible inner match, with the
/// inner bindings merged in.
pub fn keep_inside(ms: &[Match], inner: &[Match]) -> Vec<Match> {
    let mut out = Vec::new();
    for m in ms {
        for q in inner {
            if q.contains(m)
                && let Some(bindings) = merge(&m.bindings, &q.bindings)
            {
                out.push(Match::new(m.start, m.end, bindings));
            }
        }
    }
    normalize(out)
}

/// `not`: drops matches that overlap a compatible match of `neg`.
pub fn remove_overlapping(ms: &[Match], neg: &[Match]) -> Vec<Match> {
    ms.iter()
        .filter(|m| {
            !neg.iter()
                .any(|q| q.overlaps(m) && compatible(&m.bindings, &q.bindings))
        })
        .cloned()
        .collect()
}

/// `not inside`: drops matches contained in a compatible match of `neg`.
pub fn remove_inside(ms: &[Match], neg: &[Match]) -> Vec<Match> {
    ms.iter()
        .filter(|m| {
            !neg.iter()
                .any(|q| q.contains(m) && compatible(&m.bindings, &q.bindings))
        })
        .cloned()
        .collect()
}

#[cfg(test)]
mod tests {
    use super::*;

    fn m(s: usize, e: usize, b: &[(&str, &str)]) -> Match {
        Match::new(
            s,
            e,
            b.iter()
                .map(|(k, v)| ((*k).to_owned(), (*v).to_owned()))
                .collect(),
        )
    }

    #[test]
    fn join_requires_equal_span_and_agreeing_bindings() {
        let a = vec![m(0, 5, &[("$X", "a")]), m(6, 9, &[])];
        let b = vec![
            m(0, 5, &[("$X", "a"), ("$Y", "b")]),
            m(0, 5, &[("$X", "z")]),
        ];
        assert_eq!(join(&a, &b), vec![m(0, 5, &[("$X", "a"), ("$Y", "b")])]);
        assert_eq!(join(&a, &b), join(&b, &a));
    }

    #[test]
    fn not_uses_overlap_and_inside_uses_containment() {
        let ms = vec![m(10, 20, &[]), m(30, 40, &[])];
        assert_eq!(
            remove_overlapping(&ms, &[m(15, 16, &[])]),
            vec![m(30, 40, &[])]
        );
        // A neighbour that only touches does not overlap.
        assert_eq!(remove_overlapping(&ms, &[m(20, 25, &[])]).len(), 2);
        assert_eq!(remove_inside(&ms, &[m(0, 25, &[])]), vec![m(30, 40, &[])]);
        assert_eq!(remove_inside(&ms, &[m(12, 25, &[])]).len(), 2);
    }

    #[test]
    fn keep_inside_merges_inner_bindings() {
        let out = keep_inside(&[m(5, 6, &[])], &[m(0, 10, &[("$F", "main")])]);
        assert_eq!(out, vec![m(5, 6, &[("$F", "main")])]);
        assert!(keep_inside(&[m(5, 12, &[])], &[m(0, 10, &[])]).is_empty());
    }

    mod props {
        use super::*;
        use proptest::prelude::*;

        fn arb_match() -> impl Strategy<Value = Match> {
            (
                0usize..6,
                1usize..4,
                prop::collection::btree_map("\\$[XY]", "[ab]", 0..3),
            )
                .prop_map(|(s, l, b)| Match::new(s, s + l, b))
        }

        fn arb_set() -> impl Strategy<Value = Vec<Match>> {
            prop::collection::vec(arb_match(), 0..8).prop_map(normalize)
        }

        proptest! {
            /// Operand order never changes the result (Req 17.6).
            #[test]
            fn join_and_union_are_order_independent(a in arb_set(), b in arb_set(), c in arb_set()) {
                prop_assert_eq!(join(&a, &b), join(&b, &a));
                prop_assert_eq!(join(&join(&a, &b), &c), join(&a, &join(&b, &c)));
                prop_assert_eq!(union([a.clone(), b.clone()]), union([b, a]));
            }
        }
    }
}
