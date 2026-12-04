//! Alpine package ordering (apk-tools):
//! `digits{.digits}[letter]{_suffix[digits]}[~hash][-rN]`.
//!
//! Numeric components after the first that start with `0` are decimal fractions
//! (`1.01` sorts below `1.1`), so they are compared as text with trailing zeros
//! removed and sort below every ordinary number. Missing components, suffix numbers
//! and the release count as 0, which keeps the order total (the reference comparer
//! only looks at the release when both sides have one). The commit hash is parsed and
//! ignored.

use std::cmp::Ordering;

use super::num::Num;

/// A numeric component. `Frac` (variant order) sorts below `Int`.
#[derive(Clone, Debug, PartialEq, Eq, PartialOrd, Ord)]
enum Comp {
    Frac(String),
    Int(Num),
}

/// Suffix names in order. `none` is the position of "no suffix".
const SUFFIXES: [&str; 9] = ["alpha", "beta", "pre", "rc", "cvs", "svn", "git", "hg", "p"];
const NONE_WEIGHT: usize = 4;

#[derive(Clone, Debug, PartialEq, Eq)]
pub(crate) struct Apk {
    comps: Vec<Comp>,
    letter: Option<u8>,
    suffixes: Vec<(usize, Num)>,
    release: Num,
}

fn weight(name: &str) -> usize {
    let i = SUFFIXES.iter().position(|s| *s == name).unwrap_or(0);
    if i >= NONE_WEIGHT { i + 1 } else { i }
}

fn digits(b: &[u8], i: usize) -> usize {
    i + b[i..].iter().take_while(|c| c.is_ascii_digit()).count()
}

impl Apk {
    pub(crate) fn parse(input: &str) -> Result<Apk, String> {
        let mut s = input.trim();
        if s.len() >= 2
            && matches!(s.as_bytes()[0], b'v' | b'V')
            && s.as_bytes()[1].is_ascii_digit()
        {
            s = &s[1..];
        }
        let b = s.as_bytes();
        if !b.first().is_some_and(u8::is_ascii_digit) {
            return Err("must start with a digit".to_string());
        }
        let mut comps = Vec::new();
        let mut i = 0;
        loop {
            let j = digits(b, i);
            let text = &s[i..j];
            comps.push(if comps.is_empty() {
                Comp::Int(Num::parse(text).ok_or("bad number")?)
            } else if text.starts_with('0') {
                Comp::Frac(text.trim_end_matches('0').to_string())
            } else {
                Comp::Int(Num::parse(text).ok_or("bad number")?)
            });
            i = j;
            if b.get(i) == Some(&b'.') && b.get(i + 1).is_some_and(u8::is_ascii_digit) {
                i += 1;
            } else {
                break;
            }
        }
        let letter = match b.get(i) {
            Some(c) if c.is_ascii_lowercase() => {
                i += 1;
                Some(*c)
            }
            _ => None,
        };
        let mut suffixes = Vec::new();
        while b.get(i) == Some(&b'_') {
            let name_end = i
                + 1
                + b[i + 1..]
                    .iter()
                    .take_while(|c| c.is_ascii_lowercase())
                    .count();
            let name = &s[i + 1..name_end];
            if !SUFFIXES.contains(&name) {
                return Err(format!("unknown suffix `_{name}`"));
            }
            let end = digits(b, name_end);
            let n = if end == name_end {
                Num::zero()
            } else {
                Num::parse(&s[name_end..end]).ok_or("bad number")?
            };
            suffixes.push((weight(name), n));
            i = end;
        }
        if b.get(i) == Some(&b'~') {
            let end = i
                + 1
                + b[i + 1..]
                    .iter()
                    .take_while(|c| c.is_ascii_hexdigit())
                    .count();
            if end == i + 1 {
                return Err("empty commit hash".to_string());
            }
            i = end;
        }
        let mut release = Num::zero();
        if s[i..].starts_with("-r") {
            let end = digits(b, i + 2);
            if end > i + 2 {
                release = Num::parse(&s[i + 2..end]).ok_or("bad number")?;
            }
            i = end;
        }
        if i != b.len() {
            return Err(format!("unexpected `{}`", &s[i..]));
        }
        // `1.0` equals `1`: drop trailing zero components after the first.
        while comps.len() > 1 && comps.last() == Some(&Comp::Frac(String::new())) {
            comps.pop();
        }
        Ok(Apk {
            comps,
            letter,
            suffixes,
            release,
        })
    }
}

impl Ord for Apk {
    fn cmp(&self, other: &Self) -> Ordering {
        let pad = Comp::Frac(String::new());
        for i in 0..self.comps.len().max(other.comps.len()) {
            let o = self
                .comps
                .get(i)
                .unwrap_or(&pad)
                .cmp(other.comps.get(i).unwrap_or(&pad));
            if o != Ordering::Equal {
                return o;
            }
        }
        let o = self.letter.cmp(&other.letter);
        if o != Ordering::Equal {
            return o;
        }
        let none = (NONE_WEIGHT, Num::zero());
        for i in 0..self.suffixes.len().max(other.suffixes.len()) {
            let o = self
                .suffixes
                .get(i)
                .unwrap_or(&none)
                .cmp(other.suffixes.get(i).unwrap_or(&none));
            if o != Ordering::Equal {
                return o;
            }
        }
        self.release.cmp(&other.release)
    }
}

impl PartialOrd for Apk {
    fn partial_cmp(&self, other: &Self) -> Option<Ordering> {
        Some(self.cmp(other))
    }
}
