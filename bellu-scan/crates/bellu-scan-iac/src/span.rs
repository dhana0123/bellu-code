//! Maps a JSON-pointer style `path` inside an [`crate::IacDoc`] value to the
//! source lines it came from.

use std::collections::BTreeMap;

/// A 1-based, inclusive line range, optionally tied to a file (Terraform
/// documents span several files; every other format has a single file).
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Span {
    pub file: Option<String>,
    pub start: usize,
    pub end: usize,
}

/// Path to line-range table. Paths are RFC 6901 pointers (`/stages/0/commands/2`).
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct SpanIndex {
    entries: BTreeMap<String, Span>,
}

impl SpanIndex {
    #[must_use]
    pub fn new() -> Self {
        Self::default()
    }

    pub fn insert(&mut self, path: impl Into<String>, span: Span) {
        self.entries.insert(path.into(), span);
    }

    /// Exact lookup.
    #[must_use]
    pub fn get(&self, path: &str) -> Option<&Span> {
        self.entries.get(path)
    }

    /// All entries in path order.
    pub fn iter(&self) -> impl Iterator<Item = (&String, &Span)> {
        self.entries.iter()
    }

    /// Every span, for in-place changes (paths stay as they are).
    pub fn spans_mut(&mut self) -> impl Iterator<Item = &mut Span> {
        self.entries.values_mut()
    }
    #[must_use]
    pub fn len(&self) -> usize {
        self.entries.len()
    }

    #[must_use]
    pub fn is_empty(&self) -> bool {
        self.entries.is_empty()
    }

    /// Lines for `path`: the nearest recorded ancestor, else the whole-file
    /// fallback `1..=1` (design: "whole-file fallback 1/1").
    #[must_use]
    pub fn resolve(&self, path: &str) -> Span {
        let mut p = path;
        loop {
            if let Some(s) = self.entries.get(p) {
                return s.clone();
            }
            match p.rfind('/') {
                Some(i) => p = &p[..i],
                None => {
                    return Span {
                        file: None,
                        start: 1,
                        end: 1,
                    };
                }
            }
        }
    }
}

/// Append one reference token to a pointer, escaping `~` and `/`.
#[must_use]
pub fn push_token(path: &str, token: &str) -> String {
    let mut out = String::with_capacity(path.len() + token.len() + 1);
    out.push_str(path);
    out.push('/');
    for c in token.chars() {
        match c {
            '~' => out.push_str("~0"),
            '/' => out.push_str("~1"),
            c => out.push(c),
        }
    }
    out
}
