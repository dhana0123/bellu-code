//! Nested decoders (Requirement 8.12): base64 (standard and URL-safe),
//! percent encoding and `\uXXXX` escapes.
//!
//! The engine scans the decoded text of each span as a separate text (not
//! spliced into the file) and maps findings back to the lines of the
//! outermost encoded span, so line numbers always refer to the original
//! file. Decoding repeats on decoded text up to [`MAX_DEPTH`] levels.

/// Most decoding levels applied to one span.
pub const MAX_DEPTH: usize = 3;
/// Shortest base64 run that is tried.
const MIN_BASE64: usize = 20;
/// Longest encoded span that is tried.
const MAX_SPAN: usize = 256 * 1024;
/// Candidates examined per text (decoded or original).
const MAX_ATTEMPTS: usize = 4096;

/// How a span was encoded. The name is the suffix of the finding tag
/// `decoded:<kind>`.
#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord)]
pub enum Kind {
    Base64,
    Percent,
    Unicode,
}

impl Kind {
    pub const fn as_str(self) -> &'static str {
        match self {
            Kind::Base64 => "base64",
            Kind::Percent => "percent",
            Kind::Unicode => "unicode",
        }
    }
}

/// An encoded span of a text and what it decodes to.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Span {
    pub start: usize,
    pub end: usize,
    pub kind: Kind,
    pub decoded: String,
}

/// Every decodable span of `text`, in order and without overlap. Percent and
/// unicode-escape spans win over base64 runs that overlap them; text decoded
/// from them is searched again at the next level.
pub fn find_spans(text: &str) -> Vec<Span> {
    let mut spans = escape_spans(text);
    let mut base = base64_spans(text);
    base.retain(|b| !spans.iter().any(|s| b.start < s.end && s.start < b.end));
    spans.append(&mut base);
    spans.sort_by_key(|s| s.start);
    spans
}

fn is_token_break(b: u8) -> bool {
    b.is_ascii_whitespace() || matches!(b, b'"' | b'\'' | b'`' | b'<' | b'>')
}

/// Percent and `\u` escape spans: a run without whitespace or quotes that
/// holds at least one escape.
fn escape_spans(text: &str) -> Vec<Span> {
    let bytes = text.as_bytes();
    let mut out = Vec::new();
    let mut attempts = 0;
    let mut i = 0;
    while i < bytes.len() {
        if is_token_break(bytes[i]) {
            i += 1;
            continue;
        }
        let start = i;
        while i < bytes.len() && !is_token_break(bytes[i]) {
            i += 1;
        }
        let run = &text[start..i];
        if run.len() > MAX_SPAN || !(run.contains('%') || run.contains("\\u")) {
            continue;
        }
        attempts += 1;
        if attempts > MAX_ATTEMPTS {
            break;
        }
        let pct = percent_decode(run);
        let uni = pct.as_deref().map_or_else(|| unicode_decode(run), |_| None);
        // A run that holds both kinds yields the percent step first; the
        // unicode escapes are decoded at the next level.
        let (kind, decoded) = match (pct, uni) {
            (Some(d), _) => (Kind::Percent, d),
            (None, Some(d)) => (Kind::Unicode, d),
            _ => continue,
        };
        if decoded != run {
            out.push(Span {
                start,
                end: i,
                kind,
                decoded,
            });
        }
    }
    out
}

fn hex_val(b: u8) -> Option<u8> {
    match b {
        b'0'..=b'9' => Some(b - b'0'),
        b'a'..=b'f' => Some(b - b'a' + 10),
        b'A'..=b'F' => Some(b - b'A' + 10),
        _ => None,
    }
}

/// Decodes every `%XX`; `None` when there is none or the result is not UTF-8.
fn percent_decode(s: &str) -> Option<String> {
    let b = s.as_bytes();
    let mut out = Vec::with_capacity(b.len());
    let mut any = false;
    let mut i = 0;
    while i < b.len() {
        if b[i] == b'%'
            && i + 2 < b.len()
            && let (Some(h), Some(l)) = (hex_val(b[i + 1]), hex_val(b[i + 2]))
        {
            out.push(h << 4 | l);
            any = true;
            i += 3;
            continue;
        }
        out.push(b[i]);
        i += 1;
    }
    if !any {
        return None;
    }
    String::from_utf8(out).ok()
}

/// Decodes every `\uXXXX` (with surrogate pairs); `None` when there is none.
fn unicode_decode(s: &str) -> Option<String> {
    fn unit(b: &[u8], i: usize) -> Option<u32> {
        if b.get(i) == Some(&b'\\') && b.get(i + 1) == Some(&b'u') && i + 6 <= b.len() {
            let mut v = 0u32;
            for k in 0..4 {
                v = v << 4 | u32::from(hex_val(b[i + 2 + k])?);
            }
            Some(v)
        } else {
            None
        }
    }
    let b = s.as_bytes();
    let mut out = String::with_capacity(s.len());
    let mut any = false;
    let mut i = 0;
    let mut plain = 0;
    while i < b.len() {
        if let Some(u) = unit(b, i) {
            let (ch, used) = match u {
                0xD800..=0xDBFF => match unit(b, i + 6) {
                    Some(lo @ 0xDC00..=0xDFFF) => (
                        char::from_u32(0x10000 + ((u - 0xD800) << 10) + (lo - 0xDC00)),
                        12,
                    ),
                    _ => (None, 6),
                },
                _ => (char::from_u32(u), 6),
            };
            if let Some(c) = ch {
                out.push_str(&s[plain..i]);
                out.push(c);
                any = true;
                i += used;
                plain = i;
                continue;
            }
        }
        i += 1;
    }
    out.push_str(&s[plain..]);
    any.then_some(out)
}

