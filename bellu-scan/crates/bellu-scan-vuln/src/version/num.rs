//! Arbitrary-size unsigned decimal numbers, compared without overflow.

use std::cmp::Ordering;

/// A run of ASCII digits with leading zeros removed.
#[derive(Clone, Debug, PartialEq, Eq, Hash)]
pub(crate) struct Num(String);

impl Num {
    /// Parses a non-empty run of ASCII digits.
    pub(crate) fn parse(s: &str) -> Option<Num> {
        if s.is_empty() || !s.bytes().all(|b| b.is_ascii_digit()) {
            return None;
        }
        let t = s.trim_start_matches('0');
        Some(Num(if t.is_empty() { "0" } else { t }.to_string()))
    }

    pub(crate) fn zero() -> Num {
        Num("0".to_string())
    }

    pub(crate) fn is_zero(&self) -> bool {
        self.0 == "0"
    }
}

impl Ord for Num {
    fn cmp(&self, other: &Self) -> Ordering {
        self.0
            .len()
            .cmp(&other.0.len())
            .then_with(|| self.0.cmp(&other.0))
    }
}

impl PartialOrd for Num {
    fn partial_cmp(&self, other: &Self) -> Option<Ordering> {
        Some(self.cmp(other))
    }
}
