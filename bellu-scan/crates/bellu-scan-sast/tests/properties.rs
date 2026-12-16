//! Property tests 43 to 46 (task 13.5): pattern operator semantics, taint
//! source-sanitizer-sink, budgets keep partial results, syntax errors are
//! tolerated. Fixtures are written by the Bellu Code team (Req 43.14).
use std::collections::BTreeSet;
use std::fs;
use std::path::{Path, PathBuf};
use std::sync::Arc;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::time::Duration;

use bellu_scan_config::Settings;
use bellu_scan_core::{ArtifactStore, Budget, BufferSink, Engine, NetPolicy, ScanContext};
use bellu_scan_finding::RelPath;
use bellu_scan_rules::parse_yaml_rule;
use bellu_scan_rules::{CheckOptions, LoadOptions, Rule, RulePack, SastRule, TaintSpec};
use bellu_scan_sast::{
    DeadlineGuard, FileCtx, Language, SastEngine, TaintOutcome, TaintRule, parse, run_example,
};
use bellu_scan_walker::{FileInput, FileMeta};
use proptest::prelude::*;

// ---- helpers ----

fn rule(langs: &str, pattern: &str) -> SastRule {
    let text = format!(
        "id: code.test.rule\nlanguages: [{langs}]\nmessage: found\nseverity: high\ncwe: [CWE-78]\nowasp: [A03:2021]\nauthor: t\nsource: bellu-code-team\npattern:\n  {pattern}\nexamples:\n  positive: ['x']\n  negative: ['y']\n"
    );
    match parse_yaml_rule(
        &text,
        Path::new("rule.yml"),
        CheckOptions {
            require_examples: false,
        },
    ) {
        Ok(Rule::Sast(r)) => r,
        other => panic!("{other:?}\n{text}"),
    }
}

/// Byte spans of the matches of a one-line pattern.
fn spans(pattern: &str, src: &str) -> BTreeSet<(usize, usize)> {
    run_example(&rule("python", pattern), src)
        .unwrap_or_else(|e| panic!("{e:?}\n{pattern}"))
        .iter()
        .map(|m| (m.start, m.end))
        .collect()
}

fn file(path: &str, text: &str) -> FileInput {
    FileInput {
        meta: FileMeta {
            path: RelPath::parse(path).unwrap(),
            size: text.len() as u64,
            binary: false,
            minified: false,
            vendored: false,
            generated: false,
        },
        abs_path: PathBuf::from(path),
        content: Arc::from(text.as_bytes()),
    }
}

fn context(rules: &[(&str, &str)], limit: Option<Duration>) -> ScanContext {
    static N: AtomicUsize = AtomicUsize::new(0);
    let dir = std::env::temp_dir().join(format!(
        "bellu-scan-sast-prop-{}-{}",
        std::process::id(),
        N.fetch_add(1, Ordering::Relaxed)
    ));
    fs::create_dir_all(&dir).unwrap();
    for (n, t) in rules {
        fs::write(dir.join(n), t).unwrap();
    }
    let pack = RulePack::load(&LoadOptions {
        skip_builtin: true,
        user_dir: Some(dir),
        ..LoadOptions::default()
    })
    .unwrap_or_else(|e| panic!("{e}"));
    let mut settings = Settings::defaults(None);
    if let Some(l) = limit {
        settings.limits.taint_budget = l;
    }
    let selected: BTreeSet<String> = pack.rules().iter().map(|r| r.meta.id.clone()).collect();
    ScanContext {
        walk: Default::default(),
        progress: None,
        settings: Arc::new(settings),
        rules: Arc::new(pack),
        selected_rules: Arc::new(selected),
        cache: None,
        artifacts: Arc::new(ArtifactStore::default()),
        net: NetPolicy {
            offline: true,
            proxy_unix: None,
        },
        target_root: PathBuf::from("."),
    }
}

