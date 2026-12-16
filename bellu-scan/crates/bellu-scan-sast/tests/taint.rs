//! Intra-file taint (task 13.4): sources, sanitizers, sinks, propagators,
//! function summaries, caps and the time budget. Fixtures are written by the
//! Bellu Code team (Req 43.14).
use std::collections::BTreeSet;
use std::fs;
use std::path::PathBuf;
use std::sync::Arc;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::time::Duration;

use bellu_scan_config::Settings;
use bellu_scan_core::{ArtifactStore, Budget, BufferSink, Engine, NetPolicy, ScanContext};
use bellu_scan_finding::{Details, RelPath, TraceStepKind};
use bellu_scan_rules::{LoadOptions, RulePack, TaintSpec};
use bellu_scan_sast::{
    DeadlineGuard, FileCtx, Language, SastEngine, TaintOutcome, TaintRule, parse,
};
use bellu_scan_walker::{FileInput, FileMeta};

const PY_SPEC: &str = "sources: [ { call: src } ]\nsinks: [ { call: sink, arg: 0 } ]\nsanitizers: [ { call: clean } ]\npropagators: [ { method: add, from: arg, to: receiver } ]\n";

fn analyze(spec: &str, lang: Language, src: &str, depth: u32) -> TaintOutcome {
    let spec: TaintSpec = serde_yaml_ng::from_str(spec).unwrap();
    let rule = TaintRule::compile(&spec).unwrap();
    let file = parse(lang, src.as_bytes()).unwrap();
    let ctx = FileCtx::new(&file, src.as_bytes(), rule.needs_exprs());
    let _g = DeadlineGuard::new(Duration::from_secs(10));
    rule.analyze(&ctx, file.root(), depth)
}

fn py(src: &str) -> TaintOutcome {
    analyze(PY_SPEC, Language::Python, src, 5)
}

#[test]
fn trace_lists_source_steps_and_sink_in_order() {
    let o = py("a = src()\nb = a\nc = b + 'x'\nsink(c)\n");
    assert_eq!(o.hits.len(), 1);
    let h = &o.hits[0];
    assert_eq!((h.source_line, h.sink_line), (1, 4));
    assert_eq!(h.steps, [2, 3]);
}

#[test]
fn one_finding_per_sink_with_the_shortest_path() {
    let src = "a = src()\nb = a\nc = b\nd = src()\ne = d\nsink(c + e)\n";
    let o = py(src);
    assert_eq!(o.hits.len(), 1);
    let h = &o.hits[0];
    // The path from line 4 has one step, the path from line 1 has two.
    assert_eq!((h.source_line, h.steps.len()), (4, 1));
}

#[test]
fn sanitizer_removes_the_path_and_reassignment_kills_taint() {
    assert!(py("a = src()\nsink(clean(a))\n").hits.is_empty());
    assert!(py("a = src()\nb = clean(a)\nsink(b)\n").hits.is_empty());
    assert!(py("a = src()\na = 'x'\nsink(a)\n").hits.is_empty());
    assert_eq!(py("a = src()\nb = clean(a)\nsink(a)\n").hits.len(), 1);
}

#[test]
fn sanitizer_with_the_span_of_a_sink_does_not_clean_it() {
    let spec = "sources: [ { call: src } ]\nsinks: [ { call: both, arg: 0 } ]\nsanitizers: [ { call: both } ]\n";
    let o = analyze(spec, Language::Python, "both(src())\n", 5);
    assert_eq!(o.hits.len(), 1);
}

#[test]
fn branches_join_by_union_and_loops_may_not_run() {
    assert_eq!(
        py("if c:\n    a = src()\nelse:\n    a = 'x'\nsink(a)\n")
            .hits
            .len(),
        1
    );
    assert!(
        py("a = src()\nif c:\n    a = 'x'\nelse:\n    a = 'y'\nsink(a)\n")
            .hits
            .is_empty()
    );
    assert_eq!(py("a = src()\nif c:\n    a = 'x'\nsink(a)\n").hits.len(), 1);
    assert_eq!(
        py("a = src()\nfor i in r:\n    a = 'x'\nsink(a)\n")
            .hits
            .len(),
        1
    );
}

#[test]
fn propagators_destructuring_and_literal_receivers() {
    assert_eq!(py("l = []\nl.add(src())\nsink(l)\n").hits.len(), 1);
    assert!(py("a, b = 'x', src()\nsink(a)\n").hits.is_empty());
    assert_eq!(py("a, b = 'x', src()\nsink(b)\n").hits.len(), 1);
    assert_eq!(py("a, b = src()\nsink(a)\n").hits.len(), 1);
    assert_eq!(py("a = src()\nsink(f'x{a}')\n").hits.len(), 1);
    assert_eq!(py("a = src()\nsink(a.strip())\n").hits.len(), 1);
    assert!(py("a = src()\nsink('x'.join(['y']))\n").hits.is_empty());
}

