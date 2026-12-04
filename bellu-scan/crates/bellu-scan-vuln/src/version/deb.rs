//! Debian ordering (`dpkg --compare-versions`): `[epoch:]upstream[-revision]`.
//!
//! Upstream and revision are cut into tokens, each a run of non-digits followed by a
//! run of digits. Inside the non-digit run `~` sorts below everything including the end
//! of the run, then letters, then every other character by byte value. A missing epoch
//! is 0 and a missing revision equals `0`, so the order is total.

use std::cmp::Ordering;

use super::num::Num;

/// One token: a non-digit run and the number after it.
#[derive(Clone, Debug, PartialEq, Eq)]
struct Tok {
    text: Vec<u8>,
    num: Num,
}

#[derive(Clone, Debug, PartialEq, Eq)]
pub(crate) struct Deb {
    epoch: Num,
    upstream: Vec<Tok>,
    revision: Vec<Tok>,
}

/// Sort weight of one character of a non-digit run; `None` is the end of the run.
fn weight(c: Option<u8>) -> u16 {
    match c {
        Some(b'~') => 0,
        None => 1,
        Some(c) if c.is_ascii_alphabetic() => 2 + u16::from(c),
        Some(c) => 2 + 256 + u16::from(c),
    }
}

fn tokens(s: &str) -> Vec<Tok> {
    let b = s.as_bytes();
    let mut out = Vec::new();
    let mut i = 0;
    while i < b.len() {
        let t = i + b[i..].iter().take_while(|c| !c.is_ascii_digit()).count();
        let n = t + b[t..].iter().take_while(|c| c.is_ascii_digit()).count();
        out.push(Tok {
            text: b[i..t].to_vec(),
            num: Num::parse(&s[t..n]).unwrap_or_else(Num::zero),
        });
        i = n;
    }
    // A token that is all zero and empty equals the end of the list.
    while out
        .last()
        .is_some_and(|t| t.text.is_empty() && t.num.is_zero())
    {
        out.pop();
    }
    out
}

fn cmp_text(a: &[u8], b: &[u8]) -> Ordering {
    for i in 0..a.len().max(b.len()) {
        let o = weight(a.get(i).copied()).cmp(&weight(b.get(i).copied()));
        if o != Ordering::Equal {
            return o;
        }
    }
    Ordering::Equal
}

fn cmp_tokens(a: &[Tok], b: &[Tok]) -> Ordering {
    let end = Tok {
        text: Vec::new(),
        num: Num::zero(),
    };
    for i in 0..a.len().max(b.len()) {
        let (x, y) = (a.get(i).unwrap_or(&end), b.get(i).unwrap_or(&end));
        let o = cmp_text(&x.text, &y.text).then_with(|| x.num.cmp(&y.num));
        if o != Ordering::Equal {
            return o;
        }
    }
    Ordering::Equal
}

impl Deb {
    pub(crate) fn parse(input: &str) -> Result<Deb, String> {
        let s = input.trim();
        if s.is_empty() {
            return Err("empty version".to_string());
        }
        if !s.is_ascii()
            || s.bytes()
                .any(|b| b.is_ascii_whitespace() || b.is_ascii_control())
        {
            return Err("invalid character".to_string());
        }
        let (epoch, rest) = match s.split_once(':') {
            Some((e, rest)) => (
                Num::parse(e).ok_or_else(|| "epoch is not a number".to_string())?,
                rest,
            ),
            None => (Num::zero(), s),
        };
        let (upstream, revision) = match rest.rsplit_once('-') {
            Some((u, r)) => {
                if r.is_empty() {
                    return Err("revision is empty".to_string());
                }
                (u, r)
            }
            None => (rest, ""),
        };
        if upstream.is_empty() {
            return Err("upstream version is empty".to_string());
        }
        let ok_up =
            |b: u8| b.is_ascii_alphanumeric() || matches!(b, b'.' | b'+' | b'~' | b'-' | b':');
        if !upstream.bytes().all(ok_up) {
            return Err("invalid character in the upstream version".to_string());
        }
        if !revision
            .bytes()
            .all(|b| b.is_ascii_alphanumeric() || matches!(b, b'.' | b'+' | b'~'))
        {
            return Err("invalid character in the revision".to_string());
        }
        Ok(Deb {
            epoch,
            upstream: tokens(upstream),
            revision: tokens(revision),
        })
    }
}

impl Ord for Deb {
    fn cmp(&self, other: &Self) -> Ordering {
        self.epoch
            .cmp(&other.epoch)
            .then_with(|| cmp_tokens(&self.upstream, &other.upstream))
            .then_with(|| cmp_tokens(&self.revision, &other.revision))
    }
}

impl PartialOrd for Deb {
    fn partial_cmp(&self, other: &Self) -> Option<Ordering> {
        Some(self.cmp(other))
    }
}