fn scan(ctx: &ScanContext, f: &FileInput) -> BufferSink {
    let e = SastEngine::new();
    e.prepare(ctx).unwrap();
    let mut sink = BufferSink::default();
    e.scan_file(ctx, f, &Budget::new(Duration::from_secs(60)), &mut sink)
        .unwrap();
    sink
}

fn keys(s: &BufferSink) -> BTreeSet<(String, u32)> {
    s.findings
        .iter()
        .map(|f| (f.finding.rule_id().to_owned(), f.finding.start_line()))
        .collect()
}

// ---- Property 43: pattern operator semantics ----

/// Non-nested statements, so match overlap equals span equality.
const OPS_SRC: &str = "import os\neval(a)\ndef f1():\n    eval(b)\n    exec(c)\n    os.system(d)\ndef f2():\n    print(e)\n    exec(f)\n    eval(g)\nexec(h)\nprint(i)\nos.system(j)\n";
const CALLEES: [&str; 4] = ["eval", "exec", "print", "os.system"];
const FUNCS: [&str; 3] = ["f1", "f2", "nope"];

#[derive(Debug, Clone)]
enum Tree {
    Leaf(usize),
    Any(Vec<Tree>),
    All {
        pos: Vec<Tree>,
        nots: Vec<Tree>,
        inside: Option<usize>,
        not_inside: Option<usize>,
    },
}

fn tree() -> impl Strategy<Value = Tree> {
    let leaf = (0..CALLEES.len()).prop_map(Tree::Leaf);
    leaf.prop_recursive(3, 16, 3, |inner| {
        prop_oneof![
            prop::collection::vec(inner.clone(), 1..4).prop_map(Tree::Any),
            (
                prop::collection::vec(inner.clone(), 1..3),
                prop::collection::vec(inner, 0..3),
                prop::option::of(0..FUNCS.len()),
                prop::option::of(0..FUNCS.len()),
            )
                .prop_map(|(pos, nots, inside, not_inside)| Tree::All {
                    pos,
                    nots,
                    inside,
                    not_inside
                }),
        ]
    })
}

fn func_pattern(i: usize) -> String {
    format!("{{ function: {{ name: \"{}\" }} }}", FUNCS[i])
}

fn yaml(t: &Tree) -> String {
    match t {
        Tree::Leaf(i) => format!("{{ call: {{ callee: \"{}\" }} }}", CALLEES[*i]),
        Tree::Any(v) => format!(
            "{{ any: [{}] }}",
            v.iter().map(yaml).collect::<Vec<_>>().join(", ")
        ),
        Tree::All {
            pos,
            nots,
            inside,
            not_inside,
        } => {
            let mut terms: Vec<String> = pos.iter().map(yaml).collect();
            terms.extend(nots.iter().map(|n| format!("{{ not: {} }}", yaml(n))));
            if let Some(i) = inside {
                terms.push(format!("{{ inside: {} }}", func_pattern(*i)));
            }
            if let Some(i) = not_inside {
                terms.push(format!("{{ not: {{ inside: {} }} }}", func_pattern(*i)));
            }
            format!("{{ all: [{}] }}", terms.join(", "))
        }
    }
}

type Spans = BTreeSet<(usize, usize)>;

struct Model {
    leaves: Vec<Spans>,
    funcs: Vec<Spans>,
}

impl Model {
    fn new() -> Self {
        Model {
            leaves: CALLEES
                .iter()
                .map(|c| spans(&format!("{{ call: {{ callee: \"{c}\" }} }}"), OPS_SRC))
                .collect(),
            funcs: (0..FUNCS.len())
                .map(|i| spans(&func_pattern(i), OPS_SRC))
                .collect(),
        }
    }

    fn contained(&self, f: usize, s: (usize, usize)) -> bool {
        self.funcs[f].iter().any(|q| q.0 <= s.0 && s.1 <= q.1)
    }

