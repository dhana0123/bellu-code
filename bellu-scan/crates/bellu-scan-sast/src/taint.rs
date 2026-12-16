//! Intra-file taint analysis (task 13.4; Req 18.1-18.8).
//!
//! One pass walks every function body (and the top level) in source order
//! over the tree-sitter nodes. State per function is a map from variable
//! path to a bounded set of traces (origin, propagation lines). Assignment
//! copies the right side (so a clean reassignment kills taint), branches
//! join by union, loops run once and join with the state before the loop, a
//! sanitizer call result is clean, an unknown call returns the union of its
//! arguments and receiver, and nested functions start with their own state.
//!
//! Function summaries (`params_to_return`, `params_to_sink`, and a source
//! returned from the body) are keyed by `(name, arity)`. They are rebuilt in
//! rounds: round 1 uses none, round N uses the summaries of round N-1, and
//! the loop stops at a fixpoint or after `depth + 1` rounds, so a call chain
//! of `depth` functions resolves (Req 18.6). Callee order in the file does
//! not matter.
//!
//! Caps (design): 50 tracked variables per function, 10 traces per
//! variable. Hitting one drops the lowest-priority entries and sets
//! [`TaintOutcome::capped`]. The thread-local deadline is polled while
//! walking; on expiry the hits found so far are kept.
use std::cell::Cell;
use std::collections::{BTreeMap, BTreeSet, HashMap, HashSet};

use bellu_scan_rules::{FlowEnd, TaintMatcher, TaintSpec};
use serde::{Deserialize, Serialize};
use tree_sitter::Node;

use crate::adapter::Call;
use crate::budget;
use crate::cross::Cross;
use crate::lang::Language;
use crate::matcher::{
    FileCtx, Name, PatternRule, function_body, method_name, param_names, path_of,
};
use crate::prefilter::Required;

const MAX_VARS: usize = 50;
const MAX_PARAM_VARS: usize = 200;
const MAX_ORIGINS: usize = 10;
const MAX_STEPS: usize = 40;

// ---- compiled rule ----

enum Kind {
    Call(Name),
    Method(Name),
    Attribute(Name),
    Param(Name),
    Pattern(PatternRule),
}

struct Tm {
    kind: Kind,
    arg: Option<usize>,
}

impl Tm {
    fn compile(m: &TaintMatcher) -> Result<Tm, String> {
        let kind = if let Some(n) = &m.call {
            Kind::Call(Name::new(n)?)
        } else if let Some(n) = &m.method {
            Kind::Method(Name::new(n)?)
        } else if let Some(n) = &m.attribute {
            Kind::Attribute(Name::new(n)?)
        } else if let Some(n) = &m.param {
            Kind::Param(Name::new(n)?)
        } else if let Some(p) = &m.pattern {
            Kind::Pattern(PatternRule::compile(p)?)
        } else {
            return Err("taint matcher without a kind".into());
        };
        Ok(Tm {
            kind,
            arg: m.arg.map(|a| a as usize),
        })
    }

    fn required(&self) -> Required {
        match &self.kind {
            Kind::Call(n) | Kind::Method(n) | Kind::Attribute(n) => n.required(),
            Kind::Param(_) => Required::Always,
            Kind::Pattern(p) => p.required().clone(),
        }
    }
}

struct Prop {
    call: Option<Name>,
    method: Option<Name>,
    from: FlowEnd,
    to: FlowEnd,
}

/// A compiled `taint:` section.
pub struct TaintRule {
    sources: Vec<Tm>,
    sinks: Vec<Tm>,
    sanitizers: Vec<Tm>,
    props: Vec<Prop>,
    required: Required,
    needs_exprs: bool,
}

impl TaintRule {
    pub fn compile(spec: &TaintSpec) -> Result<TaintRule, String> {
        let list = |v: &[TaintMatcher]| v.iter().map(Tm::compile).collect::<Result<Vec<_>, _>>();
        let sources = list(&spec.sources)?;
        let sinks = list(&spec.sinks)?;
        let sanitizers = list(&spec.sanitizers)?;
        let mut props = Vec::new();
        for p in &spec.propagators {
            props.push(Prop {
                call: p.call.as_ref().map(Name::new).transpose()?,
                method: p.method.as_ref().map(Name::new).transpose()?,
                from: p.from,
                to: p.to,
            });
        }
        // A file that cannot name any sink cannot give a finding.
        let required = Required::or(sinks.iter().map(Tm::required).collect());
        let needs_exprs = sources
            .iter()
            .chain(&sinks)
            .chain(&sanitizers)
            .any(|t| matches!(&t.kind, Kind::Pattern(p) if p.needs_exprs()));
        Ok(TaintRule {
            sources,
            sinks,
            sanitizers,
            props,
            required,
            needs_exprs,
        })
    }

    pub fn required(&self) -> &Required {
        &self.required
    }

    pub fn needs_exprs(&self) -> bool {
        self.needs_exprs
    }

    /// Analyzes one file. `depth` is the call depth (Req 18.6).
    pub fn analyze<'a>(&self, ctx: &FileCtx<'a>, root: Node<'a>, depth: u32) -> TaintOutcome {
        self.analyze_cross(ctx, root, depth, None).0
    }

    /// [`TaintRule::analyze`] that may also call functions of other files,
    /// through the summaries in `cross`. Returns the file's own summaries
    /// (locations are [`LOCAL`]) so the caller can export them.
    pub(crate) fn analyze_cross<'a>(
        &self,
        ctx: &FileCtx<'a>,
        root: Node<'a>,
        depth: u32,
        cross: Option<&Cross<'_>>,
    ) -> (TaintOutcome, Sums) {
        let mut an = Analyzer::new(self, ctx);
        an.cross = cross;
        let funcs = an.functions();
        let rounds = depth.max(1) + 1;
        let mut earlier: HashMap<(u32, usize, usize), Hit> = HashMap::new();
        for _ in 0..rounds {
            // Findings come from the last pass only: earlier passes assumed
            // the worst for callees that had no summary yet.
            earlier = std::mem::take(&mut an.hits);
            an.next = Sums::new();
            for f in &funcs {
                if an.timed_out || budget::expired() {
                    an.timed_out = true;
                    break;
                }
                an.analyze_fn(f);
            }
            if !an.timed_out {
                an.analyze_top(root);
            }
            if an.timed_out || an.next == an.sums {
                break;
            }
            an.sums = std::mem::take(&mut an.next);
        }
        if an.timed_out {
            // Keep the findings found so far (Req 18.7).
            for (k, h) in earlier {
                an.hits.entry(k).or_insert(h);
            }
        }
        let mut hits: Vec<TaintHit> = an.hits.into_values().map(Hit::into_taint_hit).collect();
        hits.sort_by_key(|h| (h.sink_file, h.start, h.end));
        let sums = if an.timed_out {
            Sums::new()
        } else {
            std::mem::take(&mut an.sums)
        };
        (
            TaintOutcome {
                hits,
                capped: an.cap.get(),
                timed_out: an.timed_out,
            },
            sums,
        )
    }

    /// Analyzes only the Call_Graph nodes `fns` of one file, once each, with
    /// callee summaries read through `lookup` (sast-summaries-once, Req 3.3,
    /// 3.5). `None` in `fns` is the file's top level. There is no round
    /// loop: the caller runs callees first, or repeats the call inside a
    /// cycle.
    ///
    /// A node owns every function node of its key (functions sharing a key
    /// share a summary) and the anonymous functions nested in them; the top
    /// level owns the code outside named functions and the anonymous
    /// functions there. This is the split `callgraph::outline` makes.
    ///
    /// The height of a summary is 1 when it used no callee summary, else 1 +
    /// the tallest callee summary used. A callee summary taller than
    /// `depth.max(1)` is treated as missing, so a same-file chain resolves
    /// to the same depth as [`TaintRule::analyze_cross`].
    ///
    /// Returned summaries are in the file's own terms ([`LOCAL`]); stamp them
    /// before exporting. On a timeout the summaries of the node being
    /// analyzed and of the nodes not reached are dropped; hits found so far
    /// are kept.
    pub(crate) fn analyze_functions<'a>(
        &self,
        ctx: &FileCtx<'a>,
        root: Node<'a>,
        fns: &[Option<SumKey>],
        lookup: &dyn SummaryLookup,
        depth: u32,
    ) -> FnsOutcome {
        let mut an = Analyzer::new(self, ctx);
        an.lookup = Some(lookup);
        an.bound = depth.max(1);
        let want: HashSet<&Option<SumKey>> = fns.iter().collect();
        let funcs = an.functions();
        let units = owners(&funcs);
        let mut out: BTreeMap<Option<SumKey>, FnResult> = BTreeMap::new();
        let mut dropped: HashSet<SumKey> = HashSet::new();
        // Source order, the top level last, as `analyze_cross` walks them.
        let mut jobs: Vec<(usize, &Option<SumKey>, Option<&Func<'a>>)> = funcs
            .iter()
            .enumerate()
            .filter(|(i, _)| want.contains(&units[*i]))
            .map(|(i, f)| (i, &units[i], Some(f)))
            .collect();
        if want.contains(&None) {
            jobs.push((funcs.len(), &None, None));
        }
        for (pos, unit, f) in jobs {
            let r = out.entry(unit.clone()).or_insert_with(|| FnResult {
                key: unit.clone(),
                summary: None,
                height: 1,
                hits: Vec::new(),
            });
            if an.timed_out || budget::expired() {
                an.timed_out = true;
                dropped.extend(unit.clone());
                continue;
            }
            an.used = 0;
            match f {
                Some(f) => an.analyze_fn(f),
                None => an.analyze_top(root),
            }
            r.hits
                .extend(an.hits.drain().map(|(_, h)| (pos, h.into_taint_hit())));
            if an.timed_out {
                dropped.extend(unit.clone());
            } else if f.is_none_or(|f| f.key.is_some()) {
                // Anonymous functions add nothing to a summary.
                r.height = r.height.max(an.used.saturating_add(1));
            }
        }
        let mut fns: Vec<FnResult> = out.into_values().collect();
        for r in &mut fns {
            r.hits
                .sort_by_key(|(o, h)| (*o, h.sink_file, h.start, h.end));
            if let Some(k) = &r.key
                && !dropped.contains(k)
            {
                r.summary = an.next.remove(k);
            }
        }
        FnsOutcome {
            fns,
            capped: an.cap.get(),
            timed_out: an.timed_out,
        }
    }
}

