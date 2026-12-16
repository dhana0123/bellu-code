//! Literal prefilter (design: SAST_Engine "Pattern matching"; Study_Note
//! finding 3). Each rule yields a boolean formula over literal strings that
//! any file it can match must contain. One aho-corasick pass over the file
//! bytes finds which literals occur; a rule whose formula fails never
//! touches the parse tree.
//!
//! Literals are identifier names (the last segment of a callee, a method,
//! attribute, function or parameter name, a keyword argument name). The last
//! segment is used because an import alias can rename everything before it
//! but the called name itself stays in the source, at least in the import.
use std::collections::{BTreeSet, HashSet};

use aho_corasick::{AhoCorasick, MatchKind};

/// Boolean formula over required literals.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Required {
    /// Nothing is required: always a candidate.
    Always,
    Lit(String),
    And(Vec<Required>),
    Or(Vec<Required>),
}

impl Required {
    pub fn and(parts: Vec<Required>) -> Required {
        let mut v: Vec<Required> = parts
            .into_iter()
            .filter(|p| *p != Required::Always)
            .collect();
        v.dedup();
        match v.len() {
            0 => Required::Always,
            1 => v.remove(0),
            _ => Required::And(v),
        }
    }

    pub fn or(parts: Vec<Required>) -> Required {
        if parts.is_empty() || parts.contains(&Required::Always) {
            return Required::Always;
        }
        let mut v = parts;
        v.dedup();
        if v.len() == 1 {
            return v.remove(0);
        }
        Required::Or(v)
    }

    /// Every literal named in the formula.
    pub fn literals(&self, out: &mut BTreeSet<String>) {
        match self {
            Required::Always => {}
            Required::Lit(s) => {
                out.insert(s.clone());
            }
            Required::And(v) | Required::Or(v) => v.iter().for_each(|p| p.literals(out)),
        }
    }

    /// True when the file (given the literals found in it) can match.
    pub fn satisfied(&self, present: &HashSet<&str>) -> bool {
        match self {
            Required::Always => true,
            Required::Lit(s) => present.contains(s.as_str()),
            Required::And(v) => v.iter().all(|p| p.satisfied(present)),
            Required::Or(v) => v.iter().any(|p| p.satisfied(present)),
        }
    }
}

/// One automaton over the literals of all rules.
pub struct Prefilter {
    literals: Vec<String>,
    automaton: Option<AhoCorasick>,
}

impl Prefilter {
    pub fn new(formulas: &[&Required]) -> Result<Self, String> {
        let mut set = BTreeSet::new();
        formulas.iter().for_each(|f| f.literals(&mut set));
        let literals: Vec<String> = set.into_iter().collect();
        let automaton = if literals.is_empty() {
            None
        } else {
            Some(
                AhoCorasick::builder()
                    .match_kind(MatchKind::Standard)
                    .build(&literals)
                    .map_err(|e| format!("prefilter: {e}"))?,
            )
        };
        Ok(Prefilter {
            literals,
            automaton,
        })
    }

    /// The literals that occur in `hay`.
    pub fn present(&self, hay: &[u8]) -> HashSet<&str> {
        let mut out = HashSet::new();
        if let Some(a) = &self.automaton {
            for m in a.find_overlapping_iter(hay) {
                out.insert(self.literals[m.pattern().as_usize()].as_str());
                if out.len() == self.literals.len() {
                    break;
                }
            }
        }
        out
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn lit(s: &str) -> Required {
        Required::Lit(s.into())
    }

    #[test]
    fn formula_semantics_and_simplification() {
        let f = Required::and(vec![
            lit("run"),
            Required::or(vec![lit("shell"), lit("check")]),
            Required::Always,
        ]);
        let pf = Prefilter::new(&[&f]).unwrap();
        assert!(f.satisfied(&pf.present(b"x.run(a, shell=True)")));
        assert!(!f.satisfied(&pf.present(b"x.run(a)")));
        assert!(!f.satisfied(&pf.present(b"shell")));
        assert_eq!(
            Required::or(vec![lit("a"), Required::Always]),
            Required::Always
        );
        assert_eq!(Required::and(vec![Required::Always]), Required::Always);
        assert!(Required::Always.satisfied(&HashSet::new()));
    }
}