#[test]
fn summaries_resolve_late_defined_callees_and_param_sinks() {
    // The callee is defined after its caller.
    let o = py("def f():\n    return g(src())\ndef g(x):\n    return x\n");
    assert!(o.hits.is_empty());
    let o = py("def f():\n    sink(g(src()))\ndef g(x):\n    return x\n");
    assert_eq!(o.hits.len(), 1);
    // The sink is inside the helper: the finding is at the sink.
    let o = py("def f():\n    h(src())\ndef h(x):\n    sink(x)\n");
    assert_eq!(o.hits.len(), 1);
    assert_eq!(o.hits[0].sink_line, 4);
    // Parameter-sensitive: only argument 0 reaches the sink.
    let o = py("def f():\n    h(1, src())\ndef h(x, y):\n    sink(x)\n");
    assert!(o.hits.is_empty());
    // A source returned from the helper taints the caller's value.
    let o = py("def f():\n    sink(g())\ndef g():\n    return src()\n");
    assert_eq!(o.hits.len(), 1);
    // A sanitizer inside the helper cleans the return.
    let o = py("def f():\n    sink(g(src()))\ndef g(x):\n    return clean(x)\n");
    assert!(o.hits.is_empty());
}

fn chain(n: usize) -> String {
    let mut s = String::from("def f0(x):\n    sink(x)\n");
    for i in 1..=n {
        s.push_str(&format!("def f{i}(x):\n    f{}(x)\n", i - 1));
    }
    s.push_str(&format!("f{n}(src())\n"));
    s
}

#[test]
fn call_depth_limits_the_chain_of_functions() {
    // Five functions deep resolves at the default depth, a longer chain does not.
    assert_eq!(
        analyze(PY_SPEC, Language::Python, &chain(4), 5).hits.len(),
        1
    );
    assert!(
        analyze(PY_SPEC, Language::Python, &chain(8), 5)
            .hits
            .is_empty()
    );
    assert_eq!(
        analyze(PY_SPEC, Language::Python, &chain(8), 9).hits.len(),
        1
    );
    assert!(
        analyze(PY_SPEC, Language::Python, &chain(4), 2)
            .hits
            .is_empty()
    );
}

#[test]
fn mutual_recursion_terminates() {
    let o = py("def a(x):\n    return b(x)\ndef b(x):\n    return a(x)\nsink(a(src()))\n");
    // Terminates, and the argument still flows through the cycle.
    assert_eq!(o.hits.len(), 1);
}

#[test]
fn caps_are_reported_and_analysis_continues() {
    let mut s = String::new();
    for i in 0..70 {
        s.push_str(&format!("v{i} = src()\n"));
    }
    s.push_str("sink(v69)\n");
    let o = py(&s);
    assert!(o.capped);
    assert_eq!(o.hits.len(), 1);
}

#[test]
fn nested_functions_have_independent_state() {
    let src = "a = src()\ndef f():\n    sink(a)\n";
    assert!(py(src).hits.is_empty());
}

#[test]
fn javascript_destructuring_and_members() {
    let spec = "sources: [ { attribute: req.body } ]\nsinks: [ { method: query, arg: 0 } ]\n";
    let js =
        "app.get('/', (req, res) => {\n  const { id } = req.body;\n  db.query('x' + id);\n});\n";
    assert_eq!(analyze(spec, Language::JavaScript, js, 5).hits.len(), 1);
    let ts = "function f(req: any) {\n  const o: any = {};\n  o.id = req.body.id;\n  db.query(o.id);\n}\n";
    assert_eq!(analyze(spec, Language::TypeScript, ts, 5).hits.len(), 1);
    let clean = "function f(req) {\n  const o = {};\n  o.id = req.body.id;\n  o.id = 'x';\n  db.query(o.id);\n}\n";
    assert!(
        analyze(spec, Language::JavaScript, clean, 5)
            .hits
            .is_empty()
    );
}

#[test]
fn go_and_java_flow() {
    let go_spec = "sources: [ { method: FormValue } ]\nsinks: [ { method: Exec, arg: 0 } ]\nsanitizers: [ { call: strconv.Itoa } ]\n";
    let go = "package main\n\nfunc h(r *Request) {\n\tq := r.FormValue(\"q\")\n\tdb.Exec(\"x\" + q)\n}\n";
    assert_eq!(analyze(go_spec, Language::Go, go, 5).hits.len(), 1);
    let go_ok = "package main\n\nfunc h(r *Request) {\n\tq := strconv.Itoa(r.FormValue(\"q\"))\n\tdb.Exec(\"x\" + q)\n}\n";
    assert!(analyze(go_spec, Language::Go, go_ok, 5).hits.is_empty());
    let jspec = "sources: [ { method: getParameter } ]\nsinks: [ { method: executeQuery, arg: 0 } ]\npropagators: [ { method: append, from: arg, to: receiver } ]\n";
    let java = "class A {\n  void f(R request) {\n    StringBuilder sb = new StringBuilder(\"s\");\n    sb.append(request.getParameter(\"a\"));\n    stmt.executeQuery(sb.toString());\n  }\n}\n";
    assert_eq!(analyze(jspec, Language::Java, java, 5).hits.len(), 1);
}