/// Finished callee summaries for [`TaintRule::analyze_functions`], each
/// with its height. Cross-file summaries are stamped with their file
/// ([`stamp`]); same-file ones are not.
pub(crate) trait SummaryLookup {
    /// The same-file summary of `key`. `None` lets the call fall back to
    /// cross-file targets, as a key missing from `sums` does in
    /// [`TaintRule::analyze_cross`]; give every finished same-file function,
    /// empty summaries included.
    fn local(&self, key: &SumKey) -> Option<(&Summary, u32)>;
    /// The `(file, function name)` pairs a call can reach in other files
    /// ([`crate::cross::Linker::targets`] for the analyzed file).
    fn targets(&self, raw: Option<&str>, path: &str) -> Vec<(usize, String)>;
    /// The summary of function `key` of file `file`.
    fn external(&self, file: usize, key: &SumKey) -> Option<(&Summary, u32)>;
}

/// One analyzed node of [`TaintRule::analyze_functions`].
#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct FnResult {
    /// `None`: the top level.
    pub key: Option<SumKey>,
    /// `None` for the top level, or when the deadline passed.
    pub summary: Option<Summary>,
    pub height: u32,
    /// Hits with the position of the function node that found them in the
    /// file's function order (the top level comes last), for [`fold_hits`].
    pub hits: Vec<(usize, TaintHit)>,
}

/// Result of [`TaintRule::analyze_functions`], nodes ordered by key, the
/// top level first.
#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct FnsOutcome {
    pub fns: Vec<FnResult>,
    pub capped: bool,
    pub timed_out: bool,
}

/// Folds the positioned hits of one file into one hit per sink, the way
/// [`TaintRule::analyze_cross`] keeps them: shortest path, then earliest
/// source line, then the function analyzed first. Ordered like its hits.
pub(crate) fn fold_hits<'h>(
    hits: impl IntoIterator<Item = &'h (usize, TaintHit)>,
) -> Vec<TaintHit> {
    let mut best: BTreeMap<(Option<usize>, usize, usize), (usize, &TaintHit)> = BTreeMap::new();
    for (pos, h) in hits {
        let rank = |p: usize, h: &TaintHit| (h.steps.len(), h.source_line, p);
        best.entry((h.sink_file, h.start, h.end))
            .and_modify(|e| {
                if rank(*pos, h) < rank(e.0, e.1) {
                    *e = (*pos, h);
                }
            })
            .or_insert((*pos, h));
    }
    best.into_values().map(|(_, h)| h.clone()).collect()
}

/// The node each function belongs to: its own key, or for an anonymous
/// function the key of the innermost named function around it (`None`: the
/// top level).
fn owners(funcs: &[Func]) -> Vec<Option<SumKey>> {
    let keys: HashMap<usize, &SumKey> = funcs
        .iter()
        .filter_map(|f| Some((f.node.id(), f.key.as_ref()?)))
        .collect();
    funcs
        .iter()
        .map(|f| {
            if f.key.is_some() {
                return f.key.clone();
            }
            let mut cur = f.node.parent();
            while let Some(p) = cur {
                if let Some(k) = keys.get(&p.id()) {
                    return Some((*k).clone());
                }
                cur = p.parent();
            }
            None
        })
        .collect()
}

/// One finding: a tainted value reaches a sink.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct TaintHit {
    pub start: usize,
    pub end: usize,
    pub sink_line: u32,
    pub sink_end_line: u32,
    pub source_line: u32,
    /// File of the sink when it is not the analyzed file (cross-file flow).
    pub sink_file: Option<usize>,
    /// File of the source when it is not the analyzed file.
    pub source_file: Option<usize>,
    /// Lines of the propagation steps, in order. They belong to the
    /// analyzed file.
    pub steps: Vec<u32>,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct TaintOutcome {
    pub hits: Vec<TaintHit>,
    /// A tracking cap was hit (warning `taint_cap`).
    pub capped: bool,
    /// The deadline passed (warning `budget_exceeded`).
    pub timed_out: bool,
}

// ---- traces and summaries ----

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
enum Origin {
    Source(u32),
    Param(usize),
}

/// Marks a location or origin that belongs to the file being analyzed.
/// Summaries imported from another file carry that file's index instead.
pub(crate) const LOCAL: u32 = u32::MAX;

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
struct Trace {
    origin: Origin,
    steps: Vec<u32>,
    /// File of a `Source` origin ([`LOCAL`] or an index into the Linker).
    src_file: u32,
}

impl Trace {
    fn source_line(&self) -> u32 {
        match self.origin {
            Origin::Source(l) => l,
            Origin::Param(_) => 0,
        }
    }

    /// Shortest path first, then earliest source line.
    fn key(&self) -> (usize, u32) {
        (self.steps.len(), self.source_line())
    }

    fn with_step(&self, line: u32) -> Trace {
        let mut t = self.clone();
        let last = t.steps.last().copied().or(match t.origin {
            Origin::Source(l) => Some(l),
            Origin::Param(_) => None,
        });
        if last != Some(line) && t.steps.len() < MAX_STEPS {
            t.steps.push(line);
        }
        t
    }
}

type Taints = Vec<Trace>;

fn stepped(t: &[Trace], line: u32) -> Taints {
    t.iter().map(|x| x.with_step(line)).collect()
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
struct SinkLoc {
    start: usize,
    end: usize,
    line: u32,
    end_line: u32,
    /// [`LOCAL`] or the index of the file that holds the sink.
    file: u32,
}

#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
pub(crate) struct Summary {
    params: Vec<String>,
    to_return: BTreeSet<usize>,
    to_sink: BTreeSet<(usize, SinkLoc)>,
    source_return: Taints,
}

impl Summary {
    /// The summary with every file index that is not [`LOCAL`] replaced by
    /// `f(index)`; `None` when `f` has no replacement for one of them. The
    /// File_Cache uses it to store file references by path rather than by
    /// position in the current file set.
    pub(crate) fn map_files(&self, f: &mut impl FnMut(u32) -> Option<u32>) -> Option<Summary> {
        let mut s = self.clone();
        let mut map = |i: u32| if i == LOCAL { Some(i) } else { f(i) };
        s.to_sink = self
            .to_sink
            .iter()
            .map(|(p, l)| {
                Some((
                    *p,
                    SinkLoc {
                        file: map(l.file)?,
                        ..*l
                    },
                ))
            })
            .collect::<Option<_>>()?;
        for t in &mut s.source_return {
            t.src_file = map(t.src_file)?;
        }
        Some(s)
    }

    /// True when the summary says anything about a call.
    fn has_flow(&self) -> bool {
        !self.to_return.is_empty() || !self.to_sink.is_empty() || !self.source_return.is_empty()
    }
}

/// Key of a function summary: name and arity.
pub(crate) type SumKey = (String, usize);
pub(crate) type Sums = HashMap<SumKey, Summary>;

/// `sums` as a list ordered by key (JSON maps need string keys).
pub(crate) fn sums_to_list(sums: &Sums) -> Vec<(SumKey, Summary)> {
    let mut v: Vec<_> = sums.iter().map(|(k, s)| (k.clone(), s.clone())).collect();
    v.sort_by(|a, b| a.0.cmp(&b.0));
    v
}

struct Hit {
    sink: SinkLoc,
    trace: Trace,
}

impl Hit {
    fn into_taint_hit(self) -> TaintHit {
        TaintHit {
            start: self.sink.start,
            end: self.sink.end,
            sink_line: self.sink.line,
            sink_end_line: self.sink.end_line,
            source_line: self.trace.source_line(),
            sink_file: (self.sink.file != LOCAL).then_some(self.sink.file as usize),
            source_file: (self.trace.src_file != LOCAL).then_some(self.trace.src_file as usize),
            steps: self.trace.steps,
        }
    }
}

#[derive(Clone, Default)]
struct State {
    vars: BTreeMap<String, Taints>,
}

struct Func<'a> {
    node: Node<'a>,
    key: Option<(String, usize)>,
    params: Vec<String>,
}

