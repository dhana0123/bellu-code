//! Source masking and a path scanner shared by the Go and Rust analyses.
//!
//! The parser (tree-sitter) finds the items of a file. Inside an item the
//! analysis only needs the names it mentions, so comments and string and
//! character literals are blanked out first and a small scanner reads the
//! identifiers, `a::b::c` paths and `.member` accesses of what is left.
use tree_sitter::Node;
/// Blanks the byte ranges of the nodes whose kind is in `kinds`, keeping
/// newlines and the length of the text.
pub(super) fn mask(src: &[u8], root: Node<'_>, kinds: &[&str]) -> Vec<u8> {
    let mut out = src.to_vec();
    let mut cursor = root.walk();
    let mut descend = true;
    loop {
        let node = cursor.node();
        let hide = kinds.contains(&node.kind());
        if hide {
            for b in &mut out[node.start_byte()..node.end_byte().min(src.len())] {
                if *b != b'\n' {
                    *b = b' ';
                }
            }
            descend = false;
        }
        if descend && cursor.goto_first_child() {
            continue;
        }
        loop {
            if cursor.goto_next_sibling() {
                descend = true;
                break;
            }
            if !cursor.goto_parent() {
                return out;
            }
        }
    }
}
/// A name sequence found by [`scan`].
#[derive(Debug, Clone, PartialEq, Eq)]
pub(super) enum Tok {
    /// `a` or, when `colons` is set, `a::b::c`. `start` and `end` are byte
    /// offsets in the scanned text.
    Path {
        segs: Vec<String>,
        start: usize,
        end: usize,
    },
    /// A name that follows a `.`.
    Member { name: String, start: usize },
}
fn is_ident_start(b: u8) -> bool {
    b.is_ascii_alphabetic() || b == b'_' || b >= 0x80
}
fn is_ident_byte(b: u8) -> bool {
    b.is_ascii_alphanumeric() || b == b'_' || b >= 0x80
}
/// Reads the names of `text` (already masked). With `colons`, `a::b` is one
/// path; the turbofish `a::<T>` ends the path.
pub(super) fn scan(text: &[u8], colons: bool) -> Vec<Tok> {
    let mut out = Vec::new();
    let mut i = 0;
    while i < text.len() {
        let b = text[i];
        if b.is_ascii_digit() {
            while i < text.len()
                && (is_ident_byte(text[i])
                    || text[i] == b'.' && i + 1 < text.len() && text[i + 1].is_ascii_digit())
            {
                i += 1;
            }
            continue;
        }
        if !is_ident_start(b) {
            i += 1;
            continue;
        }
        let start = i;
        let mut j = i;
        while j < text.len() && is_ident_byte(text[j]) {
            j += 1;
        }
        let first = String::from_utf8_lossy(&text[start..j]).into_owned();
        // A name after a dot is a member, not the start of a path.
        let mut k = start;
        while k > 0 && text[k - 1].is_ascii_whitespace() {
            k -= 1;
        }
        let member = k > 0 && text[k - 1] == b'.' && !(k > 1 && text[k - 2] == b'.');
        if member {
            out.push(Tok::Member { name: first, start });
            i = j;
            continue;
        }
        let mut segs = vec![first];
        if colons {
            while text[j..].starts_with(b"::") {
                let mut n = j + 2;
                while n < text.len() && text[n].is_ascii_whitespace() {
                    n += 1;
                }
                if n < text.len() && is_ident_start(text[n]) {
                    let s = n;
                    while n < text.len() && is_ident_byte(text[n]) {
                        n += 1;
                    }
                    segs.push(String::from_utf8_lossy(&text[s..n]).into_owned());
                    j = n;
                } else {
                    break;
                }
            }
        }
        out.push(Tok::Path {
            segs,
            start,
            end: j,
        });
        i = j;
    }
    out
}
#[cfg(test)]
mod tests {
    use super::*;
    fn paths(s: &str, colons: bool) -> Vec<String> {
        scan(s.as_bytes(), colons)
            .into_iter()
            .map(|t| match t {
                Tok::Path { segs, .. } => segs.join("::"),
                Tok::Member { name, .. } => format!(".{name}"),
            })
            .collect()
    }
    #[test]
    fn rust_paths_and_members() {
        assert_eq!(
            paths(
                "let t = time::OffsetDateTime::now_local().unwrap(); x.0.y(1.5)",
                true
            ),
            [
                "let",
                "t",
                "time::OffsetDateTime::now_local",
                ".unwrap",
                "x",
                ".y"
            ]
        );
        assert_eq!(paths("a::<T>::b", true), ["a", "T", "b"]);
    }
    #[test]
    fn go_selectors_are_a_path_then_a_member() {
        let t = scan(b"yaml.Unmarshal(x).Foo()", false);
        assert!(matches!(&t[0], Tok::Path { segs, end: 4, .. } if segs == &["yaml"]));
        assert!(matches!(&t[1], Tok::Member { name, start: 5 } if name == "Unmarshal"));
        assert!(matches!(&t[3], Tok::Member { name, .. } if name == "Foo"));
    }
    #[test]
    fn masking_hides_comments_and_strings() {
        let src = b"// a.b\nlet s = \"c.d\"; e.f";
        let mut p = tree_sitter::Parser::new();
        p.set_language(&tree_sitter_rust::LANGUAGE.into()).unwrap();
        let tree = p.parse(src, None).unwrap();
        let m = mask(src, tree.root_node(), &["line_comment", "string_literal"]);
        assert_eq!(m.len(), src.len());
        let text = String::from_utf8(m).unwrap();
        assert!(!text.contains("a.b") && !text.contains("c.d") && text.contains("e.f"));
    }
}