#[test]
fn expired_deadline_stops_the_pass_and_reports_it() {
    let spec: TaintSpec = serde_yaml_ng::from_str(PY_SPEC).unwrap();
    let rule = TaintRule::compile(&spec).unwrap();
    let src = "a = src()\n".repeat(5000) + "sink(a)\n";
    let file = parse(Language::Python, src.as_bytes()).unwrap();
    let ctx = FileCtx::new(&file, src.as_bytes(), false);
    let _g = DeadlineGuard::new(Duration::ZERO);
    let o = rule.analyze(&ctx, file.root(), 5);
    assert!(o.timed_out);
}

// ---- through the engine ----

const RULE: &str = "id: code.python.t-sink\ntitle: tainted sink\nlanguages: [python]\nmessage: source reaches sink\nseverity: high\ncwe: [CWE-89]\nowasp: [A03:2021]\nauthor: t\nsource: bellu-code-team\ntaint:\n  sources: [ { call: src } ]\n  sinks: [ { call: sink, arg: 0 } ]\nexamples:\n  positive: [\"sink(src())\\n\"]\n  negative: [\"sink('x')\\n\"]\n";

fn context(limit: Option<Duration>, depth: Option<u32>) -> ScanContext {
    static N: AtomicUsize = AtomicUsize::new(0);
    let dir = std::env::temp_dir().join(format!(
        "bellu-scan-sast-taint-{}-{}",
        std::process::id(),
        N.fetch_add(1, Ordering::Relaxed)
    ));
    fs::create_dir_all(&dir).unwrap();
    fs::write(dir.join("a.yml"), RULE).unwrap();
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
    if let Some(d) = depth {
        settings.limits.taint_depth = d;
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

fn scan(ctx: &ScanContext, f: &FileInput) -> BufferSink {
    let e = SastEngine::new();
    e.prepare(ctx).unwrap();
    let mut sink = BufferSink::default();
    e.scan_file(ctx, f, &Budget::new(Duration::from_secs(60)), &mut sink)
        .unwrap();
    sink
}

#[test]
fn engine_emits_one_code_finding_with_a_trace() {
    let ctx = context(None, None);
    let text = "a = src()\nb = a\nsink(b)\nsink(a)\n";
    let sink = scan(&ctx, &file("app.py", text));
    assert!(sink.warnings.is_empty());
    assert_eq!(sink.findings.len(), 2);
    let f = &sink.findings[0].finding;
    assert_eq!(f.rule_id(), "code.python.t-sink");
    assert_eq!((f.start_line(), f.evidence()), (3, "sink(b)"));
    let Details::Code(d) = f.details() else {
        panic!("not a code finding")
    };
    assert_eq!(d.cwe, "CWE-89");
    let shape: Vec<_> = d.trace.iter().map(|t| (t.line, t.step)).collect();
    assert_eq!(
        shape,
        [
            (1, TraceStepKind::Source),
            (2, TraceStepKind::Propagate),
            (3, TraceStepKind::Sink)
        ]
    );
}

#[test]
fn engine_warns_about_the_budget_and_the_cap() {
    let ctx = context(Some(Duration::ZERO), None);
    let big = "a = src()\n".repeat(20_000) + "sink(a)\n";
    let sink = scan(&ctx, &file("a.py", &big));
    assert!(sink.warnings.iter().any(|w| w.code == "budget_exceeded"));
    let ctx = context(None, None);
    let mut many = String::new();
    for i in 0..60 {
        many.push_str(&format!("v{i} = src()\n"));
    }
    many.push_str("sink(v59)\n");
    let sink = scan(&ctx, &file("a.py", &many));
    assert_eq!(sink.findings.len(), 1);
    assert_eq!(
        sink.warnings
            .iter()
            .filter(|w| w.code == "taint_cap")
            .count(),
        1
    );
}

#[test]
fn engine_depth_setting_limits_summaries() {
    let text = chain(4);
    let deep = scan(&context(None, Some(5)), &file("a.py", &text));
    assert_eq!(deep.findings.len(), 1);
    let shallow = scan(&context(None, Some(1)), &file("a.py", &text));
    assert!(shallow.findings.is_empty());
}
