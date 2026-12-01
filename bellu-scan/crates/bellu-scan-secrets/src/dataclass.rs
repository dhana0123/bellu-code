//! Data classification (Requirement 31.1 to 31.3).
//!
//! Finds personal and payment data in text and reports only the category and
//! the location. The matched value never leaves [`classify`]: a hit is a
//! category plus a byte offset, and the evidence is `"<category> detected"`.
//!
//! Categories: `email`, `phone`, `national-id` (US SSN), `card-number`
//! (13 to 19 digits, Luhn) and `iban` (mod-97). Checksums keep order numbers,
//! timestamps and hashes from being reported.
use std::sync::OnceLock;

use regex::Regex;

/// A data category.
#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Hash)]
pub enum Category {
    Email,
    Phone,
    NationalId,
    CardNumber,
    Iban,
}

impl Category {
    pub const ALL: [Category; 5] = [
        Category::Email,
        Category::Phone,
        Category::NationalId,
        Category::CardNumber,
        Category::Iban,
    ];

    /// The category name carried in the Finding.
    pub fn as_str(self) -> &'static str {
        match self {
            Category::Email => "email",
            Category::Phone => "phone",
            Category::NationalId => "national-id",
            Category::CardNumber => "card-number",
            Category::Iban => "iban",
        }
    }

    /// `pci` for payment data, `pii` for personal data.
    pub fn class(self) -> &'static str {
        match self {
            Category::CardNumber | Category::Iban => "pci",
            _ => "pii",
        }
    }
}

/// One hit: the category and the byte offset where it starts. No value.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct Hit {
    pub category: Category,
    pub offset: usize,
}

struct Patterns {
    email: Regex,
    phone: Regex,
    ssn: Regex,
    card: Regex,
    iban: Regex,
}

fn patterns() -> &'static Patterns {
    static P: OnceLock<Patterns> = OnceLock::new();
    P.get_or_init(|| Patterns {
        email: Regex::new(r"[A-Za-z0-9._%+\-]{1,64}@([A-Za-z0-9\-]{1,63}(?:\.[A-Za-z0-9\-]{1,63})*\.[A-Za-z]{2,24})")
            .expect("email regex"),
        phone: Regex::new(r"\+[1-9](?:[ .\-]?\d){7,14}|\(\d{3}\)[ .\-]?\d{3}[ .\-]\d{4}|\b\d{3}[ .\-]\d{3}[ .\-]\d{4}\b")
            .expect("phone regex"),
        ssn: Regex::new(r"\b(\d{3})-(\d{2})-(\d{4})\b").expect("ssn regex"),
        card: Regex::new(r"\d(?:[ \-]?\d){12,18}").expect("card regex"),
        iban: Regex::new(r"[A-Z]{2}\d{2}(?: ?[A-Z0-9]{1,4}){3,8}").expect("iban regex"),
    })
}

/// Every hit in `text`, ordered by offset. Values are not returned.
pub fn classify(text: &str) -> Vec<Hit> {
    let p = patterns();
    let mut hits = Vec::new();
    for m in p.email.captures_iter(text) {
        if let (Some(whole), Some(domain)) = (m.get(0), m.get(1))
            && !reserved_domain(domain.as_str())
            && bounded(text, whole.start(), whole.end(), false)
        {
            hits.push(Hit {
                category: Category::Email,
                offset: whole.start(),
            });
        }
    }
    for m in p.ssn.captures_iter(text) {
        let (Some(whole), Some(a), Some(g), Some(s)) = (m.get(0), m.get(1), m.get(2), m.get(3))
        else {
            continue;
        };
        if valid_ssn(a.as_str(), g.as_str(), s.as_str())
            && bounded(text, whole.start(), whole.end(), true)
        {
            hits.push(Hit {
                category: Category::NationalId,
                offset: whole.start(),
            });
        }
    }
    let mut taken: Vec<(usize, usize)> = Vec::new();
    for m in p.card.find_iter(text) {
        if valid_card(m.as_str()) && bounded(text, m.start(), m.end(), true) {
            taken.push((m.start(), m.end()));
            hits.push(Hit {
                category: Category::CardNumber,
                offset: m.start(),
            });
        }
    }
    for m in p.iban.find_iter(text) {
        if bounded_start(text, m.start())
            && let Some(len) = iban_prefix_len(m.as_str())
            && bounded_end(text, m.start() + len)
        {
            hits.push(Hit {
                category: Category::Iban,
                offset: m.start(),
            });
        }
    }
    for m in p.phone.find_iter(text) {
        let overlaps_card = taken.iter().any(|&(s, e)| m.start() < e && s < m.end());
        let digits = m.as_str().bytes().filter(u8::is_ascii_digit).count();
        if !overlaps_card && (10..=15).contains(&digits) && bounded(text, m.start(), m.end(), true)
        {
            hits.push(Hit {
                category: Category::Phone,
                offset: m.start(),
            });
        }
    }
    hits.sort_by_key(|h| (h.offset, h.category));
    hits
}

