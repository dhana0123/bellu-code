//! Feature: sast-summaries-once, Property 1: Same findings as Reference_Mode.
//! For any generated target and any `taint_depth` in 0..=5, the level-ordered
//! summaries pass (`finish_with`) reports the same findings, traces and
//! warnings, in the same order, as `finish_reference`.
//!
//! Generated modules define several functions each, so targets mix chains
//! across files, same-file chains, cycles and self-calls, sanitizers, values
//! returned through callees, and (Python) local functions shadowing an
//! import. Generators follow tests/props_cross_rounds.rs,
//! tests/props_prefilter.rs and tests/cross_levels.rs.
use std::collections::BTreeSet;
use std::fs;
use std::path::{Path, PathBuf};
use std::sync::Arc;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::time::{Duration, Instant};

use bellu_scan_config::Settings;
use bellu_scan_core::{
    ArtifactStore, Budget, BufferSink, Engine, Interest, NetPolicy, ScanContext, Sink,
};
use bellu_scan_finding::{Details, RelPath};
use bellu_scan_rules::{LoadOptions, RulePack};
use bellu_scan_sast::{SastEngine, test_hooks};
use bellu_scan_walker::{FileInput, FileMeta};
use proptest::prelude::*;

const LANGS: &str = "[python, javascript, typescript]";

/// A taint rule from `src()` to `sink_name(arg 0)`, sanitized by `clean`.
fn rule(id: &str, sink_name: &str) -> String {
    format!(
        "id: {id}\ntitle: cross\nlanguages: {LANGS}\nmessage: tainted value reaches sink\nseverity: high\ncwe: [CWE-78]\nowasp: [A03:2021]\nauthor: t\nsource: bellu-code-team\ntaint:\n  sources: [ {{ call: src }} ]\n  sinks: [ {{ call: {sink_name}, arg: 0 }} ]\n  sanitizers: [ {{ call: clean }} ]\nexamples:\n  positive: [\"{sink_name}(src())\\n\"]\n  negative: [\"{sink_name}('a')\\n\"]\n"
    )
}

fn temp_dir(tag: &str) -> PathBuf {
    static N: AtomicUsize = AtomicUsize::new(0);
    let dir = std::env::temp_dir().join(format!(
        "bellu-scan-summaries-{tag}-{}-{}",
        std::process::id(),
        N.fetch_add(1, Ordering::Relaxed)
    ));
    fs::create_dir_all(&dir).unwrap();
    dir
}

fn context(root: PathBuf, rules_dir: PathBuf, depth: u32) -> ScanContext {
    let pack = RulePack::load(&LoadOptions {
        skip_builtin: true,
        user_dir: Some(rules_dir),
        ..LoadOptions::default()
    })
    .unwrap_or_else(|e| panic!("{e}"));
    let selected: BTreeSet<String> = pack.rules().iter().map(|r| r.meta.id.clone()).collect();
    let mut settings = Settings::defaults(None);
    settings.limits.taint_depth = depth;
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
        target_root: root,
    }
}

#[derive(Debug, Clone, Copy)]
enum Lang {
    Python,
    Js,
}

/// How a function uses one callee `g`.
#[derive(Debug, Clone, Copy)]
enum Use {
    /// `g(x)`
    Stmt,
    /// `x = g(x)`: the callee's return flows on.
    Assign,
    /// `sink(g(x))`
    Wrap,
}

/// A call to function `fn_` (modulo its count) of module `module` (modulo
/// the module count). The same module, the same function, and back edges
/// are all allowed, which gives same-file chains, self-calls and cycles.
#[derive(Debug, Clone, Copy)]
struct Call {
    module: usize,
    fn_: usize,
    how: Use,
}

#[derive(Debug, Clone)]
struct Func {
    /// 0: sink(x), 1: sink(clean(x)), 2: sink2(x), 3+: nothing.
    body: u8,
    calls: Vec<Call>,
    /// 0: x, 1: src(), 2: clean(x).
    ret: u8,
}

/// Code outside the module's functions that starts a flow.
#[derive(Debug, Clone, Copy)]
enum Entry {
    /// Top level `g(src())`.
    Call(Call),
    /// Top level `sink(g(src()))`.
    Wrap(Call),
    /// `def go(): sink(g(src()))`.
    Go(Call),
}