/// A matcher with the spans of its pattern, when it has one.
struct Item<'r> {
    tm: &'r Tm,
    spans: Option<HashSet<(usize, usize)>>,
}

impl<'r> Item<'r> {
    fn new(tm: &'r Tm, ctx: &FileCtx) -> Item<'r> {
        let spans = match &tm.kind {
            Kind::Pattern(p) => Some(p.find(ctx).iter().map(|m| (m.start, m.end)).collect()),
            _ => None,
        };
        Item { tm, spans }
    }

    fn span_hit(&self, n: Node) -> bool {
        self.spans
            .as_ref()
            .is_some_and(|s| s.contains(&(n.start_byte(), n.end_byte())))
    }

    fn call_hit(&self, ctx: &FileCtx, c: &Call) -> bool {
        match &self.tm.kind {
            Kind::Call(n) => c
                .path
                .as_deref()
                .is_some_and(|p| !n.matches_any(&ctx.candidates(p)).is_empty()),
            Kind::Method(n) => method_name(c, ctx.src).is_some_and(|m| n.matches(m).is_some()),
            Kind::Pattern(_) => self.span_hit(c.node),
            Kind::Attribute(_) | Kind::Param(_) => false,
        }
    }

    /// Attribute or pattern match on a non-call node.
    fn node_hit(&self, ctx: &FileCtx, n: Node) -> bool {
        match &self.tm.kind {
            Kind::Attribute(name) => {
                // A member chain through a call (`a.b().c`) has no path; its
                // source text stands in for it.
                let p = path_of(n, ctx.src)
                    .or_else(|| member_object(n).is_some().then(|| ctx.text(n).to_owned()));
                p.is_some_and(|p| !name.matches_any(&ctx.candidates(&p)).is_empty())
            }
            Kind::Pattern(_) => self.span_hit(n),
            _ => false,
        }
    }
}

// ---- analyzer ----

struct Analyzer<'r, 'a> {
    rule: &'r TaintRule,
    ctx: &'r FileCtx<'a>,
    sources: Vec<Item<'r>>,
    sinks: Vec<Item<'r>>,
    sanitizers: Vec<Item<'r>>,
    sums: Sums,
    next: Sums,
    hits: HashMap<(u32, usize, usize), Hit>,
    cur: Summary,
    ret: Taints,
    cap: Cell<bool>,
    timed_out: bool,
    tick: u32,
    cross: Option<&'r Cross<'r>>,
    /// Finished callee summaries ([`TaintRule::analyze_functions`]). When
    /// set, `sums` and `cross` are not read.
    lookup: Option<&'r dyn SummaryLookup>,
    /// Highest callee height that may be used; a taller one is an unknown
    /// call.
    bound: u32,
    /// Highest callee height used by the function being analyzed.
    used: u32,
}

const FOR_KINDS: &[&str] = &[
    "for_statement",
    "while_statement",
    "do_statement",
    "for_in_statement",
    "enhanced_for_statement",
    "foreach_statement",
    "for",
    "while",
    "until",
    "for_expression",
    "while_expression",
    "loop_expression",
    "for_range_loop",
    "do_while_statement",
];
const BRANCH_KINDS: &[&str] = &[
    "case_clause",
    "switch_case",
    "switch_default",
    "expression_case",
    "default_case",
    "type_case",
    "communication_case",
    "switch_block_statement_group",
    "switch_rule",
    "except_clause",
    "except_group_clause",
    "catch_clause",
    "case_statement",
    "default_statement",
    "switch_section",
    "when",
    "rescue",
    "catch_block",
];
const COMPREHENSIONS: &[&str] = &[
    "list_comprehension",
    "set_comprehension",
    "dictionary_comprehension",
    "generator_expression",
];
const MEMBER_OBJECT: &[(&str, &str)] = &[
    ("member_expression", "object"),
    ("attribute", "object"),
    ("selector_expression", "operand"),
    ("field_access", "object"),
    ("member_access_expression", "object"),
];
const SUBSCRIPT_BASE: &[(&str, &str)] = &[
    ("subscript_expression", "object"),
    ("subscript", "value"),
    ("index_expression", "operand"),
    ("array_access", "array"),
    ("element_access_expression", "expression"),
    ("element_reference", "object"),
    ("indexing_expression", "base"),
];

/// The object of a member access. PHP names it `object`, C# `expression`,
/// Rust `value` and C `argument`; Kotlin names no field, the object is the
/// first child.
fn member_object(n: Node) -> Option<Node> {
    let k = n.kind();
    match k {
        "member_access_expression" => n
            .child_by_field_name("object")
            .or_else(|| n.child_by_field_name("expression")),
        "field_expression" => n
            .child_by_field_name("value")
            .or_else(|| n.child_by_field_name("argument")),
        "navigation_expression" => n.named_child(0),
        _ => {
            let (_, f) = MEMBER_OBJECT.iter().find(|(m, _)| *m == k)?;
            n.child_by_field_name(f)
        }
    }
}
/// Base of a subscript. PHP's `subscript_expression`, Rust's
/// `index_expression` and Kotlin's `indexing_expression` have no field name
/// for it, so their first named child is the base; C calls it `argument`.
pub(crate) fn subscript_base(n: Node) -> Option<Node> {
    let (_, f) = SUBSCRIPT_BASE.iter().find(|(m, _)| *m == n.kind())?;
    n.child_by_field_name(f)
        .or_else(|| n.child_by_field_name("argument"))
        .or_else(|| {
            matches!(
                n.kind(),
                "subscript_expression" | "index_expression" | "indexing_expression"
            )
            .then(|| n.named_child(0))
            .flatten()
        })
}
/// The summary key of function node `f` (`None` when it has no name) and its
/// parameter names. Python's leading `self` or `cls` is not a parameter.
pub(crate) fn fn_key<'a>(ctx: &FileCtx<'a>, f: Node<'a>) -> (Option<SumKey>, Vec<String>) {
    let mut params: Vec<String> = param_names(f)
        .into_iter()
        .map(|p| ctx.text(p).to_owned())
        .collect();
    if ctx.language == Language::Python && params.first().is_some_and(|p| p == "self" || p == "cls")
    {
        params.remove(0);
    }
    let key = function_name(ctx, f).map(|n| (n, params.len()));
    (key, params)
}
/// The same-file function a call with callee `path` names, if any: a bare
/// name, or a member of `self`, `this`, `cls` or `$this` (any receiver in Go).
pub(crate) fn local_callee(language: Language, path: &str) -> Option<String> {
    let Some((first, rest)) = path.split_once('.') else {
        return Some(path.to_owned());
    };
    let own = matches!(first, "self" | "this" | "cls" | "$this") || language == Language::Go;
    (own && !rest.contains('.')).then(|| rest.to_owned())
}
/// The name a function is known by: its own, the declarator of a C function,
/// or the variable or property it is assigned to.
pub(crate) fn function_name<'a>(ctx: &FileCtx<'a>, f: Node<'a>) -> Option<String> {
    if let Some(n) = f.child_by_field_name("name") {
        return Some(ctx.text(n).to_owned());
    }
    if f.kind() == "function_definition" {
        // C and C++: the name sits at the bottom of the declarator chain;
        // `A::m` is known as `m`.
        let mut d = f.child_by_field_name("declarator")?;
        while matches!(
            d.kind(),
            "function_declarator"
                | "pointer_declarator"
                | "reference_declarator"
                | "parenthesized_declarator"
        ) {
            d = d
                .child_by_field_name("declarator")
                .or_else(|| d.named_child(0))?;
        }
        let t = ctx.text(d);
        return Some(t.rsplit("::").next().unwrap_or(t).to_owned());
    }
    let p = f.parent()?;
    let name = match p.kind() {
        "variable_declarator" => p.child_by_field_name("name")?,
        "assignment_expression" => p.child_by_field_name("left")?,
        "pair" | "public_field_definition" | "field_definition" => p
            .child_by_field_name("key")
            .or(p.child_by_field_name("name"))?,
        _ => return None,
    };
    let t = ctx.text(name);
    Some(t.rsplit('.').next().unwrap_or(t).to_owned())
}

