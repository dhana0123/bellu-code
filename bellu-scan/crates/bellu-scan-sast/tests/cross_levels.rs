//! The level-ordered summaries pass (sast-summaries-once, task 3.4): it
//! reports the findings and traces of Reference_Mode (`finish_reference`) on
//! shapes the Round path handles in a particular way, and its counters show
//! each node analyzed once per distinct input. Fixtures are written by the
//! Bellu Code team (Req 43.14).
//!
//! The counters hook keeps the latest pass of the process, so the tests of
//! this binary run one at a time.
use std::collections::BTreeSet;
use std::fs;
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};

use bellu_scan_cache::{Cache, CacheOptions};
use bellu_scan_config::{CrossEngine, Settings};
use bellu_scan_core::{
    ArtifactStore, Budget, BufferSink, Engine, Interest, NetPolicy, ScanContext,
};
use bellu_scan_finding::{Details, RelPath};
use bellu_scan_rules::{LoadOptions, RulePack};
use bellu_scan_sast::{SastEngine, test_hooks};
use bellu_scan_walker::{FileInput, FileMeta};

const RULE: &str = "id: code.test.cross\ntitle: cross\nlanguages: [python, javascript]\nmessage: tainted value reaches sink\nseverity: high\ncwe: [CWE-78]\nowasp: [A03:2021]\nauthor: t\nsource: bellu-code-team\ntaint:\n  sources: [ { call: src } ]\n  sinks: [ { call: sink, arg: 0 } ]\n  sanitizers: [ { call: clean } ]\nexamples:\n  positive: [\"sink(src())\\n\"]\n  negative: [\"sink('a')\\n\"]\n";

static SERIAL: Mutex<()> = Mutex::new(());

fn temp_dir(tag: &str) -> PathBuf {
    static N: AtomicUsize = AtomicUsize::new(0);
    let dir = std::env::temp_dir().join(format!(
        "bellu-scan-levels-{tag}-{}-{}",
        std::process::id(),
        N.fetch_add(1, Ordering::Relaxed)
    ));
    fs::create_dir_all(&dir).unwrap();
    dir
}