/// Example and reserved domains hold no personal data (RFC 2606 and 6761).
fn reserved_domain(domain: &str) -> bool {
    let d = domain.to_ascii_lowercase();
    let last = d.rsplit('.').next().unwrap_or("");
    matches!(last, "test" | "invalid" | "localhost" | "example")
        || matches!(d.as_str(), "example.com" | "example.org" | "example.net")
        || d.ends_with(".example.com")
        || d.ends_with(".example.org")
        || d.ends_with(".example.net")
}

fn is_word_byte(b: u8) -> bool {
    b.is_ascii_alphanumeric() || b == b'_'
}

fn bounded_start(text: &str, start: usize) -> bool {
    start == 0 || !is_word_byte(text.as_bytes()[start - 1])
}

fn bounded_end(text: &str, end: usize) -> bool {
    text.as_bytes().get(end).is_none_or(|&b| !is_word_byte(b))
}

/// The match is not glued to a longer token. With `digits_only` a `-` or `.`
/// that joins the match to another digit also counts as glued (part of a
/// longer number or ID); a sentence-ending period does not.
fn bounded(text: &str, start: usize, end: usize, digits_only: bool) -> bool {
    let bytes = text.as_bytes();
    let joins = |sep: usize, digit: usize| {
        digits_only
            && matches!(bytes.get(sep), Some(b'-' | b'.'))
            && bytes.get(digit).is_some_and(u8::is_ascii_digit)
    };
    let before_glued =
        start > 0 && (is_word_byte(bytes[start - 1]) || (start > 1 && joins(start - 1, start - 2)));
    let after_glued = bytes.get(end).is_some_and(|&b| is_word_byte(b)) || joins(end, end + 1);
    !before_glued && !after_glued
}

fn valid_ssn(area: &str, group: &str, serial: &str) -> bool {
    area != "000" && area != "666" && !area.starts_with('9') && group != "00" && serial != "0000"
}

/// 13 to 19 digits, an issuer first digit of 2 to 6, not one repeated
/// digit, and a passing Luhn check. Spaces and dashes are separators.
fn valid_card(raw: &str) -> bool {
    let digits: Vec<u8> = raw
        .bytes()
        .filter(u8::is_ascii_digit)
        .map(|b| b - b'0')
        .collect();
    if !(13..=19).contains(&digits.len()) || !(2..=6).contains(&digits[0]) {
        return false;
    }
    if digits.iter().all(|&d| d == digits[0]) {
        return false;
    }
    luhn(&digits)
}

/// The Luhn checksum over decimal digits (each 0 to 9).
pub fn luhn(digits: &[u8]) -> bool {
    if digits.is_empty() {
        return false;
    }
    let sum: u32 = digits
        .iter()
        .rev()
        .enumerate()
        .map(|(i, &d)| {
            let d = u32::from(d);
            if i % 2 == 1 {
                let x = d * 2;
                if x > 9 { x - 9 } else { x }
            } else {
                d
            }
        })
        .sum();
    sum.is_multiple_of(10)
}

/// The ISO 13616 check: move four characters to the end, map letters to
/// 10..35 and the number must be 1 modulo 97. Length 15 to 34.
pub fn iban_valid(compact: &str) -> bool {
    let b = compact.as_bytes();
    if !(15..=34).contains(&b.len())
        || !b[..2].iter().all(u8::is_ascii_uppercase)
        || !b[2..4].iter().all(u8::is_ascii_digit)
        || !b
            .iter()
            .all(|c| c.is_ascii_uppercase() || c.is_ascii_digit())
    {
        return false;
    }
    let mut rem: u32 = 0;
    for &c in b[4..].iter().chain(&b[..4]) {
        if c.is_ascii_digit() {
            rem = (rem * 10 + u32::from(c - b'0')) % 97;
        } else {
            rem = (rem * 100 + u32::from(c - b'A') + 10) % 97;
        }
    }
    rem == 1
}