    /// The set the operators are specified to produce.
    fn eval(&self, t: &Tree) -> Spans {
        match t {
            Tree::Leaf(i) => self.leaves[*i].clone(),
            Tree::Any(v) => v.iter().flat_map(|c| self.eval(c)).collect(),
            Tree::All {
                pos,
                nots,
                inside,
                not_inside,
            } => {
                let mut sets = pos.iter().map(|c| self.eval(c));
                let mut out = sets.next().unwrap_or_default();
                for s in sets {
                    out = out.intersection(&s).copied().collect();
                }
                let removed: Spans = nots.iter().flat_map(|c| self.eval(c)).collect();
                out.retain(|s| !removed.contains(s));
                if let Some(f) = inside {
                    out.retain(|s| self.contained(*f, *s));
                }
                if let Some(f) = not_inside {
                    out.retain(|s| !self.contained(*f, *s));
                }
                out
            }
        }
    }
}

proptest! {
    #![proptest_config(ProptestConfig::with_cases(96))]

    /// Feature: bellu-scan, Property 43: Pattern operator semantics.
    /// **Validates: Requirements 17.6**
    #[test]
    fn pattern_operators_are_set_operations(t in tree()) {
        let model = Model::new();
        let got = spans(&yaml(&t), OPS_SRC);
        prop_assert_eq!(got, model.eval(&t), "{}", yaml(&t));
    }

    /// Feature: bellu-scan, Property 43: operand order never changes the match set.
    /// **Validates: Requirements 17.6**
    #[test]
    fn pattern_operand_order_is_irrelevant(
        a in tree(),
        b in tree(),
    ) {
        let (ya, yb) = (yaml(&a), yaml(&b));
        prop_assert_eq!(
            spans(&format!("{{ any: [{ya}, {yb}] }}"), OPS_SRC),
            spans(&format!("{{ any: [{yb}, {ya}] }}"), OPS_SRC)
        );
        prop_assert_eq!(
            spans(&format!("{{ all: [{ya}, {yb}] }}"), OPS_SRC),
            spans(&format!("{{ all: [{yb}, {ya}] }}"), OPS_SRC)
        );
    }
}

// ---- Property 44: taint source, sanitizer, sink ----

#[derive(Debug, Clone, Copy)]
enum Lang {
    Python,
    Js,
    Go,
    Java,
}

const SPEC: &str = "sources: [ { call: src } ]\nsinks: [ { call: sink, arg: 0 } ]\nsanitizers: [ { call: clean } ]\n";

impl Lang {
    fn language(self) -> Language {
        match self {
            Lang::Python => Language::Python,
            Lang::Js => Language::JavaScript,
            Lang::Go => Language::Go,
            Lang::Java => Language::Java,
        }
    }

    fn decl(self, name: &str, expr: &str) -> String {
        match self {
            Lang::Python => format!("{name} = {expr}"),
            Lang::Js => format!("let {name} = {expr};"),
            Lang::Go => format!("{name} := {expr}"),
            Lang::Java => format!("String {name} = {expr};"),
        }
    }

    fn call(self, c: &str) -> String {
        match self {
            Lang::Js | Lang::Java => format!("{c};"),
            _ => c.to_owned(),
        }
    }

    /// One propagation step from `v`; kind 0 is a copy, the rest concatenate
    /// or call a method on the value.
    fn step(self, kind: u8, v: &str) -> String {
        let q = if matches!(self, Lang::Python | Lang::Js) {
            '\''
        } else {
            '"'
        };
        match kind {
            0 => v.to_owned(),
            1 => format!("{v} + {q}x{q}"),
            2 => format!("{q}p{q} + {v} + {q}q{q}"),
            _ => match self {
                Lang::Python => format!("{v}.strip()"),
                Lang::Js | Lang::Java => format!("{v}.trim()"),
                Lang::Go => format!("{v} + {v}"),
            },
        }
    }