fn is_b64_byte(b: u8) -> bool {
    b.is_ascii_alphanumeric() || matches!(b, b'+' | b'/' | b'-' | b'_')
}

fn base64_spans(text: &str) -> Vec<Span> {
    let bytes = text.as_bytes();
    let mut out = Vec::new();
    let mut attempts = 0;
    let mut i = 0;
    while i < bytes.len() {
        if !is_b64_byte(bytes[i]) {
            i += 1;
            continue;
        }
        let start = i;
        while i < bytes.len() && is_b64_byte(bytes[i]) {
            i += 1;
        }
        let mut end = i;
        while end < bytes.len() && end - i < 2 && bytes[end] == b'=' {
            end += 1;
        }
        let run = &text[start..i];
        if run.len() < MIN_BASE64 || run.len() > MAX_SPAN {
            i = end.max(i);
            continue;
        }
        attempts += 1;
        if attempts > MAX_ATTEMPTS {
            break;
        }
        if let Some(decoded) = base64_decode(run) {
            out.push(Span {
                start,
                end,
                kind: Kind::Base64,
                decoded,
            });
        }
        i = end.max(i);
    }
    out
}

/// Decodes a base64 run in the standard or the URL-safe alphabet (padding
/// already removed). The bytes must be printable ASCII or line breaks, so
/// binary data and random identifiers are dropped.
fn base64_decode(run: &str) -> Option<String> {
    let std = run.bytes().all(|b| b != b'-' && b != b'_');
    let url = run.bytes().all(|b| b != b'+' && b != b'/');
    if !std && !url {
        return None;
    }
    let b = run.as_bytes();
    if b.len() % 4 == 1 {
        return None;
    }
    let mut out = Vec::with_capacity(b.len() * 3 / 4);
    let (mut acc, mut bits) = (0u32, 0u32);
    for &c in b {
        let v = match c {
            b'A'..=b'Z' => c - b'A',
            b'a'..=b'z' => c - b'a' + 26,
            b'0'..=b'9' => c - b'0' + 52,
            b'+' | b'-' => 62,
            _ => 63,
        };
        acc = acc << 6 | u32::from(v);
        bits += 6;
        if bits >= 8 {
            bits -= 8;
            out.push((acc >> bits) as u8);
            acc &= (1 << bits) - 1;
        }
    }
    let printable = out
        .iter()
        .all(|&c| matches!(c, 0x20..=0x7e | b'\t' | b'\n' | b'\r'));
    if out.is_empty() || !printable {
        return None;
    }
    String::from_utf8(out).ok()
}

#[cfg(test)]
mod tests {
    use super::*;

    fn b64(s: &str) -> String {
        const A: &[u8] = b"ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";
        let mut out = String::new();
        for chunk in s.as_bytes().chunks(3) {
            let n = chunk
                .iter()
                .enumerate()
                .fold(0u32, |a, (i, &c)| a | u32::from(c) << (16 - 8 * i));
            for k in 0..=chunk.len() {
                out.push(A[(n >> (18 - 6 * k) & 63) as usize] as char);
            }
            for _ in chunk.len()..3 {
                out.push('=');
            }
        }
        out
    }

    #[test]
    fn base64_round_trip_with_padding() {
        for s in [
            "token=abcdefghijklmnop",
            "hello world, this is text",
            "x=1\ny=2 and more",
        ] {
            let spans = find_spans(&b64(s));
            assert_eq!(spans.len(), 1, "{s}");
            assert_eq!(spans[0].decoded, s);
        }
    }

    #[test]
    fn url_safe_alphabet_decodes() {
        // 0xfb 0xef are '+' and '/' in the standard alphabet, but '>>>>'
        // gives '-'/'_' free text; use text whose encoding holds both.
        let std = b64("??>>??>>??>>??>>??>>??>>");
        assert!(std.contains('/') || std.contains('+'));
        let url = std.replace('+', "-").replace('/', "_");
        let spans = find_spans(url.trim_end_matches('='));
        assert_eq!(spans[0].decoded, "??>>??>>??>>??>>??>>??>>");
    }

    #[test]
    fn binary_payload_is_dropped() {
        // 24 random-looking bytes encode to 32 characters that decode to
        // non-printable bytes.
        assert!(find_spans("q83vEjRWeJq83vEjRWeJq83vEjRWeJq8").is_empty());
    }

    #[test]
    fn percent_and_unicode_escapes() {
        let s = find_spans("a=tok%3Den%2Fvalue");
        assert_eq!(
            (s[0].kind, s[0].decoded.as_str()),
            (Kind::Percent, "a=tok=en/value")
        );
        let s = find_spans(r#"{"k":"AK\u0049A\ud83d\ude00"}"#);
        assert_eq!(
            (s[0].kind, s[0].decoded.as_str()),
            (Kind::Unicode, "AKIA\u{1F600}")
        );
    }

    #[test]
    fn invalid_percent_utf8_is_dropped() {
        assert!(find_spans("x=%ff%fe").is_empty());
    }
}