#[derive(Debug, Clone)]
struct Module {
    funcs: Vec<Func>,
    entry: Option<Entry>,
    /// Python only: import `f{j}_0` from module `j` and also define a local
    /// `f{j}_0` (sanitizing when the flag is set), called from `shadow_go`.
    shadow: Option<(usize, bool)>,
}

fn name(module: usize, f: usize) -> String {
    format!("f{module}_{f}")
}

/// Resolves a call against the generated module sizes.
fn resolve(c: Call, sizes: &[usize]) -> (usize, usize) {
    let m = c.module % sizes.len();
    (m, c.fn_ % sizes[m])
}

fn render(lang: Lang, i: usize, m: &Module, sizes: &[usize]) -> (String, String) {
    let n = sizes.len();
    let mut imports: BTreeSet<(usize, usize)> = BTreeSet::new();
    let mut want = |c: Call| {
        let (tm, tf) = resolve(c, sizes);
        if tm != i {
            imports.insert((tm, tf));
        }
        name(tm, tf)
    };
    let funcs: Vec<(Vec<(String, Use)>, &Func)> = m
        .funcs
        .iter()
        .map(|f| (f.calls.iter().map(|c| (want(*c), c.how)).collect(), f))
        .collect();
    let entry = m.entry.map(|e| match e {
        Entry::Call(c) => format!("{}(src())", want(c)),
        Entry::Wrap(c) => format!("sink({}(src()))", want(c)),
        Entry::Go(c) => format!("go:sink({}(src()))", want(c)),
    });
    let shadow = match lang {
        Lang::Python => m
            .shadow
            .map(|(j, clean)| (j % n, clean))
            .filter(|(j, _)| *j != i),
        Lang::Js => None,
    };
    if let Some((j, _)) = shadow {
        imports.insert((j, 0));
    }
    let body = |b: u8| match b {
        0 => Some("sink(x)"),
        1 => Some("sink(clean(x))"),
        2 => Some("sink2(x)"),
        _ => None,
    };
    let ret = |r: u8| match r {
        1 => "src()",
        2 => "clean(x)",
        _ => "x",
    };
    let call = |g: &str, how: Use| match how {
        Use::Stmt => format!("{g}(x)"),
        Use::Assign => format!("x = {g}(x)"),
        Use::Wrap => format!("sink({g}(x))"),
    };
    let mut s = String::new();
    match lang {
        Lang::Python => {
            for (tm, tf) in &imports {
                s += &format!("from pkg.m{tm} import {}\n", name(*tm, *tf));
            }
            if let Some((j, clean)) = shadow {
                let r = if clean { "clean(x)" } else { "x" };
                s += &format!("def {}(x):\n    return {r}\n", name(j, 0));
                s += &format!("def shadow_go():\n    sink({}(src()))\n", name(j, 0));
            }
            for (k, (calls, f)) in funcs.iter().enumerate() {
                s += &format!("def {}(x):\n", name(i, k));
                if let Some(b) = body(f.body) {
                    s += &format!("    {b}\n");
                }
                for (g, how) in calls {
                    s += &format!("    {}\n", call(g, *how));
                }
                s += &format!("    return {}\n", ret(f.ret));
            }
            match entry {
                Some(e) if e.starts_with("go:") => {
                    s += &format!("def go():\n    {}\n", &e[3..]);
                }
                Some(e) => s += &format!("{e}\n"),
                None => {}
            }
            (format!("pkg/m{i}.py"), s)
        }
        Lang::Js => {
            for (tm, tf) in &imports {
                s += &format!("import {{ {} }} from './m{tm}';\n", name(*tm, *tf));
            }
            for (k, (calls, f)) in funcs.iter().enumerate() {
                s += &format!("export function {}(x) {{\n", name(i, k));
                if let Some(b) = body(f.body) {
                    s += &format!("  {b};\n");
                }
                for (g, how) in calls {
                    s += &format!("  {};\n", call(g, *how));
                }
                s += &format!("  return {};\n}}\n", ret(f.ret));
            }
            match entry {
                Some(e) if e.starts_with("go:") => {
                    s += &format!("function go() {{\n  {};\n}}\n", &e[3..]);
                }
                Some(e) => s += &format!("{e};\n"),
                None => {}
            }
            (format!("src/m{i}.js"), s)
        }
    }
}

