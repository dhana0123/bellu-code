//! Data classification (Requirement 31.1 to 31.3).
//!
//! Finds personal and payment data in text and reports only the category and
//! the location. The matched value never leaves [`classify`]: a hit is a
//! category plus a byte offset, and the evidence is `"<category> detected"`.
//!
//! Categories: `phone`, `national-id` (US SSN), `card-number` (13 to 19
//! digits, Luhn) and `iban` (mod-97). Checksums keep order numbers,
//! timestamps and hashes from being reported. The `email` detector is kept
//! but off by default (see [`classify`]).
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
    phone_intl: Regex,
    phone_paren: Regex,
    phone_plain: Regex,
    svg_attr: Regex,
    hex_blob: Regex,
    base64_blob: Regex,
    ssn: Regex,
    card: Regex,
    iban: Regex,
}

fn patterns() -> &'static Patterns {
    static P: OnceLock<Patterns> = OnceLock::new();
    P.get_or_init(|| Patterns {
        email: Regex::new(r"[A-Za-z0-9._%+\-]{1,64}@([A-Za-z0-9\-]{1,63}(?:\.[A-Za-z0-9\-]{1,63})*\.[A-Za-z]{2,24})")
            .expect("email regex"),
        // Req 3.2: `+`, a digit 1..9, 10 to 15 digits in total.
        phone_intl: Regex::new(r"\+[1-9](?:[ .\-]?\d){9,14}").expect("phone_intl regex"),
        // Req 3.3: `(ddd) ddd-dddd`.
        phone_paren: Regex::new(r"\(\d{3}\)[ .\-]?\d{3}[ .\-]\d{4}").expect("phone_paren regex"),
        // Req 3.4: `ddd-ddd-dddd`, only with Phone_Context.
        phone_plain: Regex::new(r"\d{3}[ .\-]\d{3}[ .\-]\d{4}").expect("phone_plain regex"),
        svg_attr: Regex::new(r#"(?i)\b(?:d|points|viewbox|transform)\s*=\s*("[^"]*"|'[^']*')"#)
            .expect("svg attribute regex"),
        hex_blob: Regex::new(r"\b[0-9A-Fa-f]{32,}\b").expect("hex blob regex"),
        base64_blob: Regex::new(r"[A-Za-z0-9+/]{40,}={0,2}").expect("base64 blob regex"),
        ssn: Regex::new(r"\b(\d{3})-(\d{2})-(\d{4})\b").expect("ssn regex"),
        card: Regex::new(r"\d(?:[ \-]?\d){12,18}").expect("card regex"),
        iban: Regex::new(r"[A-Z]{2}\d{2}(?: ?[A-Z0-9]{1,4}){3,8}").expect("iban regex"),
    })
}

/// Every hit in `text`, ordered by offset. Values are not returned.
///
/// Email is off: addresses in source are mostly public contact, bot or
/// author addresses and drowned the report. The other categories do not
/// depend on email spans, so their hits are the same either way.
pub fn classify(text: &str) -> Vec<Hit> {
    classify_with(text, false)
}

