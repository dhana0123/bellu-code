//! One tree-sitter parse per file, tolerant of syntax errors (Req 17.7).

use std::cell::RefCell;
use std::collections::HashMap;
use std::fmt;
use std::ops::ControlFlow;

use bellu_scan_finding::{RelPath, Warning};
use tree_sitter::{Node, ParseOptions, Parser, Tree};

use crate::budget;
use crate::lang::Language;

/// Why no tree was produced.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum ParseError {
    /// The thread's deadline passed while parsing (cooperative, Req 18.7).
    BudgetExceeded,
    /// The linked grammar does not match the tree-sitter runtime.
    Grammar(String),
}

impl fmt::Display for ParseError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            ParseError::BudgetExceeded => f.write_str("parse stopped: time budget exceeded"),
            ParseError::Grammar(e) => write!(f, "grammar error: {e}"),
        }
    }
}

impl std::error::Error for ParseError {}

thread_local! {
    /// One parser per language per thread; a parser is cheap to keep and
    /// costly to rebuild.
    static PARSERS: RefCell<HashMap<Language, Parser>> = RefCell::new(HashMap::new());
}

/// A parsed file. The source bytes stay with the caller.
#[derive(Debug)]
pub struct ParsedFile {
    pub language: Language,
    pub tree: Tree,
}

/// Parses `src`, polling the thread deadline from the parse progress callback.
/// A file with syntax errors still returns a tree; see [`ParsedFile::has_error`].
pub fn parse(language: Language, src: &[u8]) -> Result<ParsedFile, ParseError> {
    PARSERS.with(|cell| {
        let mut parsers = cell.borrow_mut();
        let parser = match parsers.entry(language) {
            std::collections::hash_map::Entry::Occupied(e) => e.into_mut(),
            std::collections::hash_map::Entry::Vacant(e) => {
                let mut p = Parser::new();
                p.set_language(&language.grammar())
                    .map_err(|err| ParseError::Grammar(err.to_string()))?;
                e.insert(p)
            }
        };
        let mut input = |i: usize, _: tree_sitter::Point| src.get(i..).unwrap_or_default();
        let mut progress = |_: &tree_sitter::ParseState| {
            // `true` cancels the parse.
            budget::expired()
        };
        let options = ParseOptions::new().progress_callback(&mut progress);
        let tree = parser.parse_with_options(&mut input, None, Some(options));
        match tree {
            Some(tree) => Ok(ParsedFile { language, tree }),
            None => {
                // A cancelled parse leaves resumable state behind; drop it.
                parser.reset();
                Err(ParseError::BudgetExceeded)
            }
        }
    })
}

impl ParsedFile {
    pub fn root(&self) -> Node<'_> {
        self.tree.root_node()
    }

    /// True when the tree holds an `ERROR` or a missing node.
    pub fn has_error(&self) -> bool {
        self.root().has_error()
    }

    /// Visits, in source order, every node that parsed. An `ERROR` node is
    /// skipped together with its subtree, and a missing node is skipped; the
    /// rest of the tree is still visited. `visit` returning `Break` stops the
    /// walk. Returns false when the deadline passed before the walk finished.
    pub fn visit_valid<'t>(&'t self, mut visit: impl FnMut(Node<'t>) -> ControlFlow<()>) -> bool {
        let mut cursor = self.tree.walk();
        let skip = self.has_error();
        // The deadline is read every 256 nodes: cheap, still prompt.
        let mut ticks = 0u32;
        'walk: loop {
            let node = cursor.node();
            ticks = ticks.wrapping_add(1);
            if ticks.is_multiple_of(256) && budget::expired() {
                return false;
            }
            let bad = skip && (node.is_error() || node.is_missing());
            if !bad {
                if visit(node).is_break() {
                    return true;
                }
                if cursor.goto_first_child() {
                    continue;
                }
            }
            loop {
                if cursor.goto_next_sibling() {
                    continue 'walk;
                }
                if !cursor.goto_parent() {
                    break 'walk;
                }
            }
        }
        true
    }
}

/// The one `parse_error` warning per file (Req 17.7). `None` when the path is
/// not a valid relative path, which the Walker never produces.
pub fn parse_error_warning(path: &str) -> Option<Warning> {
    let rel = RelPath::parse(path).ok()?;
    Some(
        Warning::new(
            "parse_error",
            format!("syntax errors in {path}; the parts that parsed were analyzed"),
        )
        .with_file(rel),
    )
}

/// Warning `budget_exceeded` naming the file and the budget (Req 18.7).
pub fn budget_warning(path: &str, budget: std::time::Duration) -> Option<Warning> {
    let rel = RelPath::parse(path).ok()?;
    Some(
        Warning::new(
            "budget_exceeded",
            format!(
                "time budget of {:.1}s exceeded for {path}; findings so far are kept",
                budget.as_secs_f64()
            ),
        )
        .with_file(rel),
    )
}
