//! Code context window for code Findings (Req 21.1).
//!
//! The window holds the Finding's own lines plus up to [`CONTEXT_LINES`]
//! lines before and after them; it is shorter at the start or end of a file.

/// Lines of context kept before the first and after the last Finding line.
pub const CONTEXT_LINES: u32 = 10;

/// Source lines `start_line - 10 ..= end_line + 10` (1-based, clamped to the
/// file), joined with `\n`, without a trailing newline. A `\r` before a line
/// break is dropped. Invalid UTF-8 is replaced. Returns `None` when the range
/// lies outside the file or is empty.
#[must_use]
pub fn context_window(src: &[u8], start_line: u32, end_line: u32) -> Option<String> {
    if start_line == 0 || end_line < start_line {
        return None;
    }
    let text = String::from_utf8_lossy(src);
    let mut lines: Vec<&str> = text.split('\n').collect();
    // A final newline does not start another line.
    if lines.last() == Some(&"") {
        lines.pop();
    }
    let total = u32::try_from(lines.len()).unwrap_or(u32::MAX);
    if start_line > total {
        return None;
    }
    let first = start_line.saturating_sub(CONTEXT_LINES).max(1);
    let last = end_line.saturating_add(CONTEXT_LINES).min(total);
    let window: Vec<&str> = lines[(first as usize - 1)..last as usize]
        .iter()
        .map(|l| l.strip_suffix('\r').unwrap_or(l))
        .collect();
    Some(window.join("\n"))
}

#[cfg(test)]
mod tests {
    use super::*;
    use proptest::prelude::*;

    fn numbered(n: u32) -> Vec<u8> {
        (1..=n)
            .map(|i| format!("l{i}\n"))
            .collect::<String>()
            .into_bytes()
    }

    #[test]
    fn middle_has_ten_each_side() {
        let c = context_window(&numbered(100), 50, 50).unwrap();
        let v: Vec<&str> = c.lines().collect();
        assert_eq!((v.len(), v[0], v[20]), (21, "l40", "l60"));
    }

    #[test]
    fn clamped_at_start_and_end() {
        let c = context_window(&numbered(100), 3, 3).unwrap();
        assert_eq!(c.lines().count(), 3 - 1 + 1 + 10);
        assert!(c.starts_with("l1\n"));
        let c = context_window(&numbered(20), 19, 20).unwrap();
        assert!(c.ends_with("l20") && c.starts_with("l9\n"));
    }

    #[test]
    fn multi_line_finding_and_crlf() {
        let c = context_window(b"a\r\nb\r\nc", 2, 3).unwrap();
        assert_eq!(c, "a\nb\nc");
    }

    #[test]
    fn out_of_range_is_none() {
        assert_eq!(context_window(b"a\n", 2, 2), None);
        assert_eq!(context_window(b"", 1, 1), None);
        assert_eq!(context_window(b"a\n", 0, 1), None);
    }

    proptest! {
        #![proptest_config(ProptestConfig::with_cases(256))]

        // Feature: bellu-scan, Property 80: Code context window bounds
        /// **Validates: Requirements 21.1**
        #[test]
        fn prop80_code_context_window_bounds(
            lines in proptest::collection::vec("[a-z0-9 ]{0,6}", 0..60),
            crlf in proptest::collection::vec(any::<bool>(), 60),
            final_nl in any::<bool>(),
            s in 0u32..80,
            len in 0u32..30,
            reversed in any::<bool>(),
        ) {
            let mut src = String::new();
            for (i, l) in lines.iter().enumerate() {
                src.push_str(l);
                if i + 1 < lines.len() || final_nl {
                    src.push_str(if crlf[i] { "\r\n" } else { "\n" });
                }
            }
            // An empty last line without a final break is not a line.
            let mut lines = lines;
            if !final_nl && lines.last().is_some_and(String::is_empty) {
                lines.pop();
            }
            let total = u32::try_from(lines.len()).unwrap();
            let e = if reversed { s.saturating_sub(len + 1) } else { s + len };
            let got = context_window(src.as_bytes(), s, e);
            if s == 0 || e < s || s > total {
                prop_assert_eq!(got, None);
            } else {
                let first = s.saturating_sub(10).max(1);
                let last = (e + 10).min(total);
                let want = lines[(first - 1) as usize..last as usize].join("\n");
                let got = got.unwrap();
                prop_assert!(!got.contains('\r'));
                prop_assert_eq!(got, want);
            }
        }
    }
}