    fn wrap(self, body: Vec<String>) -> (Vec<String>, usize) {
        let (head, tail): (Vec<&str>, Vec<&str>) = match self {
            Lang::Python => (vec![], vec![]),
            Lang::Js => (vec!["function f() {"], vec!["}"]),
            Lang::Go => (vec!["package m", "func f() {"], vec!["}"]),
            Lang::Java => (vec!["class A {", "void f() {"], vec!["}", "}"]),
        };
        let offset = head.len();
        let mut out: Vec<String> = head.iter().map(|s| (*s).to_owned()).collect();
        out.extend(body);
        out.extend(tail.iter().map(|s| (*s).to_owned()));
        (out, offset)
    }
}

struct Program {
    text: String,
    source_line: u32,
    step_lines: Vec<u32>,
    sink_line: u32,
}

/// `v0 = src()`, then one assignment per entry of `kinds`, then `sink(vk)`.
/// `sanitize` (0..=k) puts `clean` around link `sanitize + 1`, or around the
/// sink argument when it equals k. `noise` adds unrelated statements.
fn program(lang: Lang, kinds: &[u8], sanitize: Option<usize>, noise: &[bool]) -> Program {
    let k = kinds.len();
    let mut body = Vec::new();
    let lines = |s: String, body: &mut Vec<String>| {
        body.push(s);
        body.len()
    };
    let src_at = lines(lang.decl("v0", "src()"), &mut body);
    let mut steps = Vec::new();
    for (i, kind) in kinds.iter().enumerate() {
        if noise.get(i).copied().unwrap_or(false) {
            let lit = if matches!(lang, Lang::Python | Lang::Js) {
                "'z'"
            } else {
                "\"z\""
            };
            lines(lang.decl(&format!("n{i}"), lit), &mut body);
        }
        let mut e = lang.step(*kind, &format!("v{i}"));
        if sanitize == Some(i) {
            e = format!("clean({e})");
        }
        steps.push(lines(lang.decl(&format!("v{}", i + 1), &e), &mut body));
    }
    let mut arg = format!("v{k}");
    if sanitize == Some(k) {
        arg = format!("clean({arg})");
    }
    let sink_at = lines(lang.call(&format!("sink({arg})")), &mut body);
    let (all, offset) = lang.wrap(body);
    let l = |n: usize| (n + offset) as u32;
    Program {
        text: all.join("\n") + "\n",
        source_line: l(src_at),
        step_lines: steps.into_iter().map(l).collect(),
        sink_line: l(sink_at),
    }
}

fn analyze(lang: Language, src: &str) -> TaintOutcome {
    let spec: TaintSpec = serde_yaml_ng::from_str(SPEC).unwrap();
    let rule = TaintRule::compile(&spec).unwrap();
    let file = parse(lang, src.as_bytes()).unwrap();
    let ctx = FileCtx::new(&file, src.as_bytes(), rule.needs_exprs());
    let _g = DeadlineGuard::new(Duration::from_secs(10));
    rule.analyze(&ctx, file.root(), 5)
}

fn any_lang() -> impl Strategy<Value = Lang> {
    prop_oneof![
        Just(Lang::Python),
        Just(Lang::Js),
        Just(Lang::Go),
        Just(Lang::Java)
    ]
}