fn line_of(n: Node) -> u32 {
    u32::try_from(n.start_position().row + 1).unwrap_or(u32::MAX)
}

fn loc_of(n: Node) -> SinkLoc {
    SinkLoc {
        start: n.start_byte(),
        end: n.end_byte(),
        line: line_of(n),
        end_line: u32::try_from(n.end_position().row + 1).unwrap_or(u32::MAX),
        file: LOCAL,
    }
}

fn children<'a>(n: Node<'a>) -> Vec<Node<'a>> {
    let mut cur = n.walk();
    n.named_children(&mut cur).collect()
}

fn join(mut a: State, b: State, cap: &Cell<bool>) -> State {
    for (k, v) in b.vars {
        match a.vars.get_mut(&k) {
            Some(x) => merge(x, &v, cap),
            None => {
                a.vars.insert(k, v);
            }
        }
    }
    a
}

/// Adds `from` to `into`, dedupes, keeps the 10 best by (steps, line).
fn merge(into: &mut Taints, from: &[Trace], cap: &Cell<bool>) {
    for t in from {
        if !into.contains(t) {
            into.push(t.clone());
        }
    }
    trim(into, cap);
}

fn has_source(t: &[Trace]) -> bool {
    t.iter().any(|x| matches!(x.origin, Origin::Source(_)))
}

/// Sorts by priority and keeps `MAX_ORIGINS` real source traces. Parameter
/// markers (used only to build summaries) have their own limit and do not
/// raise the cap warning.
fn trim(t: &mut Taints, cap: &Cell<bool>) {
    t.sort_by_key(Trace::key);
    let sources = t
        .iter()
        .filter(|x| matches!(x.origin, Origin::Source(_)))
        .count();
    if sources > MAX_ORIGINS {
        cap.set(true);
    }
    let (mut s, mut p) = (0, 0);
    t.retain(|x| {
        let n = if matches!(x.origin, Origin::Source(_)) {
            &mut s
        } else {
            &mut p
        };
        *n += 1;
        *n <= MAX_ORIGINS
    });
}

impl<'r, 'a> Analyzer<'r, 'a> {
    fn new(rule: &'r TaintRule, ctx: &'r FileCtx<'a>) -> Self {
        let items = |v: &'r [Tm]| v.iter().map(|t| Item::new(t, ctx)).collect::<Vec<_>>();
        Analyzer {
            rule,
            ctx,
            sources: items(&rule.sources),
            sinks: items(&rule.sinks),
            sanitizers: items(&rule.sanitizers),
            sums: Sums::new(),
            next: Sums::new(),
            hits: HashMap::new(),
            cur: Summary::default(),
            ret: Vec::new(),
            cap: Cell::new(false),
            timed_out: false,
            tick: 0,
            cross: None,
            lookup: None,
            bound: u32::MAX,
            used: 0,
        }
    }

    fn text(&self, n: Node<'a>) -> &'a str {
        self.ctx.text(n)
    }

    fn fresh(&self, n: Node) -> Taints {
        vec![Trace {
            origin: Origin::Source(line_of(n)),
            steps: Vec::new(),
            src_file: LOCAL,
        }]
    }

    // ---- functions ----

    fn functions(&self) -> Vec<Func<'a>> {
        self.ctx
            .functions
            .iter()
            .map(|&node| {
                let (key, params) = fn_key(self.ctx, node);
                Func { node, key, params }
            })
            .collect()
    }
    fn analyze_fn(&mut self, f: &Func<'a>) {
        self.cur = Summary::default();
        self.ret = Vec::new();
        let mut st = State::default();
        for (i, name) in f.params.iter().enumerate() {
            let mut t = vec![Trace {
                origin: Origin::Param(i),
                steps: Vec::new(),
                src_file: LOCAL,
            }];
            let is_source = self
                .sources
                .iter()
                .any(|s| matches!(&s.tm.kind, Kind::Param(n) if n.matches(name).is_some()));
            if is_source {
                t.extend(self.fresh(f.node));
            }
            st.vars.insert(name.clone(), t);
        }
        if let Some(body) = function_body(f.node) {
            let t = self.visit(body, &mut st);
            // A Rust block yields its last expression; any other block
            // returns only through `return`.
            let tail = self.ctx.language == Language::Rust && body.kind() == "block";
            if tail
                || !matches!(
                    body.kind(),
                    "block" | "statement_block" | "constructor_body" | "compound_statement"
                )
            {
                self.ret.extend(t);
            }
        }
        if self.timed_out {
            return;
        }
        let ret = std::mem::take(&mut self.ret);
        let mut sum = std::mem::take(&mut self.cur);
        for t in ret {
            match t.origin {
                Origin::Param(i) => {
                    sum.to_return.insert(i);
                }
                Origin::Source(_) => merge(&mut sum.source_return, &[t], &self.cap),
            }
        }
        if let Some(key) = &f.key {
            sum.params = f.params.clone();
            let e = self.next.entry(key.clone()).or_default();
            e.params = sum.params;
            e.to_return.extend(sum.to_return);
            e.to_sink.extend(sum.to_sink);
            let src = sum.source_return;
            merge(&mut e.source_return, &src, &self.cap);
        }
    }

    fn analyze_top(&mut self, root: Node<'a>) {
        self.cur = Summary::default();
        self.ret = Vec::new();
        let mut st = State::default();
        self.visit(root, &mut st);
    }

    // ---- state ----

    fn set_var(&self, st: &mut State, key: String, mut t: Taints) {
        if t.is_empty() {
            let prefix = format!("{key}.");
            st.vars.retain(|k, _| *k != key && !k.starts_with(&prefix));
            if key.contains('.') {
                // An explicit clean entry: a read of `a.b` must not fall back
                // to the state of `a`.
                st.vars.insert(key, Vec::new());
            }
            return;
        }
        trim(&mut t, &self.cap);
        if !st.vars.contains_key(&key) {
            let src = has_source(&t);
            let tracked = st.vars.values().filter(|v| has_source(v) == src).count();
            let limit = if src { MAX_VARS } else { MAX_PARAM_VARS };
            if tracked >= limit {
                let worst = st
                    .vars
                    .iter()
                    .filter(|(_, v)| has_source(v) == src)
                    .max_by_key(|(k, v)| (v.first().map(Trace::key), (*k).clone()))
                    .map(|(k, _)| k.clone());
                if let Some(w) = worst {
                    st.vars.remove(&w);
                }
                // Dropping a variable that carries no real source loses
                // only summary precision, so it is not reported.
                if src {
                    self.cap.set(true);
                }
            }
        }
        st.vars.insert(key, t);
    }

    fn union_var(&self, st: &mut State, key: String, t: &[Trace]) {
        if t.is_empty() {
            return;
        }
        let mut cur = st.vars.get(&key).cloned().unwrap_or_default();
        merge(&mut cur, t, &self.cap);
        self.set_var(st, key, cur);
    }

    fn lookup(&self, n: Node<'a>, st: &State) -> Taints {
        path_of(n, self.ctx.src)
            .and_then(|p| st.vars.get(&p).cloned())
            .unwrap_or_default()
    }

    /// Names a target node stands for: identifiers and member paths.
    fn collect_targets(n: Node<'a>, out: &mut Vec<Node<'a>>) {
        match n.kind() {
            "identifier"
            | "simple_identifier"
            | "shorthand_property_identifier_pattern"
            | "shorthand_property_identifier"
            | "field_identifier"
            | "variable_name"
            | "instance_variable" => out.push(n),
            _ if member_object(n).is_some() || subscript_base(n).is_some() => {
                out.push(n);
            }
            "pair_pattern" => {
                if let Some(v) = n.child_by_field_name("value") {
                    Self::collect_targets(v, out);
                }
            }
            "type_identifier" | "type_annotation" | "type" | "user_type" | "primitive_type" => {}
            _ => {
                for c in children(n) {
                    Self::collect_targets(c, out);
                }
            }
        }
    }