/// [`classify`] with the email detector on or off.
fn classify_with(text: &str, email: bool) -> Vec<Hit> {
    let p = patterns();
    let mut hits = Vec::new();
    // Email spans are not added to `taken` or `phones`, so skipping them
    // leaves every other category's hits unchanged.
    if email {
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
            // Still `taken`, so the digits do not become a phone either.
            if in_url_path(text, m.start()) {
                continue;
            }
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
    let numeric = numeric_spans(text);
    let overlaps = |spans: &[(usize, usize)], start: usize, end: usize| {
        spans.iter().any(|&(s, e)| start < e && s < end)
    };
    let mut phones: Vec<(usize, usize)> = Vec::new();
    let candidates = [
        (&p.phone_intl, false),
        (&p.phone_paren, false),
        (&p.phone_plain, true),
    ];
    for (re, needs_context) in candidates {
        for m in re.find_iter(text) {
            let (start, end) = (m.start(), m.end());
            // Req 3.9: bounds and card overlap.
            if !bounded(text, start, end, true) || overlaps(&taken, start, end) {
                continue;
            }
            // Req 3.1: Numeric_Data.
            if overlaps(&numeric, start, end) || number_neighbor(text, start, end) {
                continue;
            }
            // Req 3.4, 3.8: the plain form needs Phone_Context.
            if needs_context && !has_phone_context(text, start) {
                continue;
            }
            // One finding per number, at `+`, `(` or the first digit.
            if overlaps(&phones, start, end) {
                continue;
            }
            phones.push((start, end));
            hits.push(Hit {
                category: Category::Phone,
                offset: start,
            });
        }
    }
    hits.sort_by_key(|h| (h.offset, h.category));
    hits
}

/// Spans of Numeric_Data: SVG `d`, `points`, `viewBox` and `transform`
/// values, and hex or base64 blobs (Req 3.1).
fn numeric_spans(text: &str) -> Vec<(usize, usize)> {
    let p = patterns();
    let mut spans: Vec<(usize, usize)> = p
        .svg_attr
        .captures_iter(text)
        .filter_map(|c| c.get(1))
        .map(|v| (v.start(), v.end()))
        .collect();
    spans.extend(p.hex_blob.find_iter(text).map(|m| (m.start(), m.end())));
    spans.extend(p.base64_blob.find_iter(text).map(|m| (m.start(), m.end())));
    spans
}

/// Another number sits directly before or after `start..end`, with only
/// spaces or commas (at least one) between. A following number may start
/// with `-` or `.`. The candidate's own digit groups are inside the span,
/// so they never count (Req 3.1).
fn number_neighbor(text: &str, start: usize, end: usize) -> bool {
    let bytes = text.as_bytes();
    let gap = |b: &u8| matches!(b, b' ' | b',');
    let before_gap = bytes[..start].iter().rev().take_while(|b| gap(b)).count();
    if before_gap > 0
        && start > before_gap
        && bytes[start - before_gap - 1].is_ascii_digit()
    {
        return true;
    }
    let after_gap = bytes[end..].iter().take_while(|b| gap(b)).count();
    if after_gap > 0 {
        let i = end + after_gap;
        let digit_at = |j: usize| bytes.get(j).is_some_and(u8::is_ascii_digit);
        if digit_at(i) || (matches!(bytes.get(i), Some(b'-' | b'.')) && digit_at(i + 1)) {
            return true;
        }
    }
    false
}

/// Phone_Context: one of `tel:`, `phone`, `mobile`, `cell`, `fax`, `call`,
/// `contact`, `whatsapp` in the 30 bytes before `start` (moved back to a
/// char boundary), case-insensitive.
fn has_phone_context(text: &str, start: usize) -> bool {
    const WORDS: [&str; 8] = [
        "tel:", "phone", "mobile", "cell", "fax", "call", "contact", "whatsapp",
    ];
    let mut from = start.saturating_sub(30);
    while !text.is_char_boundary(from) {
        from -= 1;
    }
    let window = text[from..start].to_ascii_lowercase();
    WORDS.iter().any(|w| window.contains(w))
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

/// True when `start` sits in the path of an `http://` or `https://` URL:
/// the URL runs up to `start` with no whitespace, quote or bracket, and no
/// `?`, `#` or `=` comes between the scheme and `start`. An ID in a path such
/// as `/articles/4404228629655-Create` is not a card; a card number in a
/// query string (`?card=4111...`) is still reported.
fn in_url_path(text: &str, start: usize) -> bool {
    let line_start = text[..start].rfind('\n').map_or(0, |i| i + 1);
    let before = &text[line_start..start];
    let token_start = before
        .rfind(|c: char| c.is_whitespace() || matches!(c, '"' | '\'' | '`' | '(' | ')' | '<' | '>' | '[' | ']'))
        .map_or(0, |i| i + before[i..].chars().next().map_or(1, char::len_utf8));
    let token = &before[token_start..];
    let Some(scheme) = token.rfind("://") else {
        return false;
    };
    let head = token[..scheme].to_ascii_lowercase();
    (head.ends_with("http") || head.ends_with("https"))
        && !token[scheme..].contains(['?', '#', '='])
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
    /// Categories with the (default-off) email detector switched on.
    fn cats_with_email(text: &str) -> Vec<Category> {
        classify_with(text, true).into_iter().map(|h| h.category).collect()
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
        // Email is off by default; the detector still works when switched on.
        assert!(cats("mail jane.doe@corp.io now").is_empty());
        assert_eq!(cats_with_email("mail jane.doe@corp.io now"), [Category::Email]);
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
        assert!(cats_with_email("a@example.com b@mail.example.org c@x.test").is_empty());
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

    #[test]
    fn card_digits_in_a_url_path_are_dropped() {
        let doc = "[plugins](https://help.figma.com/hc/en-us/articles/4404228629655-Create-private)";
        assert_eq!(cats("4404228629655"), [Category::CardNumber], "the id alone passes Luhn");
        assert!(cats(doc).is_empty(), "{:?}", cats(doc));
        assert!(cats("see http://x.io/a/4111111111111111/b").is_empty());
        // Query strings, plain text and text after a URL keep the card.
        assert_eq!(cats("https://pay.example/c?card=4111111111111111"), [Category::CardNumber]);
        assert_eq!(cats("https://x.io/a 4111111111111111"), [Category::CardNumber]);
        assert_eq!(cats("card 4111 1111 1111 1111"), [Category::CardNumber]);
    }

    fn phone_offsets(text: &str) -> Vec<usize> {
        classify(text)
            .into_iter()
            .filter(|h| h.category == Category::Phone)
            .map(|h| h.offset)
            .collect()
    }

    #[test]
    fn phone_intl_reports_at_plus_without_context() {
        assert_eq!(phone_offsets("x +44 20 7946 0958 y"), [2]);
        assert_eq!(phone_offsets("+1-415-555-2671"), [0]);
        assert!(phone_offsets("+44 1234 56").is_empty(), "9 digits");
        assert!(phone_offsets("+0 20 7946 0958").is_empty(), "leading 0");
    }

    #[test]
    fn phone_paren_reports_at_paren_without_context() {
        assert_eq!(phone_offsets("at (415) 555-2671"), [3]);
        assert_eq!(phone_offsets("(415)555.2671"), [0]);
    }

    #[test]
    fn phone_plain_needs_context() {
        assert_eq!(phone_offsets("call me: 415-555-2671"), [9]);
        assert_eq!(phone_offsets("Tel: 415.555.2671"), [5]);
        assert_eq!(phone_offsets("WhatsApp 415 555 2671"), [9]);
        assert!(phone_offsets("id 415-555-2671").is_empty());
        let far = format!("phone{}415-555-2671", " ".repeat(30));
        assert!(phone_offsets(&far).is_empty(), "context too far");
    }

    #[test]
    fn phone_in_numeric_data_is_dropped() {
        assert!(phone_offsets(r#"phone <path d="M 415 555 2671 L 1 2"/>"#).is_empty());
        assert!(phone_offsets("phone <svg viewBox='415 555 2671'>").is_empty());
        assert!(phone_offsets("call 1, 415-555-2671").is_empty(), "number before");
        assert!(phone_offsets("call 415-555-2671 -3").is_empty(), "number after");
        assert!(phone_offsets("+44 20 7946 0958, 12").is_empty(), "number list");
        let hex = format!("{}+44207946095{}", "a".repeat(32), "b".repeat(4));
        assert!(phone_offsets(&hex).is_empty(), "inside a blob");
    }

    #[test]
    fn phone_glued_to_token_is_dropped() {
        assert!(phone_offsets("call x415-555-2671").is_empty());
        assert!(phone_offsets("call 415-555-2671a").is_empty());
        assert!(phone_offsets("call 1-415-555-2671").is_empty());
        assert!(phone_offsets("a+44 20 7946 0958").is_empty());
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
        /// Turning email off only removes email hits: phone, card, iban and
        /// national-id hits are the same as with email on, even when an
        /// address sits next to or around the numbers.
        #[test]
        fn email_off_keeps_other_categories(
            parts in proptest::collection::vec(prop_oneof![
                Just("jane.doe@corp.io"),
                Just("call+44 20 7946 0958@corp.io"),
                Just("4111111111111111@pay.io"),
                Just("call +44 20 7946 0958"),
                Just("card 4111 1111 1111 1111"),
                Just("DE89 3704 0044 0532 0130 00"),
                Just("ssn 123-45-6789"),
                Just("x"),
            ], 0..8),
            sep in prop_oneof![Just(" "), Just(""), Just("\n"), Just(",")],
        ) {
            let text = parts.join(sep);
            let on: Vec<Hit> = classify_with(&text, true)
                .into_iter()
                .filter(|h| h.category != Category::Email)
                .collect();
            prop_assert_eq!(classify(&text), on);
        }
    }

    /// One SVG path number: an integer or a decimal in -10000..10000.
    fn svg_number() -> impl Strategy<Value = String> {
        prop_oneof![
            (-10000i32..10000).prop_map(|n| n.to_string()),
            (-10000i32..10000, 0u32..1000).prop_map(|(n, f)| format!("{n}.{f}")),
        ]
    }

    /// One path command from `M L H V C Q A Z` with its argument count.
    fn svg_command() -> impl Strategy<Value = (char, Vec<String>)> {
        prop_oneof![
            Just(('M', 2)),
            Just(('L', 2)),
            Just(('H', 1)),
            Just(('V', 1)),
            Just(('C', 6)),
            Just(('Q', 4)),
            Just(('A', 7)),
            Just(('Z', 0)),
        ]
        .prop_flat_map(|(c, n)| {
            (Just(c), proptest::collection::vec(svg_number(), n))
        })
    }

    proptest! {
        #![proptest_config(ProptestConfig::with_cases(100))]

        // Feature: scan-noise-and-bom, Property 5: SVG path data gives no phone findings
        /// **Validates: Requirements 3.1, 3.6**
        #[test]
        fn svg_path_data_gives_no_phone(
            cmds in proptest::collection::vec(
                (svg_command(), proptest::collection::vec(prop_oneof![Just(" "), Just(",")], 8)),
                1..=200,
            ),
        ) {
            let mut d = String::new();
            for ((c, nums), seps) in &cmds {
                if !d.is_empty() {
                    d.push(' ');
                }
                d.push(*c);
                for (i, n) in nums.iter().enumerate() {
                    d.push_str(seps[i]);
                    d.push_str(n);
                }
            }
            let text = format!("<path d=\"{d}\"/>");
            let phones: Vec<usize> = phone_offsets(&text);
            prop_assert!(phones.is_empty(), "phone hits at {:?} in {}", phones, text);
        }
    }

    fn digits_str(d: &[u8]) -> String {
        d.iter().map(|x| char::from(b'0' + x)).collect()
    }

    fn phone_sep() -> impl Strategy<Value = &'static str> {
        prop_oneof![Just(" "), Just("."), Just("-")]
    }

    /// Req 3.2: `+`, a first digit 1..9, 10 to 15 digits, at most one
    /// space, dot or hyphen between any two digits.
    fn intl_phone() -> impl Strategy<Value = String> {
        (1u8..10, proptest::collection::vec(0u8..10, 9..=14))
            .prop_flat_map(|(first, rest)| {
                let n = rest.len();
                (
                    Just(first),
                    Just(rest),
                    proptest::collection::vec(proptest::option::of(phone_sep()), n),
                )
            })
            .prop_map(|(first, rest, seps)| {
                let mut s = format!("+{first}");
                for (d, sep) in rest.iter().zip(seps) {
                    if let Some(sep) = sep {
                        s.push_str(sep);
                    }
                    s.push(char::from(b'0' + d));
                }
                s
            })
    }

    /// Req 3.3: `(ddd) ddd-dddd`; the space may be absent, a dot or a
    /// hyphen; the hyphen may be a space or a dot.
    fn paren_phone() -> impl Strategy<Value = String> {
        (
            proptest::collection::vec(0u8..10, 10),
            prop_oneof![Just(""), Just(" "), Just("."), Just("-")],
            phone_sep(),
        )
            .prop_map(|(d, a, b)| {
                format!(
                    "({}){a}{}{b}{}",
                    digits_str(&d[..3]),
                    digits_str(&d[3..6]),
                    digits_str(&d[6..])
                )
            })
    }

    /// Req 3.4: `ddd?ddd?dddd` with a Phone_Context word and a space before.
    /// Returns (text, offset of the first digit within text).
    fn plain_phone() -> impl Strategy<Value = (String, usize)> {
        (
            proptest::collection::vec(0u8..10, 10),
            phone_sep(),
            phone_sep(),
            prop_oneof![
                Just("tel:"),
                Just("Phone"),
                Just("mobile"),
                Just("CELL"),
                Just("fax"),
                Just("call"),
                Just("Contact"),
                Just("WhatsApp"),
            ],
        )
            .prop_map(|(d, a, b, ctx)| {
                let lead = format!("{ctx} ");
                let off = lead.len();
                (
                    format!(
                        "{lead}{}{a}{}{b}{}",
                        digits_str(&d[..3]),
                        digits_str(&d[3..6]),
                        digits_str(&d[6..])
                    ),
                    off,
                )
            })
    }

    /// A phone in any accepted form: (text to insert, offset of the
    /// number's start within it, the number itself).
    fn any_phone() -> impl Strategy<Value = (String, usize, String)> {
        prop_oneof![
            intl_phone().prop_map(|s| (s.clone(), 0, s)),
            paren_phone().prop_map(|s| (s.clone(), 0, s)),
            plain_phone().prop_map(|(s, off)| {
                let num = s[off..].to_string();
                (s, off, num)
            }),
        ]
    }

    /// Digit-free filler: one to four letter words, so two numbers never
    /// sit next to each other with only spaces or commas between.
    fn filler() -> impl Strategy<Value = String> {
        "[a-zA-Z]{1,8}( [a-zA-Z]{1,8}){0,3}"
    }

    proptest! {
        #![proptest_config(ProptestConfig::with_cases(100))]

        // Feature: scan-noise-and-bom, Property 6: Real phone numbers give exactly one finding
        /// **Validates: Requirements 3.2, 3.3, 3.4, 3.7**
        #[test]
        fn real_phones_give_one_finding(
            head in filler(),
            items in proptest::collection::vec((any_phone(), filler()), 1..=4),
        ) {
            prop_assume!(items.iter().all(|((_, _, num), _)| !valid_card(num)));
            let mut text = head;
            let mut expected = Vec::new();
            for ((chunk, off, _), tail) in &items {
                text.push(' ');
                expected.push(text.len() + off);
                text.push_str(chunk);
                text.push(' ');
                text.push_str(tail);
            }
            let got = phone_offsets(&text);
            prop_assert_eq!(&got, &expected, "text: {}", text);
        }
    }

    /// Filler with no vowel a, e or o, so it never holds a Phone_Context
    /// word (each of them has one of those letters).
    fn no_context_filler() -> impl Strategy<Value = String> {
        "[b-df-np-z]{1,8}( [b-df-np-z]{1,8}){0,3}"
    }

    /// Req 3.8: a `ddd?ddd?dddd` number with no Phone_Context before it.
    /// Returns (text, number start, number end).
    fn no_context_case() -> impl Strategy<Value = (String, usize, usize)> {
        (
            no_context_filler(),
            proptest::collection::vec(0u8..10, 10),
            phone_sep(),
            phone_sep(),
            no_context_filler(),
        )
            .prop_map(|(head, d, a, b, tail)| {
                let num = format!(
                    "{}{a}{}{b}{}",
                    digits_str(&d[..3]),
                    digits_str(&d[3..6]),
                    digits_str(&d[6..])
                );
                let start = head.len() + 1;
                (format!("{head} {num} {tail}"), start, start + num.len())
            })
    }

    /// Req 3.9: a phone with a letter or digit glued to one end. A digit
    /// after a `+` number of fewer than 15 digits extends that number into
    /// another valid one (Req 3.2), so after a `+` number the glued
    /// character is a letter.
    fn glued_case() -> impl Strategy<Value = (String, usize, usize)> {
        (any_phone(), "[a-zA-Z0-9]", any::<bool>()).prop_map(|((chunk, off, num), glue, before)| {
            let mut glue = glue.chars().next().unwrap();
            if !before && num.starts_with('+') && glue.is_ascii_digit() {
                glue = char::from(b'a' + (glue as u8 - b'0'));
            }
            let mut text = format!("x {}", &chunk[..off]);
            if before {
                text.push(glue);
            }
            let start = text.len();
            text.push_str(&num);
            let end = text.len();
            if !before {
                text.push(glue);
            }
            text.push_str(" y");
            // The glued character counts as part of the number's span.
            if before { (text, start - 1, end) } else { (text, start, end + 1) }
        })
    }

    /// Req 3.1: a phone with another number directly before or after it,
    /// with only spaces or commas between. A single space after a `+`
    /// number lets the next digits join it as more digit groups (Req 3.2),
    /// so that gap becomes `, `.
    fn neighbor_case() -> impl Strategy<Value = (String, usize, usize)> {
        (any_phone(), svg_number(), "[ ,]{1,3}", any::<bool>()).prop_map(
            |((chunk, off, num), n, gap, before)| {
                let gap = if !before && num.starts_with('+') && gap == " " {
                    ", ".to_string()
                } else {
                    gap
                };
                let mut text = format!("x {}", &chunk[..off]);
                if before {
                    text.push_str(&n);
                    text.push_str(&gap);
                }
                let start = text.len();
                text.push_str(&num);
                let end = text.len();
                if !before {
                    text.push_str(&gap);
                    text.push_str(&n);
                }
                text.push_str(" y");
                (text, start, end)
            },
        )
    }

    proptest! {
        #![proptest_config(ProptestConfig::with_cases(300))]

        // Feature: scan-noise-and-bom, Property 7: Phone candidates that break a rule are dropped
        /// **Validates: Requirements 3.1, 3.8, 3.9**
        #[test]
        fn broken_phone_candidates_are_dropped(
            (text, start, end) in prop_oneof![no_context_case(), glued_case(), neighbor_case()],
        ) {
            let hits: Vec<usize> = phone_offsets(&text)
                .into_iter()
                .filter(|&o| (start..end).contains(&o))
                .collect();
            prop_assert!(hits.is_empty(), "phone hits at {:?} in {:?}", hits, text);
        }
    }
}
