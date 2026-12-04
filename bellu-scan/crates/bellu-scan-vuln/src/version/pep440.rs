//! PEP 440 parsing and ordering. Strings that are not valid PEP 440 are rejected.

use std::cmp::Ordering;

use super::num::Num;

#[derive(Clone, Debug, PartialEq, Eq, PartialOrd, Ord)]
enum PreKey {
    // A dev-only release sorts before every prerelease of the same release.
    DevOnly,
    Pre(u8, Num),
    // No prerelease: after every prerelease.
    Final,
}

#[derive(Clone, Debug, PartialEq, Eq, PartialOrd, Ord)]
enum DevKey {
    Dev(Num),
    // No dev part: after the dev release.
    None,
}

#[derive(Clone, Debug, PartialEq, Eq, PartialOrd, Ord)]
enum Local {
    // Letters sort below numbers in a local segment.
    Str(String),
    Num(Num),
}

#[derive(Clone, Debug, PartialEq, Eq)]
pub(crate) struct Pep440 {
    epoch: Num,
    release: Vec<Num>,
    pre: Option<(u8, Num)>,
    post: Option<Num>,
    dev: Option<Num>,
    local: Vec<Local>,
}

fn take_digits(s: &str) -> (&str, &str) {
    let n = s.bytes().take_while(u8::is_ascii_digit).count();
    s.split_at(n)
}

fn skip_sep(s: &str) -> &str {
    s.strip_prefix(['-', '_', '.']).unwrap_or(s)
}

/// Takes `word` (after an optional separator), an optional separator and optional digits.
fn take_word<'a>(s: &'a str, words: &[&str]) -> Option<(usize, Num, &'a str)> {
    let t = skip_sep(s);
    for (i, w) in words.iter().enumerate() {
        if let Some(rest) = t.strip_prefix(w) {
            let rest = skip_sep(rest);
            let (d, rest) = take_digits(rest);
            let n = if d.is_empty() {
                Num::zero()
            } else {
                Num::parse(d)?
            };
            return Some((i, n, rest));
        }
    }
    None
}

impl Pep440 {
    pub(crate) fn parse(input: &str) -> Result<Pep440, String> {
        let lower = input.trim().to_ascii_lowercase();
        let s = lower.strip_prefix('v').unwrap_or(&lower);
        let (main, local_text) = match s.split_once('+') {
            Some((m, l)) => (m, Some(l)),
            None => (s, None),
        };
        let mut local = Vec::new();
        if let Some(l) = local_text {
            for seg in l.split(['.', '-', '_']) {
                if seg.is_empty() || !seg.bytes().all(|b| b.is_ascii_alphanumeric()) {
                    return Err("invalid local segment".to_string());
                }
                local.push(match Num::parse(seg) {
                    Some(n) => Local::Num(n),
                    None => Local::Str(seg.to_string()),
                });
            }
        }
        let mut rest = main;
        let mut epoch = Num::zero();
        if let Some((e, r)) = rest.split_once('!') {
            epoch = Num::parse(e).ok_or("invalid epoch")?;
            rest = r;
        }
        let mut release = Vec::new();
        loop {
            let (d, r) = take_digits(rest);
            release.push(Num::parse(d).ok_or("release must start with a number")?);
            rest = r;
            match rest.strip_prefix('.') {
                Some(r2) if r2.starts_with(|c: char| c.is_ascii_digit()) => rest = r2,
                _ => break,
            }
        }
        let mut pre = None;
        if let Some((i, n, r)) = take_word(
            rest,
            &["alpha", "beta", "preview", "pre", "rc", "a", "b", "c"],
        ) {
            // alpha=0, beta=1, preview/pre/rc/c=2
            let kind = match i {
                0 | 5 => 0,
                1 | 6 => 1,
                _ => 2,
            };
            pre = Some((kind, n));
            rest = r;
        }
        let mut post = None;
        if let Some(r) = rest
            .strip_prefix('-')
            .filter(|r| r.starts_with(|c: char| c.is_ascii_digit()))
        {
            let (d, r2) = take_digits(r);
            post = Some(Num::parse(d).ok_or("invalid post number")?);
            rest = r2;
        } else if let Some((_, n, r)) = take_word(rest, &["post", "rev", "r"]) {
            post = Some(n);
            rest = r;
        }
        let mut dev = None;
        if let Some((_, n, r)) = take_word(rest, &["dev"]) {
            dev = Some(n);
            rest = r;
        }
        if !rest.is_empty() {
            return Err(format!("unexpected trailing text `{rest}`"));
        }
        Ok(Pep440 {
            epoch,
            release,
            pre,
            post,
            dev,
            local,
        })
    }

    /// Compares an installed version with an advisory bound. A local part on the
    /// installed version is ignored when the bound has none.
    pub(crate) fn cmp_to_bound(&self, bound: &Pep440) -> Ordering {
        if bound.local.is_empty() && !self.local.is_empty() {
            let mut plain = self.clone();
            plain.local.clear();
            plain.cmp(bound)
        } else {
            self.cmp(bound)
        }
    }

    fn pre_key(&self) -> PreKey {
        match (&self.pre, &self.post, &self.dev) {
            (None, None, Some(_)) => PreKey::DevOnly,
            (None, _, _) => PreKey::Final,
            (Some((k, n)), _, _) => PreKey::Pre(*k, n.clone()),
        }
    }

    fn dev_key(&self) -> DevKey {
        self.dev.clone().map_or(DevKey::None, DevKey::Dev)
    }
}

impl Ord for Pep440 {
    fn cmp(&self, other: &Self) -> Ordering {
        self.epoch
            .cmp(&other.epoch)
            .then_with(|| {
                let n = self.release.len().max(other.release.len());
                let zero = Num::zero();
                for i in 0..n {
                    let a = self.release.get(i).unwrap_or(&zero);
                    let b = other.release.get(i).unwrap_or(&zero);
                    match a.cmp(b) {
                        Ordering::Equal => {}
                        o => return o,
                    }
                }
                Ordering::Equal
            })
            .then_with(|| self.pre_key().cmp(&other.pre_key()))
            .then_with(|| self.post.cmp(&other.post))
            .then_with(|| self.dev_key().cmp(&other.dev_key()))
            .then_with(|| self.local.cmp(&other.local))
    }
}

impl PartialOrd for Pep440 {
    fn partial_cmp(&self, other: &Self) -> Option<Ordering> {
        Some(self.cmp(other))
    }
}