    /// Variable path of a target: a plain name (including destructuring
    /// shorthand) or a member chain.
    fn target_key(&self, n: Node<'a>) -> Option<String> {
        match n.kind() {
            "shorthand_property_identifier_pattern" | "shorthand_property_identifier" => {
                Some(self.text(n).to_owned())
            }
            _ => path_of(n, self.ctx.src),
        }
    }

    fn bind(&self, target: Node<'a>, t: &[Trace], line: u32, st: &mut State, kill: bool) {
        let k = target.kind();
        if matches!(
            k,
            "unary_expression"
                | "parenthesized_expression"
                | "pointer_expression"
                | "reference_expression"
        ) {
            // `&x` and `(x)` stand for `x`.
            if let Some(inner) = target.named_child(0) {
                self.bind(inner, t, line, st, kill);
            }
            return;
        }
        if SUBSCRIPT_BASE.iter().any(|(m, _)| *m == k) {
            if let Some(base) = subscript_base(target) {
                self.bind(base, &stepped(t, line), line, st, false);
            }
            return;
        }
        let Some(key) = self.target_key(target) else {
            return;
        };
        if let Some(obj) = member_object(target) {
            // `a.b = taint` also taints `a`.
            if let Some(ok) = path_of(obj, self.ctx.src)
                && !t.is_empty()
            {
                self.union_var(st, ok, &stepped(t, line));
            }
        }
        if kill || !t.is_empty() {
            let v = stepped(t, line);
            if kill {
                self.set_var(st, key, v);
            } else {
                self.union_var(st, key, &v);
            }
        }
    }

    // ---- hits ----

    fn record(&mut self, loc: SinkLoc, taints: &[Trace]) {
        for t in taints {
            match t.origin {
                Origin::Param(i) => {
                    self.cur.to_sink.insert((i, loc));
                }
                Origin::Source(_) => {
                    let better = self
                        .hits
                        .get(&(loc.file, loc.start, loc.end))
                        .is_none_or(|h| t.key() < h.trace.key());
                    if better {
                        self.hits.insert(
                            (loc.file, loc.start, loc.end),
                            Hit {
                                sink: loc,
                                trace: t.clone(),
                            },
                        );
                    }
                }
            }
        }
    }

    // ---- visiting ----

    fn visit_children(&mut self, n: Node<'a>, st: &mut State) -> Taints {
        let mut out = Vec::new();
        for c in children(n) {
            let t = self.visit(c, st);
            merge(&mut out, &t, &self.cap);
        }
        out
    }

    fn visit(&mut self, n: Node<'a>, st: &mut State) -> Taints {
        if self.timed_out {
            return Vec::new();
        }
        self.tick = self.tick.wrapping_add(1);
        if self.tick.is_multiple_of(128) && budget::expired() {
            self.timed_out = true;
            return Vec::new();
        }
        if n.kind() == "ERROR" || n.is_missing() || n.is_extra() {
            return Vec::new();
        }
        let adapter = self.ctx.adapter;
        if adapter.function_scope(n) {
            return Vec::new();
        }
        if let Some(c) = adapter.call_parts(n, self.ctx.src) {
            let t = self.visit_call(n, c, st);
            // C++ `Type name(args);` is a call that also declares `name`.
            if n.kind() == "declaration"
                && let Some(d) = n.child_by_field_name("declarator")
            {
                let name = d.child_by_field_name("declarator").unwrap_or(d);
                let mut targets = Vec::new();
                Self::collect_targets(name, &mut targets);
                for tg in targets {
                    self.bind(tg, &t, line_of(n), st, true);
                }
            }
            return t;
        }
        if let Some((l, r)) = adapter.assignment(n) {
            return self.visit_assign(n, l, r, st);
        }
        let kind = n.kind();
        if (kind == "augmented_assignment" || kind == "augmented_assignment_expression")
            && let (Some(l), Some(r)) = (
                n.child_by_field_name("left"),
                n.child_by_field_name("right"),
            )
        {
            return self.visit_assign(n, l, r, st);
        }
        // Sanitizer, source and pattern sink on a non-call node.
        let ctx = self.ctx;
        let is_src = self.sources.iter().any(|s| s.node_hit(ctx, n));
        let is_sink = self.sinks.iter().any(|s| s.span_hit(n));
        if !is_src && !is_sink && self.sanitizers.iter().any(|s| s.node_hit(ctx, n)) {
            self.visit_children(n, st);
            return Vec::new();
        }
        if is_src {
            return self.fresh(n);
        }
        if is_sink {
            let t = self.visit_plain(n, st);
            if !t.is_empty() {
                self.record(loc_of(n), &t);
            }
            return t;
        }
        self.visit_plain(n, st)
    }

    fn visit_plain(&mut self, n: Node<'a>, st: &mut State) -> Taints {
        let kind = n.kind();
        match kind {
            "identifier"
            | "simple_identifier"
            | "shorthand_property_identifier"
            | "variable_name"
            | "instance_variable" => {
                return st.vars.get(self.text(n)).cloned().unwrap_or_default();
            }
            // `Type name(a);` reads `a` as an unnamed parameter type.
            "type_identifier"
                if self.ctx.language == Language::Cpp
                    && n.parent()
                        .is_some_and(|p| p.kind() == "parameter_declaration") =>
            {
                return st.vars.get(self.text(n)).cloned().unwrap_or_default();
            }
            "return_statement" | "return_expression" => {
                let t = self.visit_children(n, st);
                let ret = stepped(&t, line_of(n));
                merge(&mut self.ret, &ret, &self.cap);
                return t;
            }
            "if_statement" | "if" | "unless" | "if_expression" => return self.visit_if(n, st),
            // Rust: the value of a block is its last expression.
            "block" if self.ctx.language == Language::Rust => {
                let mut last = Vec::new();
                for c in children(n) {
                    let t = self.visit(c, st);
                    last = if matches!(
                        c.kind(),
                        "expression_statement"
                            | "let_declaration"
                            | "empty_statement"
                            | "line_comment"
                            | "block_comment"
                    ) {
                        Vec::new()
                    } else {
                        t
                    };
                }
                return last;
            }
            // An arm runs on some paths only; its value is the arm's value.
            "match_arm" | "when_entry" => {
                let pre = st.clone();
                let t = self.visit_children(n, st);
                let after = std::mem::take(st);
                *st = join(pre, after, &self.cap);
                return t;
            }
            // `if let pat = value`: the pattern takes the taint of the value.
            "let_condition" => {
                if let (Some(p), Some(v)) = (
                    n.child_by_field_name("pattern"),
                    n.child_by_field_name("value"),
                ) {
                    let t = self.visit(v, st);
                    let mut targets = Vec::new();
                    Self::collect_targets(p, &mut targets);
                    for tg in targets {
                        self.bind(tg, &t, line_of(n), st, true);
                    }
                    return t;
                }
            }
            // Kotlin `"$name"` is not always parsed as a template, Rust
            // `"{name}"` is a captured variable of the macro.
            "string_literal" | "multiline_string_literal"
                if self.ctx.language == Language::Kotlin
                    || (self.ctx.language == Language::Rust
                        && n.parent().is_some_and(|p| p.kind() == "token_tree")) =>
            {
                let mut out = self.visit_children(n, st);
                let refs = self.inline_refs(n);
                for name in refs {
                    if let Some(t) = st.vars.get(&name) {
                        merge(&mut out, t, &self.cap);
                    }
                }
                return out;
            }
            "for_in_clause" | "range_clause" => {
                self.bind_loop_header(n, st);
                return Vec::new();
            }
            "as_pattern" => {
                let kids = children(n);
                let t = kids.first().map(|c| self.visit(*c, st)).unwrap_or_default();
                if let Some(a) = n.child_by_field_name("alias") {
                    let mut targets = Vec::new();
                    Self::collect_targets(a, &mut targets);
                    for tg in targets {
                        self.bind(tg, &t, line_of(n), st, true);
                    }
                }
                return t;
            }
            _ => {}
        }
        if let Some(obj) = member_object(n) {
            if let Some(p) = path_of(n, self.ctx.src)
                && let Some(t) = st.vars.get(&p)
            {
                return t.clone();
            }
            return match Some(obj) {
                Some(o) => self.visit(o, st),
                None => Vec::new(),
            };
        }
        if kind == "scoped_identifier" {
            return Vec::new();
        }
        if COMPREHENSIONS.contains(&kind) {
            let kids = children(n);
            for c in kids.iter().filter(|c| c.kind() == "for_in_clause") {
                self.visit(*c, st);
            }
            let mut out = Vec::new();
            for c in kids.iter().filter(|c| c.kind() != "for_in_clause") {
                let t = self.visit(*c, st);
                merge(&mut out, &t, &self.cap);
            }
            return out;
        }
        if FOR_KINDS.contains(&kind) {
            let pre = st.clone();
            self.bind_loop_header(n, st);
            let skip: Vec<Node<'a>> = ["left", "right", "name", "value"]
                .iter()
                .filter_map(|f| n.child_by_field_name(f))
                .collect();
            for c in children(n) {
                if !skip.contains(&c) {
                    self.visit(c, st);
                }
            }
            let after = std::mem::take(st);
            *st = join(pre, after, &self.cap);
            return Vec::new();
        }
        if BRANCH_KINDS.contains(&kind) {
            let pre = st.clone();
            self.visit_children(n, st);
            let after = std::mem::take(st);
            *st = join(pre, after, &self.cap);
            return Vec::new();
        }
        self.visit_children(n, st)
    }

