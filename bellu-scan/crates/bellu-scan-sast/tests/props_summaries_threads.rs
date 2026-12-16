//! Feature: sast-summaries-once, Property 4: Deterministic across thread
//! counts. For any generated target, the level-ordered summary pass reports
//! identical findings (with traces) and warnings, in the same order, for 1, 2
//! and all available worker threads.
//!
//! Generators follow tests/props_cross_threads.rs and tests/props_prefilter.rs,
//! extended to several functions per module so targets contain same-file
//! calls, self-recursion, cross-file cycles and multi-file chains, which put
//! several SCCs on the same level.
use std::collections::BTreeSet;
use std::fs;
use std::path::PathBuf;
use std::sync::Arc;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::time::{Duration, Instant};

use bellu_scan_config::Settings;
use bellu_scan_core::{
    ArtifactStore, Budget, BufferSink, Engine, Interest, NetPolicy, ScanContext,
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
        "bellu-scan-sum-threads-{tag}-{}-{}",
        std::process::id(),
        N.fetch_add(1, Ordering::Relaxed)
    ));
    fs::create_dir_all(&dir).unwrap();
    dir
}

fn context(root: PathBuf, rules_dir: PathBuf) -> ScanContext {
    let pack = RulePack::load(&LoadOptions {
        skip_builtin: true,
        user_dir: Some(rules_dir),
        ..LoadOptions::default()
    })
    .unwrap_or_else(|e| panic!("{e}"));
    let selected: BTreeSet<String> = pack.rules().iter().map(|r| r.meta.id.clone()).collect();
    ScanContext {
        walk: Default::default(),
        progress: None,
        settings: Arc::new(Settings::defaults(None)),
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

/// One generated function `f{i}_{k}(x)` in module `m{i}`.
#[derive(Debug, Clone)]
struct Func {
    /// 0: sink(x), 1: sink(clean(x)), 2: only forwards to callees,
    /// 3: sink2(x), 4: returns src() instead of x, 5: returns callee result.
    kind: u8,
    /// `(module, function)` pairs, taken modulo the counts. Same-module pairs
    /// are same-file calls (including self-recursion); others are imports.
    callees: Vec<(usize, usize)>,
}

/// One generated module `m{i}`.
#[derive(Debug, Clone)]
struct Module {
    funcs: Vec<Func>,
    /// Top-level calls `f_j_k(src())` or `sink(f_j_k(src()))`.
    entries: Vec<(bool, usize, usize)>,
}

#[derive(Debug, Clone, Copy)]
enum Lang {
    Python,
    Js,
}

fn render(lang: Lang, i: usize, mods: &[Module]) -> (String, String) {
    let n = mods.len();
    let m = &mods[i];
    let pick = |(j, k): (usize, usize)| {
        let j = j % n;
        (j, k % mods[j].funcs.len())
    };
    let name = |(j, k): (usize, usize)| format!("f{j}_{k}");
    let entries: Vec<(bool, (usize, usize))> = m
        .entries
        .iter()
        .map(|&(w, j, k)| (w, pick((j, k))))
        .collect();
    let mut imports: BTreeSet<(usize, usize)> = BTreeSet::new();
    let bodies: Vec<Vec<(usize, usize)>> = m
        .funcs
        .iter()
        .map(|f| {
            let cs: BTreeSet<(usize, usize)> = f.callees.iter().map(|&c| pick(c)).collect();
            cs.into_iter().collect()
        })
        .collect();
    for c in bodies
        .iter()
        .flatten()
        .chain(entries.iter().map(|(_, c)| c))
    {
        if c.0 != i {
            imports.insert(*c);
        }
    }
    let (ind, semi) = match lang {
        Lang::Python => ("    ", ""),
        Lang::Js => ("  ", ";"),
    };
    let mut s = String::new();
    for &(j, k) in &imports {
        match lang {
            Lang::Python => s += &format!("from pkg.m{j} import f{j}_{k}\n"),
            Lang::Js => s += &format!("import {{ f{j}_{k} }} from './m{j}';\n"),
        }
    }
    for (k, f) in m.funcs.iter().enumerate() {
        match lang {
            Lang::Python => s += &format!("def f{i}_{k}(x):\n"),
            Lang::Js => s += &format!("export function f{i}_{k}(x) {{\n"),
        }
        match f.kind {
            0 => s += &format!("{ind}sink(x){semi}\n"),
            1 => s += &format!("{ind}sink(clean(x)){semi}\n"),
            3 => s += &format!("{ind}sink2(x){semi}\n"),
            _ => {}
        }
        for c in &bodies[k] {
            s += &format!("{ind}{}(x){semi}\n", name(*c));
        }
        let ret = match (f.kind, bodies[k].first()) {
            (4, _) => "src()".to_string(),
            (5, Some(c)) => format!("{}(x)", name(*c)),
            _ => "x".to_string(),
        };
        s += &format!("{ind}return {ret}{semi}\n");
        if let Lang::Js = lang {
            s += "}\n";
        }
    }
    for (wrap, c) in entries {
        if wrap {
            s += &format!("sink({}(src())){semi}\n", name(c));
        } else {
            s += &format!("{}(src()){semi}\n", name(c));
        }
    }
    match lang {
        Lang::Python => (format!("pkg/m{i}.py"), s),
        Lang::Js => (format!("src/m{i}.js"), s),
    }
}

fn target() -> impl Strategy<Value = Vec<(String, String)>> {
    let func = (0u8..6, prop::collection::vec((0usize..8, 0usize..3), 0..3))
        .prop_map(|(kind, callees)| Func { kind, callees });
    let module = (
        prop::collection::vec(func, 1..=3),
        prop::collection::vec((any::<bool>(), 0usize..8, 0usize..3), 0..2),
    )
        .prop_map(|(funcs, entries)| Module { funcs, entries });
    (
        prop_oneof![Just(Lang::Python), Just(Lang::Js)],
        prop::collection::vec(module, 2..=6),
    )
        .prop_map(|(lang, mods)| (0..mods.len()).map(|i| render(lang, i, &mods)).collect())
}

/// Stable text of everything `finish_with` reports, in reported order.
fn run_threads(
    ctx: &ScanContext,
    root: &std::path::Path,
    files: &[(String, String)],
    threads: usize,
) -> String {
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
    test_hooks::finish_with(&engine, ctx, &mut sink, threads, &clock);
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

proptest! {
    // Feature: sast-summaries-once, Property 4: Deterministic across thread counts
    // **Validates: Requirements 3.7, 3.8**
    #![proptest_config(ProptestConfig::with_cases(100))]
    #[test]
    fn summaries_identical_for_every_thread_count(files in target()) {
        let root = temp_dir("target");
        let rules_dir = temp_dir("rules");
        fs::write(rules_dir.join("cross.yml"), rule("code.test.cross", "sink")).unwrap();
        fs::write(rules_dir.join("other.yml"), rule("code.test.other", "sink2")).unwrap();
        for (path, text) in &files {
            let abs = root.join(path);
            fs::create_dir_all(abs.parent().unwrap()).unwrap();
            fs::write(&abs, text).unwrap();
        }
        let ctx = context(root.clone(), rules_dir.clone());
        let max = std::thread::available_parallelism().map(|n| n.get()).unwrap_or(1);
        let counts: BTreeSet<usize> = [1, 2, max].into_iter().collect();
        let mut failure = None;
        let expected = run_threads(&ctx, &root, &files, 1);
        for t in counts.into_iter().filter(|t| *t != 1) {
            let got = run_threads(&ctx, &root, &files, t);
            if got != expected {
                failure = Some((t, got));
                break;
            }
        }
        let _ = fs::remove_dir_all(&root);
        let _ = fs::remove_dir_all(&rules_dir);
        if let Some((t, got)) = failure {
            prop_assert!(false, "threads={t} differs\n--- 1 thread\n{expected}\n--- {t} threads\n{got}");
        }
    }
}