proptest! {
    #![proptest_config(ProptestConfig::with_cases(96))]

    /// Feature: bellu-scan, Property 44: Taint source-sanitizer-sink.
    /// **Validates: Requirements 18.1, 18.3, 18.5, 18.8**
    #[test]
    fn taint_reports_one_ordered_finding_at_the_sink(
        lang in any_lang(),
        kinds in prop::collection::vec(0u8..4, 0..8),
        noise in prop::collection::vec(any::<bool>(), 8),
    ) {
        let p = program(lang, &kinds, None, &noise);
        let o = analyze(lang.language(), &p.text);
        prop_assert_eq!(o.hits.len(), 1, "{}", p.text);
        let h = &o.hits[0];
        prop_assert_eq!(h.sink_line, p.sink_line, "{}", p.text);
        prop_assert_eq!(h.source_line, p.source_line);
        prop_assert_eq!(&h.steps, &p.step_lines);
    }

    /// Feature: bellu-scan, Property 44: a sanitizer on the only path removes the finding.
    /// **Validates: Requirements 18.4**
    #[test]
    fn sanitizer_on_every_path_removes_the_finding(
        lang in any_lang(),
        kinds in prop::collection::vec(0u8..4, 0..8),
        at in 0usize..9,
        noise in prop::collection::vec(any::<bool>(), 8),
    ) {
        let at = at.min(kinds.len());
        let p = program(lang, &kinds, Some(at), &noise);
        let o = analyze(lang.language(), &p.text);
        prop_assert!(o.hits.is_empty(), "{}", p.text);
    }

    /// Feature: bellu-scan, Property 44: the reported trace is the shortest path.
    /// **Validates: Requirements 18.3, 18.5**
    #[test]
    fn two_sources_report_the_shortest_path(
        a in prop::collection::vec(0u8..2, 0..6),
        b in prop::collection::vec(0u8..2, 0..6),
    ) {
        let mut text = String::new();
        let (mut ea, mut eb) = ("a0".to_owned(), "b0".to_owned());
        text.push_str("a0 = src()\n");
        for (i, k) in a.iter().enumerate() {
            text.push_str(&format!("a{} = {}\n", i + 1, Lang::Python.step(*k, &format!("a{i}"))));
            ea = format!("a{}", i + 1);
        }
        text.push_str("b0 = src()\n");
        for (i, k) in b.iter().enumerate() {
            text.push_str(&format!("b{} = {}\n", i + 1, Lang::Python.step(*k, &format!("b{i}"))));
            eb = format!("b{}", i + 1);
        }
        text.push_str(&format!("sink({ea} + {eb})\n"));
        let o = analyze(Language::Python, &text);
        prop_assert_eq!(o.hits.len(), 1, "{}", text);
        prop_assert_eq!(o.hits[0].steps.len(), a.len().min(b.len()), "{}", text);
    }
}

// ---- Property 45: budgets keep partial results ----

const TAINT_RULE: &str = "id: code.python.t-sink\ntitle: tainted sink\nlanguages: [python]\nmessage: source reaches sink\nseverity: high\ncwe: [CWE-89]\nowasp: [A03:2021]\nauthor: t\nsource: bellu-code-team\ntaint:\n  sources: [ { call: src } ]\n  sinks: [ { call: sink, arg: 0 } ]\nexamples:\n  positive: [\"sink(src())\\n\"]\n  negative: [\"sink('x')\\n\"]\n";
const EVAL_RULE: &str = "id: code.python.eval\ntitle: eval\nlanguages: [python]\nmessage: eval call\nseverity: high\ncwe: [CWE-95]\nowasp: [A03:2021]\nauthor: t\nsource: bellu-code-team\npattern:\n  call: { callee: \"eval\" }\nexamples:\n  positive: [\"eval(x)\\n\"]\n  negative: [\"print(x)\\n\"]\n";

/// Many sink calls, each reached by a tainted value, plus eval calls.
fn busy_file(n: usize) -> String {
    let mut s = String::from("v = src()\n");
    for _ in 0..n {
        s.push_str("w = v\nsink(w)\neval(z)\n");
    }
    s
}