/// Length in bytes of the longest prefix of `candidate` (groups split by
/// single spaces) that is a valid IBAN. A trailing group such as `FOOD`
/// that is not part of the account number is dropped.
fn iban_prefix_len(candidate: &str) -> Option<usize> {
    let mut ends: Vec<usize> = candidate
        .match_indices(' ')
        .map(|(i, _)| i)
        .chain(std::iter::once(candidate.len()))
        .collect();
    ends.reverse();
    ends.into_iter().find(|&end| {
        let compact: String = candidate[..end].chars().filter(|&c| c != ' ').collect();
        iban_valid(&compact)
    })
}

#[cfg(test)]
mod tests {
    use super::*;

    fn cats(text: &str) -> Vec<Category> {
        classify(text).into_iter().map(|h| h.category).collect()
    }

    #[test]
    fn luhn_known_numbers() {
        assert!(luhn(&[4, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1]));
        assert!(!luhn(&[4, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 2]));
        assert!(!luhn(&[]));
    }

    #[test]
    fn iban_known_numbers() {
        assert!(iban_valid("GB82WEST12345698765432"));
        assert!(iban_valid("DE89370400440532013000"));
        assert!(!iban_valid("GB82WEST12345698765433"));
        assert!(!iban_valid("GB82"));
    }

    #[test]
    fn detects_each_category() {
        assert_eq!(cats("mail jane.doe@corp.io now"), [Category::Email]);
        assert_eq!(cats("ssn 123-45-6789"), [Category::NationalId]);
        assert_eq!(cats("card 4111 1111 1111 1111"), [Category::CardNumber]);
        assert_eq!(cats("card 4111-1111-1111-1111."), [Category::CardNumber]);
        assert_eq!(cats("iban DE89 3704 0044 0532 0130 00"), [Category::Iban]);
        assert_eq!(cats("call +44 20 7946 0958"), [Category::Phone]);
        assert_eq!(cats("call (415) 555-2671"), [Category::Phone]);
    }

    #[test]
    fn rejects_lookalikes() {
        assert!(cats("order 4111 1111 1111 1112").is_empty(), "bad Luhn");
        assert!(cats("n=1234567890123456789012").is_empty(), "too long");
        assert!(cats("ssn 666-12-3456 and 000-12-3456 and 900-12-3456").is_empty());
        assert!(cats("a@example.com b@mail.example.org c@x.test").is_empty());
        assert!(cats("id 9999999999999").is_empty(), "one repeated digit");
        assert!(cats("IBAN GB82WEST12345698765433").is_empty());
        assert!(cats("v1.2.3-4567-89").is_empty());
    }

    #[test]
    fn iban_trailing_word_is_dropped() {
        assert_eq!(
            cats("pay DE89 3704 0044 0532 0130 00 FOOD"),
            [Category::Iban]
        );
    }

    #[test]
    fn card_number_is_not_also_a_phone() {
        assert_eq!(cats("4111111111111111"), [Category::CardNumber]);
    }

    use proptest::prelude::*;

    proptest! {
        /// A generated Luhn-valid 16-digit number is always found as a card,
        /// and the hit carries no value (only category and offset).
        #[test]
        fn generated_cards_are_found(prefix in proptest::collection::vec(0u8..10, 14), lead in 4u8..6) {
            let mut d = vec![lead];
            d.extend(prefix);
            d.push(0);
            // Choose the check digit that makes the sum valid.
            let check = (0..10u8).find(|&c| { *d.last_mut().unwrap() = c; luhn(&d) }).unwrap();
            *d.last_mut().unwrap() = check;
            prop_assume!(!d.iter().all(|&x| x == d[0]));
            let s: String = d.iter().map(|x| char::from(b'0' + x)).collect();
            let hits = classify(&format!("pan={s};"));
            prop_assert!(hits.iter().any(|h| h.category == Category::CardNumber && h.offset == 4));
        }

        /// Text with no digits and no `@` never produces a hit.
        #[test]
        fn plain_words_yield_nothing(s in "[a-zA-Z ,.]{0,200}") {
            prop_assert!(classify(&s).is_empty());
        }
    }
}
