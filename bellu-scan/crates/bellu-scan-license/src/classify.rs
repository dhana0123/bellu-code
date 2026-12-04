//! License text classification (Req 28.9). The text of a `LICENSE` or
//! `COPYING` file is compared with the SPDX license texts kept in
//! `data/license_texts.txt` (SPDX License List, CC0-1.0).
//!
//! Method (own design): both texts are cut into lower-case words, lines that
//! only hold a copyright notice and `<...>` placeholders are dropped, and
//! every run of three words is hashed. The similarity of two texts is the
//! Dice coefficient of their sets of hashed runs, `2·|A∩B| / (|A|+|B|)`.
use std::sync::OnceLock;

/// Smallest similarity that is reported (Req 28.9).
pub const MIN_SIMILARITY: f64 = 0.90;
/// Larger files are not classified.
pub const MAX_TEXT_BYTES: usize = 1 << 20;
/// Texts with fewer words are not classified.
const MIN_WORDS: usize = 12;
const SHINGLE: usize = 3;

/// The best matching SPDX license for a text.
#[derive(Debug, Clone, PartialEq)]
pub struct Match {
    /// SPDX id, the first of `same_text` in id order.
    pub id: &'static str,
    /// Dice coefficient in `0.0..=1.0`.
    pub similarity: f64,
    /// Other ids whose text is as close; SPDX lists some licenses with the
    /// same text under two ids (`GPL-3.0-only`, `GPL-3.0-or-later`).
    pub same_text: Vec<&'static str>,
}

struct Template {
    id: &'static str,
    shingles: Vec<u64>,
}

fn is_noise_line(line: &str) -> bool {
    let l = line.trim_start().to_lowercase();
    l.starts_with("copyright") || l.starts_with("(c)") || l.starts_with('\u{a9}')
}

fn words(text: &str) -> Vec<String> {
    let mut out = Vec::new();
    for line in text.lines() {
        if is_noise_line(line) {
            continue;
        }
        let mut rest = line;
        let mut clean = String::with_capacity(line.len());
        while let Some(open) = rest.find('<') {
            match rest[open..].find('>') {
                Some(close) => {
                    clean.push_str(&rest[..open]);
                    clean.push(' ');
                    rest = &rest[open + close + 1..];
                }
                None => break,
            }
        }
        clean.push_str(rest);
        out.extend(
            clean
                .split(|c: char| !c.is_alphanumeric())
                .filter(|w| !w.is_empty())
                .map(|w| match w.to_lowercase().as_str() {
                    "licence" => "license".to_owned(),
                    w => w.to_owned(),
                }),
        );
    }
    out
}

fn fnv(words: &[String]) -> u64 {
    let mut h: u64 = 0xcbf2_9ce4_8422_2325;
    for w in words {
        for b in w.bytes().chain(std::iter::once(b' ')) {
            h ^= u64::from(b);
            h = h.wrapping_mul(0x0100_0000_01b3);
        }
    }
    h
}

/// Sorted, distinct hashes of the word runs; empty when the text is too short.
fn shingles(text: &str) -> Vec<u64> {
    let w = words(text);
    if w.len() < MIN_WORDS {
        return Vec::new();
    }
    let mut v: Vec<u64> = w.windows(SHINGLE).map(fnv).collect();
    v.sort_unstable();
    v.dedup();
    v
}

fn intersection(a: &[u64], b: &[u64]) -> usize {
    let (mut i, mut j, mut n) = (0, 0, 0);
    while i < a.len() && j < b.len() {
        match a[i].cmp(&b[j]) {
            std::cmp::Ordering::Less => i += 1,
            std::cmp::Ordering::Greater => j += 1,
            std::cmp::Ordering::Equal => {
                n += 1;
                i += 1;
                j += 1;
            }
        }
    }
    n
}

fn templates() -> &'static [Template] {
    static T: OnceLock<Vec<Template>> = OnceLock::new();
    T.get_or_init(|| {
        let mut out = Vec::new();
        let mut id: Option<&'static str> = None;
        let mut body = String::new();
        let mut flush = |id: &mut Option<&'static str>, body: &mut String| {
            if let Some(i) = id.take() {
                out.push(Template {
                    id: i,
                    shingles: shingles(body),
                });
            }
            body.clear();
        };
        for line in include_str!("../data/license_texts.txt").lines() {
            if let Some(next) = line.strip_prefix("@@ ") {
                flush(&mut id, &mut body);
                id = Some(next.trim());
            } else if id.is_some() {
                body.push_str(line);
                body.push('\n');
            }
        }
        flush(&mut id, &mut body);
        out
    })
}

/// Number of license texts in the corpus.
pub fn corpus_len() -> usize {
    templates().len()
}

/// The closest SPDX license text, whatever its similarity. `None` when the
/// text is too short or too long to compare.
pub fn best_match(text: &str) -> Option<Match> {
    if text.len() > MAX_TEXT_BYTES {
        return None;
    }
    let input = shingles(text);
    if input.is_empty() {
        return None;
    }
    let mut best: Option<Match> = None;
    for t in templates() {
        let (a, b) = (input.len() as f64, t.shingles.len() as f64);
        // The Dice value cannot exceed 2·min/(a+b); skip what cannot win.
        let bound = 2.0 * a.min(b) / (a + b);
        if best.as_ref().is_some_and(|m| bound < m.similarity - 1e-9) {
            continue;
        }
        let sim = 2.0 * intersection(&input, &t.shingles) as f64 / (a + b);
        match &mut best {
            Some(m) if (sim - m.similarity).abs() < 1e-9 => m.same_text.push(t.id),
            Some(m) if sim < m.similarity => {}
            _ => {
                best = Some(Match {
                    id: t.id,
                    similarity: sim,
                    same_text: Vec::new(),
                });
            }
        }
    }
    best
}