proptest! {
    #![proptest_config(ProptestConfig::with_cases(24))]

    /// Feature: bellu-scan, Property 45: Budgets keep partial results.
    /// **Validates: Requirements 10.10, 18.6, 18.7, 23.10**
    #[test]
    fn engine_budget_keeps_findings_warns_and_continues(
        n in 1usize..400,
        micros in prop_oneof![Just(0u64), 1u64..3000],
    ) {
        let rules = [("t.yml", TAINT_RULE), ("e.yml", EVAL_RULE)];
        let text = busy_file(n);
        let full = scan(&context(&rules, None), &file("big.py", &text));
        prop_assert!(full.warnings.iter().all(|w| w.code != "budget_exceeded"));
        let all = keys(&full);
        prop_assert!(all.len() > n);

        let ctx = context(&rules, Some(Duration::from_micros(micros)));
        let part = scan(&ctx, &file("big.py", &text));
        // Every finding reported before the budget expired is a real one.
        prop_assert!(keys(&part).is_subset(&all));
        if keys(&part) != all {
            let w = part.warnings.iter().find(|w| w.code == "budget_exceeded");
            let w = w.expect("a cut-short file carries a budget warning");
            prop_assert_eq!(w.file.as_ref().map(RelPath::as_str), Some("big.py"));
        }
        // The next file is scanned on its own budget.
        let ok = context(&rules, None);
        let next = scan(&ok, &file("small.py", "v = src()\nsink(v)\neval(v)\n"));
        prop_assert_eq!(next.findings.len(), 2);
    }

    /// Feature: bellu-scan, Property 45: the taint pass keeps the hits found before expiry.
    /// **Validates: Requirements 18.6, 18.7**
    #[test]
    fn taint_pass_keeps_hits_before_the_deadline(
        n in 1usize..400,
        micros in prop_oneof![Just(0u64), 1u64..3000],
    ) {
        let spec: TaintSpec = serde_yaml_ng::from_str(SPEC).unwrap();
        let rule = TaintRule::compile(&spec).unwrap();
        let text = busy_file(n);
        let file = parse(Language::Python, text.as_bytes()).unwrap();
        let ctx = FileCtx::new(&file, text.as_bytes(), rule.needs_exprs());
        let full = {
            let _g = DeadlineGuard::new(Duration::from_secs(30));
            rule.analyze(&ctx, file.root(), 5)
        };
        prop_assert!(!full.timed_out);
        let part = {
            let _g = DeadlineGuard::new(Duration::from_micros(micros));
            rule.analyze(&ctx, file.root(), 5)
        };
        for h in &part.hits {
            prop_assert!(full.hits.contains(h));
        }
        if part.hits.len() < full.hits.len() {
            prop_assert!(part.timed_out);
        }
    }
}

// ---- Property 46: syntax errors are tolerated ----

/// A self-contained syntax error on one line of its own.
const PY_ERRORS: [&str; 3] = ["x = = 1", "x = ) 2", "y z"];
const JS_ERRORS: [&str; 3] = ["let = = ;", "var 1x = 2;", "const ;"];

proptest! {
    #![proptest_config(ProptestConfig::with_cases(96))]

    /// Feature: bellu-scan, Property 46: Syntax errors are tolerated.
    /// **Validates: Requirements 17.7, 23.11**
    #[test]
    fn syntax_error_outside_the_match_keeps_findings_and_warns(
        js in any::<bool>(),
        n in 1usize..8,
        at in 0usize..9,
        which in 0usize..3,
    ) {
        let (name, call, bad) = if js {
            ("a.js", "eval(v{i});", JS_ERRORS[which])
        } else {
            ("a.py", "eval(v{i})", PY_ERRORS[which])
        };
        let mut lines: Vec<String> = (0..n).map(|i| call.replace("{i}", &i.to_string())).collect();
        lines.insert(at.min(n), bad.to_owned());
        let text = lines.join("\n") + "\n";
        let rule_text = EVAL_RULE.replace("python", if js { "javascript" } else { "python" });
        let sink = scan(&context(&[("e.yml", rule_text.as_str())], None), &file(name, &text));
        prop_assert_eq!(sink.findings.len(), n, "{}", text);
        let w: Vec<_> = sink.warnings.iter().filter(|w| w.code == "parse_error").collect();
        prop_assert_eq!(w.len(), 1, "{}", text);
        prop_assert_eq!(w[0].file.as_ref().map(RelPath::as_str), Some(name));
    }
}