    /// Variable names a string literal captures by text: `$name` and `${name`
    /// in Kotlin, `{name}` and `{name:` in Rust format strings.
    fn inline_refs(&self, n: Node<'a>) -> Vec<String> {
        let text = self.text(n);
        let (open, kotlin) = if self.ctx.language == Language::Kotlin {
            ('$', true)
        } else {
            ('{', false)
        };
        let mut out = Vec::new();
        let b = text.as_bytes();
        let mut i = 0;
        while i < b.len() {
            if b[i] as char == open {
                let mut j = i + 1;
                if kotlin && b.get(j) == Some(&b'{') {
                    j += 1;
                } else if !kotlin && b.get(j) == Some(&b'{') {
                    // `{{` is a literal brace.
                    i += 2;
                    continue;
                }
                let start = j;
                while j < b.len() && (b[j].is_ascii_alphanumeric() || b[j] == b'_') {
                    j += 1;
                }
                if j > start && !b[start].is_ascii_digit() {
                    out.push(text[start..j].to_owned());
                }
                i = j.max(i + 1);
            } else {
                i += 1;
            }
        }
        out
    }
    fn bind_loop_header(&mut self, n: Node<'a>, st: &mut State) {
        let (l, r) = match (
            n.child_by_field_name("left"),
            n.child_by_field_name("right"),
        ) {
            (Some(l), Some(r)) => (l, r),
            _ => match (
                n.child_by_field_name("name"),
                n.child_by_field_name("value"),
            ) {
                (Some(l), Some(r)) if n.kind() == "enhanced_for_statement" => (l, r),
                _ => match (n.kind(), n.child_by_field_name("pattern")) {
                    // Ruby: `for pattern in value`.
                    ("for", Some(l)) => match n.child_by_field_name("value") {
                        Some(r) => (l, r),
                        None => return,
                    },
                    // Rust: `for pattern in value`.
                    ("for_expression", Some(l)) => match n.child_by_field_name("value") {
                        Some(r) => (l, r),
                        None => return,
                    },
                    // C++: `for (auto &x : range)`.
                    ("for_range_loop", _) => match (
                        n.child_by_field_name("declarator"),
                        n.child_by_field_name("right"),
                    ) {
                        (Some(l), Some(r)) => (l, r),
                        _ => return,
                    },
                    // Kotlin: `for (x in range)` names no field.
                    ("for_statement", _) if self.ctx.language == Language::Kotlin => {
                        match (n.named_child(0), n.named_child(1)) {
                            (Some(l), Some(r)) => (l, r),
                            _ => return,
                        }
                    }
                    // PHP: `foreach (iterable as target)` has no field names.
                    ("foreach_statement", _) => match (n.named_child(1), n.named_child(0)) {
                        (Some(l), Some(r)) => (l, r),
                        _ => return,
                    },
                    _ => return,
                },
            },
        };
        let t = self.visit(r, st);
        let mut targets = Vec::new();
        Self::collect_targets(l, &mut targets);
        for tg in targets {
            self.bind(tg, &t, line_of(n), st, true);
        }
    }