fn context(root: &Path, depth: u32, cache: Option<Arc<Cache>>) -> ScanContext {
    let rules = temp_dir("rules");
    fs::write(rules.join("cross.yml"), RULE).unwrap();
    let pack = RulePack::load(&LoadOptions {
        skip_builtin: true,
        user_dir: Some(rules),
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
        cache,
        artifacts: Arc::new(ArtifactStore::default()),
        net: NetPolicy {
            offline: true,
            proxy_unix: None,
        },
        target_root: root.to_path_buf(),
    }
}

#[derive(Clone, Copy)]
enum Mode {
    Summaries(usize),
    Reference,
    /// `finish_with` with `limits.cross_file_engine: reference`.
    ReferenceSetting,
}

/// Findings with traces and warnings of one cross-file pass, as text.
fn scan(root: &Path, files: &[(&str, &str)], depth: u32, mode: Mode) -> String {
    scan_with(root, files, depth, mode, None)
}

fn scan_with(
    root: &Path,
    files: &[(&str, &str)],
    depth: u32,
    mode: Mode,
    cache: Option<Arc<Cache>>,
) -> String {
    let mut ctx = context(root, depth, cache);
    if matches!(mode, Mode::ReferenceSetting) {
        let mut settings = (*ctx.settings).clone();
        settings.limits.cross_file_engine = CrossEngine::Reference;
        ctx.settings = Arc::new(settings);
    }
    let engine = SastEngine::new();
    engine.prepare(&ctx).unwrap();
    let mut per = BufferSink::default();
    for (path, text) in files {
        let abs = root.join(path);
        fs::create_dir_all(abs.parent().unwrap()).unwrap();
        fs::write(&abs, text).unwrap();
        let input = FileInput {
            meta: FileMeta {
                path: RelPath::parse(path).unwrap(),
                size: text.len() as u64,
                binary: false,
                minified: false,
                vendored: false,
                generated: false,
            },
            abs_path: abs,
            content: Arc::from(text.as_bytes()),
        };
        if engine.wants(&input.meta) == Interest::Skip {
            continue;
        }
        engine
            .scan_file(
                &ctx,
                &input,
                &Budget::new(Duration::from_secs(60)),
                &mut per,
            )
            .unwrap();
    }
    let base = Instant::now();
    let clock = move || base;
    let mut sink = BufferSink::default();
    match mode {
        Mode::Summaries(t) => test_hooks::finish_with(&engine, &ctx, &mut sink, t, &clock),
        Mode::Reference => test_hooks::finish_reference(&engine, &ctx, &mut sink, 1, &clock),
        Mode::ReferenceSetting => test_hooks::finish_with(&engine, &ctx, &mut sink, 1, &clock),
    }
    let mut out = String::new();
    for f in &sink.findings {
        let f = &f.finding;
        out += &format!("F {} {}\n", f.file().as_str(), f.start_line());
        if let Details::Code(d) = f.details() {
            for t in &d.trace {
                out += &format!("  T {} {} {:?}\n", t.file.as_str(), t.line, t.step);
            }
        }
    }
    for w in &sink.warnings {
        out += &format!("W {} {}\n", w.code, w.message);
    }
    out
}

/// Scans `files` in Reference_Mode and with the summaries pass on 1 and 2
/// threads; all three must agree. Returns the Reference_Mode text.
fn agree(files: &[(&str, &str)], depth: u32) -> String {
    let _serial = SERIAL.lock().unwrap_or_else(|e| e.into_inner());
    let root = temp_dir("t");
    let reference = scan(&root, files, depth, Mode::Reference);
    for t in [1, 2] {
        let got = scan(&root, files, depth, Mode::Summaries(t));
        assert_eq!(got, reference, "threads {t}, depth {depth}");
    }
    let _ = fs::remove_dir_all(&root);
    reference
}

#[test]
fn a_sanitizer_two_files_down_is_merged_like_the_reference() {
    // Round 0 sees `g` as an unknown call, so `f` passes its argument
    // through; the exports keep that from every Round.
    let files = [
        (
            "a.py",
            "from b import f\nfrom d import out\nout(f(src()))\n",
        ),
        ("b.py", "from c import g\ndef f(x):\n    return g(x)\n"),
        ("c.py", "def g(x):\n    return clean(x)\n"),
        ("d.py", "def out(v):\n    sink(v)\n"),
    ];
    let r = agree(&files, 5);
    assert!(r.contains("F d.py 2"), "{r}");
}

#[test]
fn same_file_chains_follow_the_intra_file_rounds_at_every_depth() {
    let files = [
        ("main.py", "from helpers import a\na(src())\n"),
        (
            "helpers.py",
            "def c(x):\n    sink(x)\ndef b(x):\n    c(x)\ndef a(x):\n    b(x)\n",
        ),
    ];
    for depth in 0..=3 {
        agree(&files, depth);
    }
    assert!(agree(&files, 3).contains("F helpers.py 2"));
}

#[test]
fn cycles_across_files_and_self_calls_agree() {
    let files = [
        (
            "a.py",
            "from b import g\ndef f(x):\n    g(x)\n    return x\nf(src())\n",
        ),
        (
            "b.py",
            "from a import f\ndef g(y):\n    f(y)\n    sink(y)\ndef h(z):\n    h(z)\n    return z\n",
        ),
        ("c.py", "from b import h\nsink(h(src()))\n"),
    ];
    let r = agree(&files, 5);
    assert!(r.contains("F b.py 4"), "{r}");
    let _serial = SERIAL.lock().unwrap_or_else(|e| e.into_inner());
    let root = temp_dir("cyc");
    scan(&root, &files, 5, Mode::Summaries(1));
    let _ = fs::remove_dir_all(&root);
    let s = test_hooks::cross_stats();
    // {a.f, b.g} and {b.h}.
    assert_eq!(s.scc_fixpoints, 2, "{s:?}");
}

#[test]
fn the_reference_setting_runs_reference_mode() {
    // Req 7.2: `limits.cross_file_engine: reference` makes `finish_with`
    // take the Reference_Mode path, so no SCC fixpoint runs.
    let files = [
        (
            "a.py",
            "from b import g\ndef f(x):\n    g(x)\n    return x\nf(src())\n",
        ),
        (
            "b.py",
            "from a import f\ndef g(y):\n    f(y)\n    sink(y)\ndef h(z):\n    h(z)\n    return z\n",
        ),
        ("c.py", "from b import h\nsink(h(src()))\n"),
    ];
    let _serial = SERIAL.lock().unwrap_or_else(|e| e.into_inner());
    let root = temp_dir("setting");
    let reference = scan(&root, &files, 5, Mode::Reference);
    let got = scan(&root, &files, 5, Mode::ReferenceSetting);
    assert_eq!(test_hooks::cross_stats().scc_fixpoints, 0);
    let _ = fs::remove_dir_all(&root);
    assert_eq!(got, reference);
    assert!(got.contains("F b.py 4"), "{got}");
}

#[test]
fn a_local_function_shadowing_an_import_agrees() {
    // Until the local `run` has a summary, the call falls back to the
    // imported one.
    let files = [
        (
            "main.py",
            "from helpers import run\ndef run(x):\n    return clean(x)\ndef go():\n    sink(run(src()))\n",
        ),
        ("helpers.py", "def run(x):\n    return x\n"),
    ];
    for depth in [0, 1, 5] {
        agree(&files, depth);
    }
}

#[test]
fn javascript_modules_agree() {
    let files = [
        (
            "src/a.js",
            "import { f } from './b';\nfunction go() {\n  sink(f(src()));\n}\n",
        ),
        (
            "src/b.js",
            "import { g } from './c';\nexport function f(x) {\n  return g(x);\n}\n",
        ),
        (
            "src/c.js",
            "export function g(x) {\n  sink(x);\n  return x;\n}\n",
        ),
    ];
    let r = agree(&files, 5);
    assert!(r.contains("F src/c.js 2"), "{r}");
}

#[test]
fn each_node_is_analyzed_once_per_distinct_input() {
    let _serial = SERIAL.lock().unwrap_or_else(|e| e.into_inner());
    let files = [
        (
            "app/m0.py",
            "from app.m1 import g1\n\ndef start():\n    g1(src())\n",
        ),
        (
            "app/m1.py",
            "from app.m2 import g2\n\ndef g1(x):\n    g2(x)\n",
        ),
        ("app/m2.py", "def g2(x):\n    sink(x)\n"),
    ];
    let root = temp_dir("once");
    let out = scan(&root, &files, 5, Mode::Summaries(1));
    assert!(out.contains("F app/m2.py 2"), "{out}");
    let s = test_hooks::cross_stats();
    assert_eq!(s.functions, 3);
    // Top levels and g2 have no callee: once each (4). g1 reads g2: before
    // and after g2's export exists (2). start reads g1: absent, without and
    // with g1's sink (3).
    assert_eq!(s.analyses, 9, "{s:?}");
    assert_eq!((s.scc_fixpoints, s.fallback_files), (0, 0), "{s:?}");

    // A warm cache: every file is a Pass_1 hit whose entry holds its
    // outline, so the hits keep their function nodes (no whole-file
    // fallback), cross round 0 comes from the cache and the findings stay.
    let dir = temp_dir("cache");
    let cache = || Some(Arc::new(Cache::open(CacheOptions::new(&dir))));
    let cold = scan_with(&root, &files, 5, Mode::Summaries(1), cache());
    let warm = scan_with(&root, &files, 5, Mode::Summaries(2), cache());
    let s = test_hooks::cross_stats();
    assert_eq!(cold, out);
    assert_eq!(warm, out);
    assert_eq!((s.functions, s.fallback_files), (3, 0), "{s:?}");
    // Every node's inputs are those of the cold scan: three top levels and
    // three functions, one rule, all from the cache (task 4.2).
    assert_eq!((s.analyses, s.cache_reused), (0, 6), "{s:?}");
    let _ = fs::remove_dir_all(&root);
    let _ = fs::remove_dir_all(&dir);
}

#[test]
fn an_expired_budget_reports_a_subset_with_one_warning() {
    let _serial = SERIAL.lock().unwrap_or_else(|e| e.into_inner());
    let files = [
        ("a.py", "from b import mid\nmid(src())\n"),
        ("b.py", "from c import low\ndef mid(x):\n    low(x)\n"),
        ("c.py", "def low(y):\n    sink(y)\n"),
    ];
    let root = temp_dir("budget");
    let mut ctx = context(&root, 5, None);
    let mut settings = Settings::defaults(None);
    settings.limits.cross_file_budget = Some(Duration::from_secs(10));
    ctx.settings = Arc::new(settings);
    let engine = SastEngine::new();
    engine.prepare(&ctx).unwrap();
    let mut per = BufferSink::default();
    for (path, text) in files {
        let abs = root.join(path);
        fs::write(&abs, text).unwrap();
        let input = FileInput {
            meta: FileMeta {
                path: RelPath::parse(path).unwrap(),
                size: text.len() as u64,
                binary: false,
                minified: false,
                vendored: false,
                generated: false,
            },
            abs_path: abs,
            content: Arc::from(text.as_bytes()),
        };
        // `wants` records the file for the cross-file pass.
        assert_ne!(engine.wants(&input.meta), Interest::Skip);
        engine
            .scan_file(
                &ctx,
                &input,
                &Budget::new(Duration::from_secs(60)),
                &mut per,
            )
            .unwrap();
    }
    // Reads before the budget start: pass start, end of Pass_1, end of
    // linking, budget start. The check before the second level is past it.
    let base = Instant::now();
    let calls = AtomicUsize::new(0);
    let clock = move || {
        if calls.fetch_add(1, Ordering::Relaxed) < 5 {
            base
        } else {
            base + Duration::from_secs(3600)
        }
    };
    let mut sink = BufferSink::default();
    test_hooks::finish_with(&engine, &ctx, &mut sink, 1, &clock);
    let _ = fs::remove_dir_all(&root);
    assert!(sink.findings.is_empty(), "the importer a.py did not finish");
    let w: Vec<_> = sink
        .warnings
        .iter()
        .filter(|w| w.code == "cross_file_budget")
        .collect();
    assert_eq!(w.len(), 1, "{:?}", sink.warnings);
    assert!(w[0].message.contains("3 linked files"), "{}", w[0].message);
}

#[test]
fn a_warm_cycle_is_reused_whole_and_an_edit_inside_it_agrees() {
    let _serial = SERIAL.lock().unwrap_or_else(|e| e.into_inner());
    let mut files = vec![
        (
            "a.py",
            "from b import g\ndef f(x):\n    g(x)\n    return x\nf(src())\n",
        ),
        (
            "b.py",
            "from a import f\ndef g(y):\n    f(y)\n    sink(y)\ndef h(z):\n    h(z)\n    return z\n",
        ),
        ("c.py", "from b import h\nsink(h(src()))\n"),
    ];
    let root = temp_dir("warmcyc");
    let dir = temp_dir("cache");
    let cache = || Some(Arc::new(Cache::open(CacheOptions::new(&dir))));
    let reference = scan(&root, &files, 5, Mode::Reference);
    let cold = scan_with(&root, &files, 5, Mode::Summaries(2), cache());
    let warm = scan_with(&root, &files, 5, Mode::Summaries(2), cache());
    let s = test_hooks::cross_stats();
    assert_eq!(cold, reference);
    assert_eq!(warm, reference);
    assert_eq!((s.analyses, s.scc_fixpoints), (0, 0), "{s:?}");
    assert!(s.cache_reused > 0, "{s:?}");
    // The sink inside the cycle moves: the cycle and its callers run again.
    files[1].1 = "from a import f\ndef g(y):\n    f(y)\n    y = y\n    sink(y)\ndef h(z):\n    h(z)\n    return z\n";
    let reference = scan(&root, &files, 5, Mode::Reference);
    let warm = scan_with(&root, &files, 5, Mode::Summaries(1), cache());
    let s = test_hooks::cross_stats();
    assert_eq!(warm, reference);
    assert!(reference.contains("F b.py 5"), "{reference}");
    assert!(s.analyses > 0 && s.scc_fixpoints > 0, "{s:?}");
    let _ = fs::remove_dir_all(&root);
    let _ = fs::remove_dir_all(&dir);
}
