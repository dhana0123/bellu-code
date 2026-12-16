//! A small value check for secrets written into agent and MCP configuration.
//!
//! `bellu-scan-ai` depends on the SAST crate only, so it cannot call the
//! Secrets_Engine. This check is deliberately narrow: environment references
//! and placeholders never count, and an unknown token needs length, mixed
//! character classes and entropy (design: AI_Engine).
use std::collections::BTreeMap;
use std::sync::OnceLock;

use regex::Regex;

/// Smallest length of a token with no known provider shape.
const MIN_LEN: usize = 20;
/// Smallest Shannon entropy (bits per character) of such a token.
const MIN_ENTROPY: f64 = 3.5;

fn shapes() -> &'static Regex {
    static RE: OnceLock<Regex> = OnceLock::new();
    RE.get_or_init(|| {
        Regex::new(concat!(
            r"^(?:sk-[A-Za-z0-9_\-]{20,}",
            r"|gh[pousr]_[A-Za-z0-9]{30,}",
            r"|github_pat_[A-Za-z0-9_]{30,}",
            r"|glpat-[A-Za-z0-9_\-]{16,}",
            r"|xox[abprs]-[A-Za-z0-9\-]{10,}",
            r"|xapp-[A-Za-z0-9\-]{10,}",
            r"|AKIA[0-9A-Z]{16}",
            r"|AIza[0-9A-Za-z_\-]{35}",
            r"|hf_[A-Za-z]{30,}",
            r"|npm_[A-Za-z0-9]{30,}",
            r"|[sr]k_live_[A-Za-z0-9]{16,}",
            r"|eyJ[A-Za-z0-9_\-]{8,}\.[A-Za-z0-9_\-]{8,}\.[A-Za-z0-9_\-]{8,})"
        ))
        .expect("static regex")
    })
}

/// True when `v` is a reference to an environment variable, not a value.
pub(crate) fn is_env_reference(v: &str) -> bool {
    let v = v.trim();
    if v.starts_with("${") || v.starts_with("{env:") || v.starts_with("{{") {
        return true;
    }
    if let Some(rest) = v.strip_prefix('$') {
        return !rest.is_empty() && rest.chars().all(|c| c.is_ascii_alphanumeric() || c == '_');
    }
    v.len() > 2 && v.starts_with('%') && v.ends_with('%')
}

fn is_placeholder(v: &str) -> bool {
    let l = v.to_lowercase();
    if v.starts_with('<') && v.ends_with('>') {
        return true;
    }
    const WORDS: [&str; 14] = [
        "your",
        "xxxx",
        "changeme",
        "change-me",
        "example",
        "placeholder",
        "replace",
        "dummy",
        "redacted",
        "secret",
        "password",
        "token",
        "insert",
        "todo",
    ];
    if l.contains("****") || l.contains("...") {
        return true;
    }
    // Words alone are placeholders; a real token that merely contains one is
    // long and mixed, so only reject when the value is mostly that word.
    WORDS
        .iter()
        .any(|w| l.contains(w) && l.len() <= w.len() + 12)
        || matches!(l.as_str(), "none" | "null" | "true" | "false" | "test")
}

fn entropy(s: &str) -> f64 {
    let mut counts: BTreeMap<char, usize> = BTreeMap::new();
    for c in s.chars() {
        *counts.entry(c).or_default() += 1;
    }
    let n = s.chars().count() as f64;
    counts
        .values()
        .map(|c| {
            let p = *c as f64 / n;
            -p * p.log2()
        })
        .sum()
}

/// Removes an authorization scheme prefix and surrounding quotes.
fn bare(v: &str) -> &str {
    let mut v = v.trim().trim_matches(['"', '\'']);
    for p in ["Bearer ", "Basic ", "Token ", "bearer ", "basic ", "token "] {
        if let Some(r) = v.strip_prefix(p) {
            v = r.trim();
            break;
        }
    }
    v
}

/// True when `value` looks like a credential written into a file.
pub(crate) fn looks_secret(value: &str) -> bool {
    let v = bare(value);
    if v.is_empty() || is_env_reference(v) || is_placeholder(v) {
        return false;
    }
    if shapes().is_match(v) {
        return true;
    }
    if v.len() < MIN_LEN
        || v.contains(char::is_whitespace)
        || v.contains("://")
        || v.starts_with(['/', '.', '~'])
        || v.contains('\\')
    {
        return false;
    }
    let digit = v.chars().any(|c| c.is_ascii_digit());
    let letter = v.chars().any(|c| c.is_ascii_alphabetic());
    digit && letter && entropy(v) >= MIN_ENTROPY
}

/// A secret inside a URL: a password in the user info, or a query value.
pub(crate) fn url_secret(url: &str) -> Option<String> {
    let rest = url.split_once("://")?.1;
    let authority = rest.split(['/', '?', '#']).next().unwrap_or("");
    if let Some((info, _)) = authority.rsplit_once('@')
        && let Some((_, pw)) = info.split_once(':')
        && (looks_secret(pw) || (!pw.is_empty() && !is_env_reference(pw) && !is_placeholder(pw)))
    {
        return Some(pw.to_owned());
    }
    let query = rest.split_once('?')?.1.split('#').next().unwrap_or("");
    for pair in query.split('&') {
        if let Some((_, v)) = pair.split_once('=')
            && looks_secret(v)
        {
            return Some(v.to_owned());
        }
    }
    None
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn references_and_placeholders_are_not_secrets() {
        for v in [
            "${API_TOKEN}",
            "Bearer ${API_TOKEN}",
            "$TOKEN",
            "{env:KEY}",
            "<your-api-key>",
            "your-api-key-here",
            "changeme",
            "true",
            "https://example.com/mcp",
            "/usr/local/bin/server",
            "short",
        ] {
            assert!(!looks_secret(v), "{v}");
        }
    }

    #[test]
    fn provider_shapes_and_high_entropy_tokens_are_secrets() {
        for v in [
            "sk-proj-abcdefghijklmnopqrstuvwx0123",
            "Bearer ghp_abcdefghijklmnopqrstuvwxyz0123456789",
            "AKIAABCDEFGHIJKLMNOP",
            "k3J9xQ2mZ8vL1pR7tY4wB6nC0dF5gH",
        ] {
            assert!(looks_secret(v), "{v}");
        }
    }

    #[test]
    fn urls_with_credentials() {
        assert_eq!(
            url_secret("https://user:hunter2xyz@host.example/mcp").as_deref(),
            Some("hunter2xyz")
        );
        assert!(
            url_secret("https://host.example/mcp?key=k3J9xQ2mZ8vL1pR7tY4wB6nC0dF5gH").is_some()
        );
        assert!(url_secret("https://host.example/mcp?mode=fast").is_none());
        assert!(url_secret("https://user:${PW}@host.example/").is_none());
    }
}
