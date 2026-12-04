//! Composer (Packagist) versions: Composer's normalization followed by the
//! ordering of PHP `version_compare` (Req 15.15).
//!
//! Normalization as Composer does it: a leading `v` is dropped, the numeric
//! core is padded to four parts (`1.0` = `1.0.0` = `1.0.0.0`) and stability
//! words are compared without regard to case. The rest follows PHP: `-`, `_`
//! and `+` become separators, a separator is inserted between digits and
//! letters, and the pieces compare as
//! `unknown word < dev < alpha = a < beta = b < RC < number < patch = pl = p`.
//! A word matches by prefix, as in PHP (`patch` is `p`, `alpha2` is `alpha`).
//! When one version runs out of pieces, the next piece of the other decides:
//! a number makes it greater, a word compares against "number" (so
//! `1.0-beta < 1.0 < 1.0-p1`). Branch versions (`dev-main`, `1.x-dev`) name a
//! moving target, not a release, and are rejected.
use std::cmp::Ordering;

use super::num::Num;

/// Weight of a number in the PHP special-form order.
const NUMBER: i8 = 4;

#[derive(Clone, Debug, PartialEq, Eq)]
enum Piece {
    Num(Num),
    /// The special-form weight of a word: -6 for an unknown word, then
    /// `dev` 0, `alpha` 1, `beta` 2, `RC` 3, `patch` 5.
    Word(i8),
}

/// A parsed Composer version.
#[derive(Clone, Debug, PartialEq, Eq)]
pub(crate) struct Composer(Vec<Piece>);

fn weigh(word: &str) -> i8 {
    // PHP checks the forms in this order and takes the first prefix match.
    const FORMS: [(&str, i8); 8] = [
        ("dev", 0),
        ("alpha", 1),
        ("a", 1),
        ("beta", 2),
        ("b", 2),
        ("rc", 3),
        ("pl", 5),
        ("p", 5),
    ];
    FORMS
        .iter()
        .find(|(f, _)| word.starts_with(f))
        .map_or(-6, |(_, w)| *w)
}

impl Composer {
    pub(crate) fn parse(input: &str) -> Result<Composer, String> {
        let s = input.trim();
        let lower = s.to_ascii_lowercase();
        if lower.starts_with("dev-") || lower.ends_with("x-dev") || lower.ends_with(".x") {
            return Err("branch versions are not releases".to_string());
        }
        let s = s.strip_prefix(['v', 'V']).unwrap_or(s);
        if s.is_empty() || !s.as_bytes()[0].is_ascii_digit() {
            return Err("must start with a number".to_string());
        }
        if !s
            .bytes()
            .all(|b| b.is_ascii_alphanumeric() || matches!(b, b'.' | b'-' | b'_' | b'+'))
        {
            return Err("invalid character".to_string());
        }
        // Split into runs of digits and runs of letters; `.-_+` only separate.
        let mut tokens: Vec<String> = Vec::new();
        let mut cur = String::new();
        for c in s.chars() {
            let sep = matches!(c, '.' | '-' | '_' | '+');
            let switch = cur
                .chars()
                .last()
                .is_some_and(|p| p.is_ascii_digit() != c.is_ascii_digit());
            if (sep || switch) && !cur.is_empty() {
                tokens.push(std::mem::take(&mut cur));
            }
            if !sep {
                cur.push(c.to_ascii_lowercase());
            }
        }
        if !cur.is_empty() {
            tokens.push(cur);
        }
        let core = s
            .find(|c: char| !(c.is_ascii_digit() || c == '.'))
            .map_or(s, |i| &s[..i]);
        let core_parts = core.split('.').filter(|p| !p.is_empty()).count();
        let mut pieces: Vec<Piece> = Vec::with_capacity(tokens.len() + 3);
        let pad = |pieces: &mut Vec<Piece>| {
            for _ in core_parts..4 {
                pieces.push(Piece::Num(Num::zero()));
            }
        };
        for (i, t) in tokens.iter().enumerate() {
            if i == core_parts {
                pad(&mut pieces);
            }
            pieces.push(match Num::parse(t) {
                Some(n) => Piece::Num(n),
                None => Piece::Word(weigh(t)),
            });
        }
        if tokens.len() == core_parts {
            pad(&mut pieces);
        }
        Ok(Composer(pieces))
    }
}

/// Sort key of a piece; the end of a version sorts as a number below 0.
fn key(p: Option<&Piece>) -> (i8, Option<&Num>) {
    match p {
        Some(Piece::Num(n)) => (NUMBER, Some(n)),
        Some(Piece::Word(w)) => (*w, None),
        None => (NUMBER, None),
    }
}

impl Ord for Composer {
    fn cmp(&self, other: &Self) -> Ordering {
        let n = self.0.len().max(other.0.len());
        for i in 0..n {
            match key(self.0.get(i)).cmp(&key(other.0.get(i))) {
                Ordering::Equal => {}
                o => return o,
            }
        }
        Ordering::Equal
    }
}

impl PartialOrd for Composer {
    fn partial_cmp(&self, other: &Self) -> Option<Ordering> {
        Some(self.cmp(other))
    }
}