    fn visit_if(&mut self, n: Node<'a>, st: &mut State) -> Taints {
        for f in ["initializer", "condition"] {
            if let Some(c) = n.child_by_field_name(f) {
                self.visit(c, st);
            }
        }
        // Rust and Kotlin `if` is an expression: its value joins the arms.
        let is_expr = n.kind() == "if_expression";
        let mut value: Taints = Vec::new();
        let pre = st.clone();
        let mut branches = Vec::new();
        if self.ctx.language == Language::Kotlin && n.child_by_field_name("consequence").is_none() {
            // Kotlin names no branch field: the children after the condition
            // are the then and the else branch.
            let cond = n.child_by_field_name("condition");
            let arms: Vec<Node<'a>> = children(n)
                .into_iter()
                .filter(|c| Some(*c) != cond && !c.kind().contains("comment"))
                .collect();
            for a in &arms {
                let mut s = pre.clone();
                let t = self.visit(*a, &mut s);
                merge(&mut value, &t, &self.cap);
                branches.push(s);
            }
            if arms.len() < 2 {
                branches.push(pre);
            }
            let mut it = branches.into_iter();
            let first = it.next().unwrap_or_default();
            *st = it.fold(first, |a, b| join(a, b, &self.cap));
            return value;
        }
        // PHP names the then-branch `body`.
        if let Some(c) = n
            .child_by_field_name("consequence")
            .or_else(|| n.child_by_field_name("body"))
        {
            let mut s = pre.clone();
            let t = self.visit(c, &mut s);
            if is_expr {
                merge(&mut value, &t, &self.cap);
            }
            branches.push(s);
        }
        let mut cur = n.walk();
        let alts: Vec<Node<'a>> = n.children_by_field_name("alternative", &mut cur).collect();
        let has_else = alts
            .last()
            .is_some_and(|a| !matches!(a.kind(), "elif_clause" | "else_if_clause" | "elsif"));
        for a in alts {
            let mut s = pre.clone();
            let t = self.visit(a, &mut s);
            if is_expr {
                merge(&mut value, &t, &self.cap);
            }
            branches.push(s);
        }
        if !has_else {
            branches.push(pre);
        }
        let mut it = branches.into_iter();
        let first = it.next().unwrap_or_default();
        *st = it.fold(first, |a, b| join(a, b, &self.cap));
        value
    }
    fn visit_assign(&mut self, n: Node<'a>, l: Node<'a>, r: Node<'a>, st: &mut State) -> Taints {
        let line = line_of(n);
        let op =
            std::str::from_utf8(&self.ctx.src[l.end_byte().min(r.start_byte())..r.start_byte()])
                .unwrap_or("=")
                .trim();
        let aug = n.kind().starts_with("augmented")
            || (op != "=" && op.len() > 1 && op.ends_with('=') && !op.contains(':'));
        let mut targets = Vec::new();
        Self::collect_targets(l, &mut targets);
        let lefts: Vec<Node<'a>> = if matches!(
            l.kind(),
            "expression_list"
                | "pattern_list"
                | "tuple_pattern"
                | "array_pattern"
                | "list_pattern"
                | "left_assignment_list"
        ) {
            children(l)
        } else {
            Vec::new()
        };
        let rights = if matches!(
            r.kind(),
            "tuple"
                | "list"
                | "expression_list"
                | "array"
                | "right_assignment_list"
                | "tuple_expression"
        ) {
            children(r)
        } else {
            Vec::new()
        };
        let mut total: Taints;
        if lefts.len() > 1 && lefts.len() == rights.len() {
            // Literal destructuring: taint by position.
            total = Vec::new();
            for (lt, rt) in lefts.iter().zip(rights) {
                let t = self.visit(rt, st);
                merge(&mut total, &t, &self.cap);
                let mut one = Vec::new();
                Self::collect_targets(*lt, &mut one);
                for tg in one {
                    self.bind(tg, &t, line, st, true);
                }
            }
        } else {
            total = self.visit(r, st);
            if aug {
                for tg in &targets {
                    let old = self.lookup(*tg, st);
                    merge(&mut total, &old, &self.cap);
                }
            }
            for tg in &targets {
                self.bind(*tg, &total, line, st, true);
            }
        }
        // Sink on the assigned target or on the whole assignment.
        if !total.is_empty() {
            let ctx = self.ctx;
            let hit = self.sinks.iter().any(|s| {
                s.span_hit(n) || (matches!(s.tm.kind, Kind::Attribute(_)) && s.node_hit(ctx, l))
            });
            if hit {
                self.record(loc_of(n), &total);
            }
        }
        total
    }

    fn local_callee(&self, c: &Call<'a>) -> Option<String> {
        local_callee(self.ctx.language, c.path.as_deref()?)
    }

    /// The summary of the functions in other files that a call can reach
    /// (Req 18.9): the union of the summaries of all targets of that name and
    /// arity. Steps inside the other file are dropped from returned sources.
    fn ext_summary(&self, c: &Call<'a>) -> Option<Summary> {
        let cross = self.cross?;
        let path = c.path.as_deref()?;
        let raw = self.ctx.raw_target(path);
        let arity = c.args.len() + c.kwargs.len();
        let mut out: Option<Summary> = None;
        for (file, name) in cross.linker.targets(cross.importer, raw.as_deref(), path) {
            let key = (name, arity);
            // Misses count: a later round may add the key.
            cross.record(file, &key);
            let Some(s) = cross.exports.of(file).and_then(|m| m.get(&key)) else {
                continue;
            };
            self.union_ext(&mut out, s);
        }
        out.filter(Summary::has_flow)
    }

    /// Adds the summary of one cross-file target to `out`. Steps inside the
    /// other file are dropped from returned sources.
    fn union_ext(&self, out: &mut Option<Summary>, s: &Summary) {
        let mut s = s.clone();
        for t in &mut s.source_return {
            t.steps.clear();
        }
        match out {
            None => *out = Some(s),
            Some(o) => {
                o.to_return.extend(s.to_return);
                o.to_sink.extend(s.to_sink);
                merge(&mut o.source_return, &s.source_return, &self.cap);
            }
        }
    }

    /// The callee summary of call `c` read through `lk`, the way
    /// `visit_call` reads `sums` and [`Self::ext_summary`]: a same-file
    /// function first (an empty summary counts, the call is then clean),
    /// else the union of the cross-file targets with a non-empty result.
    /// A summary taller than `bound` is treated as missing.
    fn looked_up(&mut self, lk: &dyn SummaryLookup, c: &Call<'a>) -> Option<Summary> {
        let path = c.path.as_deref()?;
        let arity = c.args.len() + c.kwargs.len();
        if let Some(name) = local_callee(self.ctx.language, path)
            && let Some((s, h)) = lk.local(&(name, arity))
        {
            if h > self.bound {
                return None;
            }
            self.used = self.used.max(h);
            return Some(s.clone());
        }
        let raw = self.ctx.raw_target(path);
        let mut out: Option<Summary> = None;
        let mut height = 0;
        for (file, name) in lk.targets(raw.as_deref(), path) {
            let Some((s, h)) = lk.external(file, &(name, arity)) else {
                continue;
            };
            if h > self.bound {
                continue;
            }
            height = height.max(h);
            self.union_ext(&mut out, s);
        }
        let out = out.filter(Summary::has_flow)?;
        self.used = self.used.max(height);
        Some(out)
    }
    fn visit_call(&mut self, n: Node<'a>, c: Call<'a>, st: &mut State) -> Taints {
        let line = line_of(n);
        let ctx = self.ctx;
        let recv_t = match c.receiver {
            Some(r) => self.visit(r, st),
            None => Vec::new(),
        };
        if c.receiver.is_none() && c.path.is_none() {
            self.visit(c.callee, st);
        }
        let arg_t: Vec<Taints> = c.args.iter().map(|a| self.visit(*a, st)).collect();
        let kw_t: Vec<Taints> = c.kwargs.iter().map(|(_, v)| self.visit(*v, st)).collect();
        // A Ruby block runs with the variables of the enclosing method.
        if let Some(b) = n.child_by_field_name("block") {
            self.visit(b, st);
        }

        let is_source = self.sources.iter().any(|s| s.call_hit(ctx, &c));
        let is_sink = self.sinks.iter().any(|s| s.call_hit(ctx, &c));
        let sanitized =
            !is_source && !is_sink && self.sanitizers.iter().any(|s| s.call_hit(ctx, &c));

        // Sinks.
        let mut reaching: Taints = Vec::new();
        for s in self.sinks.iter().filter(|s| s.call_hit(ctx, &c)) {
            match s.tm.arg {
                Some(k) => {
                    if let Some(t) = arg_t.get(k) {
                        merge(&mut reaching, t, &self.cap);
                    }
                }
                None => {
                    for t in arg_t.iter().chain(&kw_t) {
                        merge(&mut reaching, t, &self.cap);
                    }
                }
            }
        }
        if !reaching.is_empty() {
            self.record(loc_of(n), &reaching);
        }

        if sanitized {
            return Vec::new();
        }
        let mut result: Taints = Vec::new();
        if is_source {
            result = self.fresh(n);
        } else {
            let summary = match self.lookup {
                Some(lk) => self.looked_up(lk, &c),
                None => self
                    .local_callee(&c)
                    .and_then(|name| {
                        self.sums
                            .get(&(name, c.args.len() + c.kwargs.len()))
                            .cloned()
                    })
                    .or_else(|| self.ext_summary(&c)),
            };
            match summary {
                Some(sum) => {
                    let param_t = |i: usize| -> Taints {
                        if let Some(t) = arg_t.get(i) {
                            return t.clone();
                        }
                        let Some(name) = sum.params.get(i) else {
                            return Vec::new();
                        };
                        c.kwargs
                            .iter()
                            .position(|(k, _)| k == name)
                            .and_then(|j| kw_t.get(j))
                            .cloned()
                            .unwrap_or_default()
                    };
                    for &i in &sum.to_return {
                        let t = stepped(&param_t(i), line);
                        merge(&mut result, &t, &self.cap);
                    }
                    let src = stepped(&sum.source_return, line);
                    merge(&mut result, &src, &self.cap);
                    for &(i, loc) in &sum.to_sink {
                        let t = stepped(&param_t(i), line);
                        if !t.is_empty() {
                            self.record(loc, &t);
                        }
                    }
                }
                None => {
                    let mut all: Taints = Vec::new();
                    for t in arg_t.iter().chain(&kw_t) {
                        merge(&mut all, t, &self.cap);
                    }
                    merge(&mut all, &recv_t, &self.cap);
                    merge(&mut result, &stepped(&all, line), &self.cap);
                }
            }
        }
        self.apply_propagators(&c, &arg_t, &kw_t, &recv_t, &mut result, st);
        result
    }

    fn apply_propagators(
        &self,
        c: &Call<'a>,
        arg_t: &[Taints],
        kw_t: &[Taints],
        recv_t: &Taints,
        result: &mut Taints,
        st: &mut State,
    ) {
        let line = line_of(c.node);
        for p in &self.rule.props {
            let by_call = p.call.as_ref().is_some_and(|n| {
                c.path
                    .as_deref()
                    .is_some_and(|path| !n.matches_any(&self.ctx.candidates(path)).is_empty())
            });
            let by_method = p.method.as_ref().is_some_and(|n| {
                method_name(c, self.ctx.src).is_some_and(|m| n.matches(m).is_some())
            });
            if !by_call && !by_method {
                continue;
            }
            let mut from: Taints = Vec::new();
            match p.from {
                FlowEnd::Arg => {
                    for t in arg_t.iter().chain(kw_t) {
                        merge(&mut from, t, &self.cap);
                    }
                }
                FlowEnd::Receiver => merge(&mut from, recv_t, &self.cap),
                FlowEnd::Return => {}
            }
            if from.is_empty() {
                continue;
            }
            let moved = stepped(&from, line);
            match p.to {
                FlowEnd::Return => merge(result, &moved, &self.cap),
                FlowEnd::Receiver => {
                    if let Some(r) = c.receiver {
                        self.bind(r, &moved, line, st, false);
                    }
                }
                FlowEnd::Arg => {
                    for a in &c.args {
                        self.bind(*a, &moved, line, st, false);
                    }
                }
            }
        }
    }
}

/// Marks the locations and sources of `sums` as belonging to file `idx`.
pub(crate) fn stamp(sums: &mut Sums, idx: u32) {
    for s in sums.values_mut() {
        s.to_sink = std::mem::take(&mut s.to_sink)
            .into_iter()
            .map(|(i, mut l)| {
                if l.file == LOCAL {
                    l.file = idx;
                }
                (i, l)
            })
            .collect();
        for t in &mut s.source_return {
            if t.src_file == LOCAL {
                t.src_file = idx;
            }
        }
    }
}