fn target() -> impl Strategy<Value = Vec<(String, String)>> {
    let how = prop_oneof![Just(Use::Stmt), Just(Use::Assign), Just(Use::Wrap)];
    let call = (0usize..6, 0usize..3, how).prop_map(|(module, fn_, how)| Call { module, fn_, how });
    let func = (0u8..5, prop::collection::vec(call.clone(), 0..3), 0u8..3)
        .prop_map(|(body, calls, ret)| Func { body, calls, ret });
    let entry = prop::option::of(prop_oneof![
        call.clone().prop_map(Entry::Call),
        call.clone().prop_map(Entry::Wrap),
        call.prop_map(Entry::Go),
    ]);
    let shadow = prop::option::weighted(0.2, (0usize..6, any::<bool>()));
    let module =
        (prop::collection::vec(func, 1..=3), entry, shadow).prop_map(|(funcs, entry, shadow)| {
            Module {
                funcs,
                entry,
                shadow,
            }
        });
    (
        prop_oneof![Just(Lang::Python), Just(Lang::Js)],
        prop::collection::vec(module, 2..=5),
    )
        .prop_map(|(lang, mods)| {
            let sizes: Vec<usize> = mods.iter().map(|m| m.funcs.len()).collect();
            mods.iter()
                .enumerate()
                .map(|(i, m)| render(lang, i, m, &sizes))
                .collect()
        })
}

type Finish = fn(&SastEngine, &ScanContext, &mut dyn Sink, usize, &(dyn Fn() -> Instant + Sync));

/// Stable text of everything `finish` reports, in reported order.
fn run(ctx: &ScanContext, root: &Path, files: &[(String, String)], finish: Finish) -> String {
    let engine = SastEngine::new();
    engine.prepare(ctx).unwrap();
    let mut per = BufferSink::default();
    for (path, text) in files {
        let input = FileInput {
            meta: FileMeta {
                path: RelPath::parse(path).unwrap(),
                size: text.len() as u64,
                binary: false,
                minified: false,
                vendored: false,
                generated: false,
            },
            abs_path: root.join(path),
            content: Arc::from(text.as_bytes()),
        };
        if engine.wants(&input.meta) == Interest::Skip {
            continue;
        }
        engine
            .scan_file(ctx, &input, &Budget::new(Duration::from_secs(60)), &mut per)
            .unwrap();
    }
    let base = Instant::now();
    let clock = move || base;
    let mut sink = BufferSink::default();
    finish(&engine, ctx, &mut sink, 2, &clock);
    let mut out = String::new();
    for f in &sink.findings {
        let f = &f.finding;
        out += &format!(
            "F {} {} {} {:?}\n",
            f.rule_id(),
            f.file().as_str(),
            f.start_line(),
            f.evidence()
        );
        if let Details::Code(d) = f.details() {
            for t in &d.trace {
                out += &format!("  T {} {} {:?}\n", t.file.as_str(), t.line, t.step);
            }
        }
    }
    for w in &sink.warnings {
        out += &format!("W {} {:?} {:?} {}\n", w.code, w.file, w.rule_id, w.message);
    }
    out
}

fn listing(files: &[(String, String)]) -> String {
    files.iter().map(|(p, t)| format!("=== {p}\n{t}")).collect()
}

proptest! {
    // Feature: sast-summaries-once, Property 1: Same findings as Reference_Mode
    // **Validates: Requirements 3.5, 3.6**
    #![proptest_config(ProptestConfig::with_cases(100))]
    #[test]
    fn summaries_match_reference_mode(files in target(), depth in 0u32..=5) {
        let root = temp_dir("target");
        let rules_dir = temp_dir("rules");
        fs::write(rules_dir.join("cross.yml"), rule("code.test.cross", "sink")).unwrap();
        fs::write(rules_dir.join("other.yml"), rule("code.test.other", "sink2")).unwrap();
        for (path, text) in &files {
            let abs = root.join(path);
            fs::create_dir_all(abs.parent().unwrap()).unwrap();
            fs::write(&abs, text).unwrap();
        }
        let ctx = context(root.clone(), rules_dir.clone(), depth);
        let summaries = run(&ctx, &root, &files, test_hooks::finish_with);
        let reference = run(&ctx, &root, &files, test_hooks::finish_reference);
        let _ = fs::remove_dir_all(&root);
        let _ = fs::remove_dir_all(&rules_dir);
        prop_assert!(
            summaries == reference,
            "depth {depth}\n{}\n--- summaries\n{summaries}\n--- reference\n{reference}",
            listing(&files)
        );
    }
}
