//! RPM ordering (`rpmvercmp`): `[epoch:]version[-release]`.
//!
//! Version and release are cut into tokens: digit runs, letter runs, `~` and `^`.
//! Every other character is a separator and is dropped. Tokens are compared one by one
//! with the end of the list as a token of its own, in this order:
//! `~` < end < `^` < letters < digits. A missing epoch is 0, which keeps the order
//! total (a reference matcher skips the epoch when only one side has it).

use std::cmp::Ordering;

use super::num::Num;

#[derive(Clone, Debug, PartialEq, Eq)]
enum Tok {
    Tilde,
    Caret,
    Alpha(Vec<u8>),
    Num(Num),
}

impl Tok {
    /// Position in the cross-kind order; the end of the list sits between `~` and `^`.
    fn rank(t: Option<&Tok>) -> u8 {
        match t {
            Some(Tok::Tilde) => 0,
            None => 1,
            Some(Tok::Caret) => 2,
            Some(Tok::Alpha(_)) => 3,
            Some(Tok::Num(_)) => 4,
        }
    }
}

#[derive(Clone, Debug, PartialEq, Eq)]
pub(crate) struct Rpm {
    epoch: Num,
    version: Vec<Tok>,
    release: Vec<Tok>,
}

fn tokens(s: &str) -> Vec<Tok> {
    let b = s.as_bytes();
    let mut out = Vec::new();
    let mut i = 0;
    while i < b.len() {
        let c = b[i];
        if c.is_ascii_digit() {
            let j = i + b[i..].iter().take_while(|c| c.is_ascii_digit()).count();
            out.push(Tok::Num(Num::parse(&s[i..j]).unwrap_or_else(Num::zero)));
            i = j;
        } else if c.is_ascii_alphabetic() {
            let j = i + b[i..]
                .iter()
                .take_while(|c| c.is_ascii_alphabetic())
                .count();
            out.push(Tok::Alpha(b[i..j].to_vec()));
            i = j;
        } else {
            match c {
                b'~' => out.push(Tok::Tilde),
                b'^' => out.push(Tok::Caret),
                _ => {}
            }
            i += 1;
        }
    }
    out
}

fn cmp_tokens(a: &[Tok], b: &[Tok]) -> Ordering {
    for i in 0..a.len().max(b.len()) {
        let (x, y) = (a.get(i), b.get(i));
        let o = Tok::rank(x).cmp(&Tok::rank(y)).then_with(|| match (x, y) {
            (Some(Tok::Alpha(p)), Some(Tok::Alpha(q))) => p.cmp(q),
            (Some(Tok::Num(p)), Some(Tok::Num(q))) => p.cmp(q),
            _ => Ordering::Equal,
        });
        if o != Ordering::Equal {
            return o;
        }
    }
    Ordering::Equal
}

impl Rpm {
    pub(crate) fn parse(input: &str) -> Result<Rpm, String> {
        let s = input.trim();
        if s.is_empty() {
            return Err("empty version".to_string());
        }
        if !s.bytes().all(|b| b.is_ascii_graphic()) {
            return Err("invalid character".to_string());
        }
        let (epoch, rest) = match s.split_once(':') {
            Some((e, rest)) => (
                Num::parse(e).ok_or_else(|| "epoch is not a number".to_string())?,
                rest,
            ),
            None => (Num::zero(), s),
        };
        let (version, release) = rest.split_once('-').unwrap_or((rest, ""));
        let version = tokens(version);
        if version.is_empty() {
            return Err("version has no digits or letters".to_string());
        }
        Ok(Rpm {
            epoch,
            version,
            release: tokens(release),
        })
    }
}

impl Ord for Rpm {
    fn cmp(&self, other: &Self) -> Ordering {
        self.epoch
            .cmp(&other.epoch)
            .then_with(|| cmp_tokens(&self.version, &other.version))
            .then_with(|| cmp_tokens(&self.release, &other.release))
    }
}

impl PartialOrd for Rpm {
    fn partial_cmp(&self, other: &Self) -> Option<Ordering> {
        Some(self.cmp(other))
    }
}
