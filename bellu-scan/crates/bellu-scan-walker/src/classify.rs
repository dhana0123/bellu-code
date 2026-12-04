//! Per-file classification: binary, minified, vendored, generated.

/// Directories the Walker prunes unless included (Requirement 7.4).
pub const NOISE_DIRS: &[&str] = &["node_modules", "vendor", "target", "dist", "build", ".git"];
/// Included noise directories whose files are marked `vendored`.
pub const VENDORED_DIRS: &[&str] = &["node_modules", "vendor"];
/// Included noise directories whose files are marked `generated`.
pub const GENERATED_DIRS: &[&str] = &["target", "dist", "build"];

/// Bytes inspected for a NUL byte (Requirement 7.5).
pub const BINARY_SNIFF_LEN: usize = 8 * 1024;
/// Files smaller than this many bytes are never minified.
pub const MINIFIED_MIN_SIZE: usize = 2000;
/// A first line longer than this many characters marks a minified file.
pub const MINIFIED_MAX_FIRST_LINE: usize = 1000;
/// An average line longer than this many characters marks a minified file.
pub const MINIFIED_MAX_AVG_LINE: usize = 300;

/// True when the first [`BINARY_SNIFF_LEN`] bytes hold a NUL byte.
pub fn is_binary(content: &[u8]) -> bool {
    content[..content.len().min(BINARY_SNIFF_LEN)].contains(&0)
}

/// True for text of at least [`MINIFIED_MIN_SIZE`] bytes whose first line is
/// longer than [`MINIFIED_MAX_FIRST_LINE`] characters or whose average line
/// is longer than [`MINIFIED_MAX_AVG_LINE`] characters.
///
/// Characters are UTF-8 scalar starts (invalid bytes count as one each).
/// Line lengths exclude the `\n`; a final line without `\n` counts as a line.
pub fn is_minified(content: &[u8]) -> bool {
    if content.len() < MINIFIED_MIN_SIZE {
        return false;
    }
    let first_end = content
        .iter()
        .position(|&b| b == b'\n')
        .unwrap_or(content.len());
    if char_count(&content[..first_end]) > MINIFIED_MAX_FIRST_LINE {
        return true;
    }
    let newlines = content.iter().filter(|&&b| b == b'\n').count();
    let lines = newlines + usize::from(content.last() != Some(&b'\n'));
    let line_chars = char_count(content) - newlines;
    // average > MAX  <=>  line_chars > MAX * lines (exact, no rounding).
    line_chars > MINIFIED_MAX_AVG_LINE * lines
}

fn char_count(bytes: &[u8]) -> usize {
    bytes.iter().filter(|&&b| (b & 0xC0) != 0x80).count()
}

/// `(vendored, generated)` for a Target-relative `/` path.
pub(crate) fn path_flags(rel: &str) -> (bool, bool) {
    let (dirs, name) = match rel.rsplit_once('/') {
        Some((dirs, name)) => (dirs, name),
        None => ("", rel),
    };
    let mut vendored = false;
    let mut generated = name.contains(".min.");
    for seg in dirs.split('/').filter(|s| !s.is_empty()) {
        vendored |= VENDORED_DIRS.contains(&seg);
        generated |= GENERATED_DIRS.contains(&seg);
    }
    (vendored, generated)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn nul_at_last_sniffed_byte_is_binary() {
        let mut v = vec![b'a'; BINARY_SNIFF_LEN + 10];
        v[BINARY_SNIFF_LEN - 1] = 0;
        assert!(is_binary(&v));
    }

    #[test]
    fn nul_just_after_sniff_window_is_text() {
        let mut v = vec![b'a'; BINARY_SNIFF_LEN + 10];
        v[BINARY_SNIFF_LEN] = 0;
        assert!(!is_binary(&v));
    }

    #[test]
    fn empty_is_text_and_not_minified() {
        assert!(!is_binary(b""));
        assert!(!is_minified(b""));
    }

    #[test]
    fn small_file_is_never_minified() {
        let one_line = vec![b'x'; MINIFIED_MIN_SIZE - 1];
        assert!(!is_minified(&one_line));
    }

    #[test]
    fn first_line_boundary() {
        // 1000-char first line, padded with short lines to reach 2000 bytes.
        let mut at = vec![b'x'; MINIFIED_MAX_FIRST_LINE];
        at.push(b'\n');
        while at.len() < MINIFIED_MIN_SIZE {
            at.extend_from_slice(b"y\n");
        }
        assert!(!is_minified(&at));
        let mut over = vec![b'x'; MINIFIED_MAX_FIRST_LINE + 1];
        over.push(b'\n');
        while over.len() < MINIFIED_MIN_SIZE {
            over.extend_from_slice(b"y\n");
        }
        assert!(is_minified(&over));
    }

    #[test]
    fn average_line_boundary() {
        // Lines of exactly 300 chars: average 300 is not minified.
        let line = |n: usize| {
            let mut l = vec![b'x'; n];
            l.push(b'\n');
            l
        };
        let at: Vec<u8> = (0..7).flat_map(|_| line(300)).collect();
        assert!(at.len() >= MINIFIED_MIN_SIZE);
        assert!(!is_minified(&at));
        let over: Vec<u8> = (0..7).flat_map(|_| line(301)).collect();
        assert!(is_minified(&over));
    }

    #[test]
    fn minified_size_boundary_single_line() {
        // One 1999-byte line: below the size gate. 2000 bytes: over 1000 chars.
        assert!(!is_minified(&vec![b'x'; 1999]));
        assert!(is_minified(&vec![b'x'; 2000]));
    }

    #[test]
    fn multibyte_characters_count_once() {
        // 700 two-byte chars = 1400 bytes on the first line: 700 chars, not
        // over 1000; the rest are short lines.
        let mut v = "é".repeat(700).into_bytes();
        v.push(b'\n');
        while v.len() < MINIFIED_MIN_SIZE {
            v.extend_from_slice(b"y\n");
        }
        assert!(!is_minified(&v));
    }

    #[test]
    fn path_flags_use_directories_only() {
        assert_eq!(path_flags("vendor/a.go"), (true, false));
        assert_eq!(path_flags("web/node_modules/x/i.js"), (true, false));
        assert_eq!(path_flags("dist/app.js"), (false, true));
        assert_eq!(path_flags("static/app.min.js"), (false, true));
        assert_eq!(path_flags("src/vendor.go"), (false, false));
        assert_eq!(path_flags("build"), (false, false));
    }
}
