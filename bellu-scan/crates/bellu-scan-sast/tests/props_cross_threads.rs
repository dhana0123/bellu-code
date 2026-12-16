//! Feature: sast-cross-file-speed, Property 1: Deterministic output across
//! thread counts. The cross-file pass gives identical findings, findings
//! order and warnings for every worker count when the budget does not expire.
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

fn rule() -> String {
    format!(
        "id: code.test.cross\ntitle: cross\nlanguages: {LANGS}\nmessage: tainted value reaches sink\nseverity: high\ncwe: [CWE-78]\nowasp: [A03:2021]\nauthor: t\nsource: bellu-code-team\ntaint:\n  sources: [ {{ call: src }} ]\n  sinks: [ {{ call: sink, arg: 0 }} ]\n  sanitizers: [ {{ call: clean }} ]\nexamples:\n  positive: [\"sink(src())\\n\"]\n  negative: [\"sink('a')\\n\"]\n"
    )
}

fn temp_dir(tag: &str) -> PathBuf {
    static N: AtomicUsize = AtomicUsize::new(0);
    let dir = std::env::temp_dir().join(format!(
        "bellu-scan-threads-{tag}-{}-{}",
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

/// One generated module `m{i}` defining `f{i}(x)`.
#[derive(Debug, Clone)]
struct Module {
    /// 0: sink(x), 1: sink(clean(x)), 2: only forwards to callees.
    kind: u8,
    /// Indices (taken modulo the module count) of called functions.
    callees: Vec<usize>,
    /// Top-level call `f_j(src())`.
    entry: Option<usize>,
}

#[derive(Debug, Clone, Copy)]
enum Lang {
    Python,
    Js,
}

fn render(lang: Lang, i: usize, m: &Module, n: usize) -> (String, String) {
    let callees: BTreeSet<usize> = m
        .callees
        .iter()
        .map(|c| c % n)
        .filter(|c| *c != i)
        .collect();
    let entry = m.entry.map(|e| e % n).filter(|e| *e != i);
    let imports: BTreeSet<usize> = callees.iter().copied().chain(entry).collect();
    let mut s = String::new();
    match lang {
        Lang::Python => {
            for j in &imports {
                s += &format!("from pkg.m{j} import f{j}\n");
            }
            s += &format!("def f{i}(x):\n");
            match m.kind {
                0 => s += "    sink(x)\n",
                1 => s += "    sink(clean(x))\n",
                _ => {}
            }
            for c in &callees {
                s += &format!("    f{c}(x)\n");
            }
            s += "    return x\n";
            if let Some(e) = entry {
                s += &format!("f{e}(src())\n");
            }
            (format!("pkg/m{i}.py"), s)
        }
        Lang::Js => {
            for j in &imports {
                s += &format!("import {{ f{j} }} from './m{j}';\n");
            }
            s += &format!("export function f{i}(x) {{\n");
            match m.kind {
                0 => s += "  sink(x);\n",
                1 => s += "  sink(clean(x));\n",
                _ => {}
            }
            for c in &callees {
                s += &format!("  f{c}(x);\n");
            }
            s += "  return x;\n}\n";
            if let Some(e) = entry {
                s += &format!("f{e}(src());\n");
            }
            (format!("src/m{i}.js"), s)
        }
    }
}

fn target() -> impl Strategy<Value = Vec<(String, String)>> {
    let module = (
        0u8..3,
        prop::collection::vec(0usize..8, 0..3),
        prop::option::of(0usize..8),
    )
        .prop_map(|(kind, callees, entry)| Module {
            kind,
            callees,
            entry,
        });
    (
        prop_oneof![Just(Lang::Python), Just(Lang::Js)],
        prop::collection::vec(module, 2..=6),
    )
        .prop_map(|(lang, mods)| {
            let n = mods.len();
            mods.iter()
                .enumerate()
                .map(|(i, m)| render(lang, i, m, n))
                .collect()
        })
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
    // Feature: sast-cross-file-speed, Property 1: Deterministic output across thread counts
    // **Validates: Requirements 1.2**
    #![proptest_config(ProptestConfig::with_cases(100))]
    #[test]
    fn output_is_identical_for_every_thread_count(files in target()) {
        let root = temp_dir("target");
        let rules_dir = temp_dir("rules");
        fs::write(rules_dir.join("cross.yml"), rule()).unwrap();
        for (path, text) in &files {
            let abs = root.join(path);
            fs::create_dir_all(abs.parent().unwrap()).unwrap();
            fs::write(&abs, text).unwrap();
        }
        let ctx = context(root.clone(), rules_dir.clone());
        let max = std::thread::available_parallelism().map(|n| n.get()).unwrap_or(1);
        // Capped at 8 workers to bound the test time.
        let counts: BTreeSet<usize> = (1..=max.min(8)).chain([max.min(8)]).collect();
        let mut counts = counts.into_iter();
        let first = counts.next().unwrap();
        let expected = run_threads(&ctx, &root, &files, first);
        let mut failure = None;
        for t in counts {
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
