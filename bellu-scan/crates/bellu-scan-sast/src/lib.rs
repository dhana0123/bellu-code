//! `bellu-scan-sast`: Static analysis pattern matcher and taint engine for bellu-scan.
//!
//! Task 13.2 provides the parsing layer: language selection (Req 17.2, 17.3),
//! one tree-sitter parse per file with syntax-error tolerance (Req 17.7), a
//! cooperative time budget (Req 18.6, 18.7) and the [`LangAdapter`] trait that
//! maps grammar node kinds to a small common vocabulary.
//! Task 13.3 adds the pattern matcher (`matcher`, `algebra`, `prefilter`,
//! `cond`) and the [`SastEngine`] skeleton.
//! Task 13.4 adds intra-file taint (`taint`): sources, sanitizers, sinks,
//! propagators, function summaries, caps and the time budget.
//! Study note: `~/scanner-ref/notes/sast.md` (findings 6, 8).

mod adapter;
mod algebra;
mod budget;
mod callgraph;
mod cond;
mod cross;
mod engine;
mod lang;
mod matcher;
mod parse;
mod prefilter;
mod scc;
mod taint;

pub use adapter::{AliasTable, Call, LangAdapter, adapter_for};
pub use algebra::{Bindings, Match};
pub use budget::{DeadlineGuard, expired, remaining, set_deadline};
pub use cond::{CmpOp, MetaCond, parse_number};
#[doc(hidden)]
pub use engine::test_hooks;
pub use engine::{
    ExampleError, FixEditText, RuleMatch, SastEngine, render_fix, rule_languages, run_example,
};
pub use lang::Language;
pub use matcher::{FileCtx, PatternRule};
pub use parse::{ParseError, ParsedFile, budget_warning, parse, parse_error_warning};
pub use prefilter::{Prefilter, Required};
pub use taint::{TaintHit, TaintOutcome, TaintRule};