/// The closest SPDX license text when its similarity is at least
/// [`MIN_SIMILARITY`].
pub fn classify(text: &str) -> Option<Match> {
    best_match(text).filter(|m| m.similarity >= MIN_SIMILARITY)
}

/// Whether the file name is one that holds a license text: `LICENSE`,
/// `LICENCE`, `COPYING` or `UNLICENSE`, in any letter case, alone or followed
/// by `.`, `-` or `_` and a suffix (`LICENSE.txt`, `LICENSE-MIT`,
/// `COPYING.LESSER`), unless the suffix ends in a source or data extension
/// (`license_check.py`). Only the last path segment counts.
pub fn is_license_file_name(path: &str) -> bool {
    const NOT_TEXT: &[&str] = &[
        "py", "rs", "js", "ts", "go", "json", "java", "rb", "sh", "yml", "yaml", "toml", "c", "h",
        "cc", "cpp", "php", "html", "xml", "css", "cs", "kt", "swift", "lock", "mod", "sum",
    ];
    let name = path.rsplit('/').next().unwrap_or(path).to_ascii_lowercase();
    ["license", "licence", "copying", "unlicense"]
        .iter()
        .any(|stem| {
            name.strip_prefix(stem).is_some_and(|rest| {
                (rest.is_empty() || rest.starts_with(['.', '-', '_']))
                    && rest
                        .rsplit_once('.')
                        .is_none_or(|(_, ext)| !NOT_TEXT.contains(&ext))
            })
        })
}

#[cfg(test)]
mod tests {
    use super::*;

    fn text_of(id: &str) -> String {
        let all = include_str!("../data/license_texts.txt");
        let start = all.find(&format!("\n@@ {id}\n")).expect("id") + id.len() + 5;
        let end = all[start..].find("\n@@ ").map_or(all.len(), |e| start + e);
        all[start..end].to_owned()
    }

    #[test]
    fn corpus_is_loaded() {
        assert!(corpus_len() >= 70);
    }

    #[test]
    fn exact_text_matches_itself() {
        for id in [
            "MIT",
            "Apache-2.0",
            "BSD-3-Clause",
            "ISC",
            "MPL-2.0",
            "Unlicense",
        ] {
            let m = classify(&text_of(id)).expect(id);
            assert_eq!(m.id, id);
            assert!(m.similarity > 0.99, "{id}");
        }
    }

    #[test]
    fn filled_in_mit_notice_matches() {
        let t = "MIT License\n\nCopyright (c) 2021 Jane Q. Example\n\n".to_owned()
            + text_of("MIT")
                .split_once("\n\n")
                .map(|(_, rest)| rest.split_once("\n\n").map_or(rest, |(_, r)| r))
                .unwrap();
        let m = classify(&t).expect("match");
        assert_eq!(m.id, "MIT");
    }

    #[test]
    fn rewrapped_and_recased_text_matches() {
        let t = text_of("ISC").replace('\n', "  \r\n").to_uppercase();
        assert_eq!(classify(&t).expect("match").id, "ISC");
    }

    #[test]
    fn bsd_clauses_are_told_apart() {
        assert_eq!(
            classify(&text_of("BSD-2-Clause")).unwrap().id,
            "BSD-2-Clause"
        );
        assert_eq!(
            classify(&text_of("BSD-3-Clause")).unwrap().id,
            "BSD-3-Clause"
        );
    }

    #[test]
    fn same_text_ids_are_listed_together() {
        let m = classify(&text_of("GPL-3.0-only")).unwrap();
        assert_eq!(m.id, "GPL-3.0-only");
        assert_eq!(m.same_text, vec!["GPL-3.0-or-later"]);
    }

    #[test]
    fn changed_license_falls_below_threshold() {
        let mit = text_of("MIT");
        let changed = mit.replace("without restriction", "only for non-commercial use")
            + "\nCommercial use requires a paid agreement with the authors of this software.\n"
            + "Redistribution of modified copies is prohibited without written approval from us.\n"
            + "Any dispute is settled by the courts of the authors home country exclusively.\n";
        let best = best_match(&changed).expect("some match");
        assert!(best.similarity < MIN_SIMILARITY, "{}", best.similarity);
        assert!(classify(&changed).is_none());
    }

    #[test]
    fn unrelated_and_short_text_is_not_classified() {
        assert!(classify("All rights reserved.").is_none());
        assert!(classify("").is_none());
        assert!(classify(&"the quick brown fox jumps over the lazy dog ".repeat(50)).is_none());
    }

    #[test]
    fn file_names() {
        for n in [
            "LICENSE",
            "license",
            "LICENCE.md",
            "COPYING",
            "COPYING.LESSER",
            "LICENSE-MIT",
            "LICENSE_APACHE.txt",
            "a/b/License.txt",
            "UNLICENSE",
        ] {
            assert!(is_license_file_name(n), "{n}");
        }
        for n in [
            "licenses.json",
            "LICENSES/MIT.txt",
            "licensee.rb",
            "src/license_check.py",
            "copyingfoo",
            "README",
        ] {
            assert!(!is_license_file_name(n), "{n}");
        }
    }
}
