//! RubyGems ordering: digit and letter runs are segments, letters sort below numbers.

use std::cmp::Ordering;

use super::num::Num;

#[derive(Clone, Debug, PartialEq, Eq, PartialOrd, Ord)]
enum Seg {
    // Letters (prerelease) sort below numbers; variant order matters.
    Str(String),
    Num(Num),
}

#[derive(Clone, Debug, PartialEq, Eq)]
pub(crate) struct Gem {
    segs: Vec<Seg>,
}

impl Gem {
    pub(crate) fn parse(input: &str) -> Result<Gem, String> {
        let s = input.trim();
        if !s.starts_with(|c: char| c.is_ascii_digit()) {
            return Err("must start with a digit".to_string());
        }
        if !s
            .bytes()
            .all(|b| b.is_ascii_alphanumeric() || b == b'.' || b == b'-')
        {
            return Err("invalid character".to_string());
        }
        // A hyphen marks a prerelease: `1.0-rc1` is `1.0.pre.rc1`.
        let s = s.replace('-', ".pre.");
        let mut segs = Vec::new();
        let b = s.as_bytes();
        let mut i = 0;
        while i < b.len() {
            if b[i].is_ascii_digit() {
                let j = i + b[i..].iter().take_while(|c| c.is_ascii_digit()).count();
                segs.push(Seg::Num(Num::parse(&s[i..j]).ok_or("bad number")?));
                i = j;
            } else if b[i].is_ascii_alphabetic() {
                let j = i + b[i..]
                    .iter()
                    .take_while(|c| c.is_ascii_alphabetic())
                    .count();
                segs.push(Seg::Str(s[i..j].to_string()));
                i = j;
            } else {
                i += 1;
            }
        }
        // Canonical form: trailing zeros are dropped from the numeric part and again from
        // the prerelease part, so `3.0.0.beta4` equals `3.beta4`.
        let split = segs
            .iter()
            .position(|s| matches!(s, Seg::Str(_)))
            .unwrap_or(segs.len());
        let mut rest = segs.split_off(split);
        for part in [&mut segs, &mut rest] {
            while part.last() == Some(&Seg::Num(Num::zero())) {
                part.pop();
            }
        }
        segs.append(&mut rest);
        Ok(Gem { segs })
    }
}

impl Ord for Gem {
    fn cmp(&self, other: &Self) -> Ordering {
        let n = self.segs.len().max(other.segs.len());
        let zero = Seg::Num(Num::zero());
        for i in 0..n {
            let a = self.segs.get(i).unwrap_or(&zero);
            let b = other.segs.get(i).unwrap_or(&zero);
            match a.cmp(b) {
                Ordering::Equal => {}
                o => return o,
            }
        }
        Ordering::Equal
    }
}

impl PartialOrd for Gem {
    fn partial_cmp(&self, other: &Self) -> Option<Ordering> {
        Some(self.cmp(other))
    }
}
