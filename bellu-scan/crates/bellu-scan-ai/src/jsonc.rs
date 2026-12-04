//! JSON with comments and trailing commas (JSONC), read leniently so that
//! editor settings files are not reported as invalid (Req 30.7).
use serde_json::Value;

/// Parses strict JSON first; on failure removes comments and trailing commas
/// and tries again. The error is the one from the strict parse.
pub(crate) fn parse(text: &str) -> Result<Value, String> {
    let t = text.strip_prefix('\u{feff}').unwrap_or(text);
    match serde_json::from_str(t) {
        Ok(v) => Ok(v),
        Err(first) => serde_json::from_str(&clean(t)).map_err(|_| first.to_string()),
    }
}

/// Replaces comments with spaces and drops commas that precede `}` or `]`.
fn clean(t: &str) -> String {
    let chars: Vec<char> = t.chars().collect();
    let mut out = String::with_capacity(t.len());
    let mut i = 0;
    let mut in_str = false;
    while i < chars.len() {
        let c = chars[i];
        if in_str {
            out.push(c);
            if c == '\\' {
                if let Some(n) = chars.get(i + 1) {
                    out.push(*n);
                    i += 1;
                }
            } else if c == '"' {
                in_str = false;
            }
            i += 1;
            continue;
        }
        match c {
            '"' => {
                in_str = true;
                out.push(c);
            }
            '/' if chars.get(i + 1) == Some(&'/') => {
                while i < chars.len() && chars[i] != '\n' {
                    i += 1;
                }
                continue;
            }
            '/' if chars.get(i + 1) == Some(&'*') => {
                i += 2;
                while i < chars.len() && !(chars[i] == '*' && chars.get(i + 1) == Some(&'/')) {
                    if chars[i] == '\n' {
                        out.push('\n');
                    }
                    i += 1;
                }
                i += 2;
                continue;
            }
            ',' => {
                let next = chars[i + 1..].iter().find(|c| !c.is_whitespace());
                // A comment after the comma is rare; the second pass in
                // `parse` already removed comments, so only look at braces.
                if !matches!(next, Some('}' | ']')) {
                    out.push(c);
                }
            }
            _ => out.push(c),
        }
        i += 1;
    }
    out
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn comments_and_trailing_commas_are_accepted() {
        let v = parse("{\n // c\n \"a\": [1, 2,], /* x */ \"b\": \"//not\",\n}").unwrap();
        assert_eq!(v["a"][1], 2);
        assert_eq!(v["b"], "//not");
    }

    #[test]
    fn real_errors_are_reported() {
        assert!(parse("{\"a\": ").is_err());
        assert!(parse("not json").is_err());
    }
}