/// Adds `from` to `into` (union of parameter indices and sinks) and returns
/// the keys whose summary changed (added or modified). The merge only grows,
/// so repeating it ends (Req 18.9).
pub(crate) fn merge_sums(into: &mut Sums, from: &Sums) -> Vec<SumKey> {
    let cap = Cell::new(false);
    let mut changed = Vec::new();
    for (k, s) in from {
        match into.get_mut(k) {
            None => {
                into.insert(k.clone(), s.clone());
                changed.push(k.clone());
            }
            Some(e) => {
                let shape = |e: &Summary| {
                    (
                        e.params.len(),
                        e.to_return.len(),
                        e.to_sink.len(),
                        e.source_return.len(),
                    )
                };
                let before = shape(e);
                if e.params.is_empty() {
                    e.params = s.params.clone();
                }
                e.to_return.extend(s.to_return.iter().copied());
                e.to_sink.extend(s.to_sink.iter().copied());
                merge(&mut e.source_return, &s.source_return, &cap);
                if before != shape(e) {
                    changed.push(k.clone());
                }
            }
        }
    }
    changed
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::cross::Linker;
    use crate::parse::{ParsedFile, parse};

    const SPEC: &str = "sources: [ { call: src } ]\nsinks: [ { call: sink, arg: 0 } ]\n";

    fn rule() -> TaintRule {
        TaintRule::compile(&serde_yaml_ng::from_str(SPEC).unwrap()).unwrap()
    }

    fn key(n: &str, a: usize) -> Option<SumKey> {
        Some((n.to_owned(), a))
    }

    type Done = HashMap<SumKey, (Summary, u32)>;

    /// Finished summaries of the analyzed file and of the other files.
    struct Lookup<'r> {
        importer: usize,
        linker: &'r Linker,
        local: Done,
        exports: Vec<Done>,
    }

    impl SummaryLookup for Lookup<'_> {
        fn local(&self, key: &SumKey) -> Option<(&Summary, u32)> {
            self.local.get(key).map(|(s, h)| (s, *h))
        }
        fn targets(&self, raw: Option<&str>, path: &str) -> Vec<(usize, String)> {
            self.linker.targets(self.importer, raw, path)
        }
        fn external(&self, file: usize, key: &SumKey) -> Option<(&Summary, u32)> {
            self.exports.get(file)?.get(key).map(|(s, h)| (s, *h))
        }
    }

    fn parsed(src: &str) -> ParsedFile {
        parse(Language::Python, src.as_bytes()).unwrap()
    }

    /// Runs `order` (callees first) one node per call, feeding each summary
    /// to the next calls; returns the folded hits and the local summaries.
    fn bottom_up(
        r: &TaintRule,
        src: &str,
        order: &[Option<SumKey>],
        mut lk: Lookup,
        depth: u32,
    ) -> (Vec<TaintHit>, Done) {
        let p = parsed(src);
        let ctx = FileCtx::new(&p, src.as_bytes(), r.needs_exprs());
        let mut hits = Vec::new();
        for n in order {
            let o = r.analyze_functions(&ctx, p.root(), std::slice::from_ref(n), &lk, depth);
            assert!(!o.timed_out);
            for f in o.fns {
                hits.extend(f.hits);
                if let (Some(k), Some(s)) = (f.key, f.summary) {
                    lk.local.insert(k, (s, f.height));
                }
            }
        }
        (fold_hits(&hits), lk.local)
    }

    fn reference(r: &TaintRule, src: &str, depth: u32, cross: Option<&Cross>) -> TaintOutcome {
        let p = parsed(src);
        let ctx = FileCtx::new(&p, src.as_bytes(), r.needs_exprs());
        r.analyze_cross(&ctx, p.root(), depth, cross).0
    }

    const CHAIN: &str = "def c(x):\n    sink(x)\n\
                         def b(x):\n    c(x)\n\
                         def a(x):\n    b(x)\n\
                         def h():\n    v = src()\n    a(v)\n\
                         a(src())\n";

    fn chain_order() -> Vec<Option<SumKey>> {
        vec![key("c", 1), key("b", 1), key("a", 1), key("h", 0), None]
    }

    #[test]
    fn same_file_chain_within_depth_matches_analyze_cross() {
        let r = rule();
        let linker = Linker::new(&[("main.py", Language::Python)]);
        let lk = Lookup {
            importer: 0,
            linker: &linker,
            local: Done::new(),
            exports: vec![Done::new()],
        };
        let (hits, sums) = bottom_up(&r, CHAIN, &chain_order(), lk, 3);
        let want = reference(&r, CHAIN, 3, None);
        // `h` and the top level reach the same sink in `c`: one finding,
        // folded across the two nodes.
        assert_eq!(want.hits.len(), 1);
        assert_eq!(hits, want.hits);
        let h = |n: &str| sums[&(n.to_owned(), 1)].1;
        assert_eq!((h("c"), h("b"), h("a")), (1, 2, 3));
        assert_eq!(sums[&("h".to_owned(), 0)].1, 4);
    }

    #[test]
    fn same_file_chain_beyond_depth_matches_analyze_cross() {
        let r = rule();
        let linker = Linker::new(&[("main.py", Language::Python)]);
        for depth in [0, 1, 2] {
            let lk = Lookup {
                importer: 0,
                linker: &linker,
                local: Done::new(),
                exports: vec![Done::new()],
            };
            let (hits, _) = bottom_up(&r, CHAIN, &chain_order(), lk, depth);
            let want = reference(&r, CHAIN, depth, None);
            assert!(want.hits.is_empty(), "depth {depth}");
            assert_eq!(hits, want.hits, "depth {depth}");
        }
    }

    #[test]
    fn cross_file_callee_matches_analyze_cross() {
        let r = rule();
        let helpers = "def step(x):\n    sink(x)\n\
                       def run(x):\n    step(x)\n\
                       def leak():\n    return src()\n";
        let main = "from helpers import run, leak\n\
                    def run2(x):\n    run(x)\n\
                    def g():\n    f = lambda: sink(leak())\n\
                    run2(src())\n";
        let mut linker = Linker::new(&[
            ("main.py", Language::Python),
            ("helpers.py", Language::Python),
        ]);
        linker.set_defs(0, ["run2", "g"].map(str::to_owned).into());
        linker.set_defs(1, ["step", "run", "leak"].map(str::to_owned).into());
        // Reference: helpers' own summaries exported to main.
        let p = parsed(helpers);
        let ctx = FileCtx::new(&p, helpers.as_bytes(), false);
        let (_, mut ref_sums) = r.analyze_cross(&ctx, p.root(), 3, None);
        stamp(&mut ref_sums, 1);
        let ref_exports = vec![Sums::new(), ref_sums];
        let cross = Cross::new(0, &linker, &ref_exports);
        let want = reference(&r, main, 3, Some(&cross));
        assert_eq!(want.hits.len(), 2, "run2 chain and the lambda in g");
        // New path: helpers bottom-up, then main.
        let lk = Lookup {
            importer: 1,
            linker: &linker,
            local: Done::new(),
            exports: vec![Done::new(), Done::new()],
        };
        let order = [key("step", 1), key("run", 1), key("leak", 0), None];
        let (helper_hits, done) = bottom_up(&r, helpers, &order, lk, 3);
        assert!(helper_hits.is_empty());
        let mut sums: Sums = done
            .iter()
            .map(|(k, (s, _))| (k.clone(), s.clone()))
            .collect();
        stamp(&mut sums, 1);
        let done: Done = sums
            .into_iter()
            .map(|(k, s)| {
                let h = done[&k].1;
                (k, (s, h))
            })
            .collect();
        let lk = Lookup {
            importer: 0,
            linker: &linker,
            local: Done::new(),
            exports: vec![Done::new(), done],
        };
        let order = [key("run2", 1), key("g", 0), None];
        let (hits, sums) = bottom_up(&r, main, &order, lk, 3);
        assert_eq!(hits, want.hits);
        assert_eq!(sums[&("run2".to_owned(), 1)].1, 3);
        // The lambda's hit belongs to `g`; `g` itself uses no summary.
        assert_eq!(sums[&("g".to_owned(), 0)].1, 1);
    }

    #[test]
    fn only_requested_nodes_are_analyzed() {
        let r = rule();
        let src = "def a():\n    sink(src())\ndef b():\n    sink(src())\nsink(src())\n";
        let p = parsed(src);
        let ctx = FileCtx::new(&p, src.as_bytes(), false);
        let linker = Linker::new(&[("main.py", Language::Python)]);
        let lk = Lookup {
            importer: 0,
            linker: &linker,
            local: Done::new(),
            exports: vec![Done::new()],
        };
        let o = r.analyze_functions(&ctx, p.root(), &[key("b", 0)], &lk, 3);
        assert_eq!(o.fns.len(), 1);
        let lines: Vec<u32> = o.fns[0].hits.iter().map(|(_, h)| h.sink_line).collect();
        assert_eq!(lines, [4]);
        let o = r.analyze_functions(&ctx, p.root(), &[None, key("a", 0)], &lk, 3);
        let keys: Vec<_> = o.fns.iter().map(|f| f.key.clone()).collect();
        assert_eq!(keys, [None, key("a", 0)], "top level first");
        assert!(o.fns[0].summary.is_none() && o.fns[1].summary.is_some());
        assert_eq!(o.fns[0].hits[0].1.sink_line, 5);
    }
}
