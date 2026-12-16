//! Feature: sast-summaries-once, Property 3: Acyclic functions are analyzed
//! once.
//!
//! How this test refines Property 3. The level-ordered pass computes, for
//! each Call_Graph node and rule, every value Reference_Mode gives it over
//! the schedule (cross round `k` in `0..=CROSS_ROUNDS` x intra-file round
//! `j`), and runs an analysis only when its inputs differ from those of an
//! earlier analysis of the same node (tests/cross_levels.rs,
//! `each_node_is_analyzed_once_per_distinct_input`). So "analyses ==
//! (function, rule) pairs" holds for nodes without callees only; a caller is
//! analyzed once per distinct set of callee exports it reads. On an acyclic
//! graph with cross-file calls only, the exports a node of height `h`
//! (longest call chain below it, leaves 0) reads change at most at rounds
//! `1..=h`, so it sees at most `min(h, CROSS_ROUNDS) + 1` distinct inputs.
//! The checked property is:
//!
//! - with the Rule_Prefilter off (every rule wanted for every node), each
//!   (node, rule) pair is analyzed at least once and
//!   `analyses <= sum over pairs of (min(h, CROSS_ROUNDS) + 1)`; when every
//!   node is a leaf or calls only leaves this is exact per node: a leaf
//!   once, a caller of leaves twice (before and after the exports exist);
//! - with the Rule_Prefilter on, `analyses` stays within the same bound.
//!
//! The work is thus linear in the pairs times a small chain factor, instead
//! of the whole-file Rounds of every dirty (file, rule) pair.
//!
//! Generated targets have one function `f{i}` per module that calls only
//! `f{c}` with `c > i` (acyclic), and optional top-level code calling one
//! other module's function. Generators follow tests/props_prefilter.rs.
//!
//! The counters hook keeps the latest pass of the process, so the tests of
//! this binary hold `SERIAL` while scanning and reading it.
use bellu_scan_config::Settings;
use bellu_scan_core::{
    ArtifactStore, Budget, BufferSink, Engine, Interest, NetPolicy, ScanContext, Sink,
};
use bellu_scan_finding::RelPath;
use bellu_scan_rules::{LoadOptions, RulePack};
use bellu_scan_sast::{SastEngine, test_hooks};
use bellu_scan_walker::{FileInput, FileMeta};
use proptest::prelude::*;
use std::collections::BTreeSet;
use std::fs;
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};
/// Cross rounds of the pass (`CROSS_ROUNDS` in src/engine.rs).
const CROSS_ROUNDS: usize = 5;
const LANGS: &str = "[python, javascript]";
static SERIAL: Mutex<()> = Mutex::new(());
fn rule(id: &str, sink_name: &str) -> String {
    format!(
        "id: {id}\ntitle: cross\nlanguages: {LANGS}\nmessage: tainted value reaches sink\nseverity: high\ncwe: [CWE-78]\nowasp: [A03:2021]\nauthor: t\nsource: bellu-code-team\ntaint:\n  sources: [ {{ call: src }} ]\n  sinks: [ {{ call: {sink_name}, arg: 0 }} ]\n  sanitizers: [ {{ call: clean }} ]\nexamples:\n  positive: [\"{sink_name}(src())\\n\"]\n  negative: [\"{sink_name}('a')\\n\"]\n"
    )
}
/// Two rules, both of the generated languages.
const NR: usize = 2;
fn temp_dir(tag: &str) -> PathBuf {
    static N: AtomicUsize = AtomicUsize::new(0);
    let dir = std::env::temp_dir().join(format!(
        "bellu-scan-once-{tag}-{}-{}",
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
    assert_eq!(selected.len(), NR);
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
/// One module `m{i}` defining `f{i}(x)`.
#[derive(Debug, Clone)]
struct Module {
    /// 0: sink(x), 1: sink2(x), 2: sink(clean(x)), 3: forwards only.
    kind: u8,
    /// Called functions; only those with a higher index are kept.
    callees: BTreeSet<usize>,
    /// Top-level `f{j}(src())`, kept when `j != i`.
    entry: Option<usize>,
}
#[derive(Debug, Clone, Copy)]
enum Lang {
    Python,
    Js,
}
/// A generated target and its expected counts.
#[derive(Debug)]
struct Target {
    files: Vec<(String, String)>,
    /// Functions of the Call_Graph (every file, linked or not).
    functions: usize,
    /// Call_Graph nodes in involved files: functions and top levels.
    nodes: usize,
    /// Sum over involved nodes of `min(height, CROSS_ROUNDS) + 1`.
    bound: usize,
}
fn render(lang: Lang, i: usize, m: &Module) -> (String, String) {
    let imports: BTreeSet<usize> = m.callees.iter().copied().chain(m.entry).collect();
    let body = match m.kind {
        0 => Some("sink(x)"),
        1 => Some("sink2(x)"),
        2 => Some("sink(clean(x))"),
        _ => None,
    };
    let mut s = String::new();
    match lang {
        Lang::Python => {
            for j in &imports {
                s += &format!("from pkg.m{j} import f{j}\n");
            }
            s += &format!("def f{i}(x):\n");
            if let Some(b) = body {
                s += &format!("    {b}\n");
            }
            for c in &m.callees {
                s += &format!("    f{c}(x)\n");
            }
            s += "    return x\n";
            if let Some(j) = m.entry {
                s += &format!("f{j}(src())\n");
            }
            (format!("pkg/m{i}.py"), s)
        }
        Lang::Js => {
            for j in &imports {
                s += &format!("import {{ f{j} }} from './m{j}';\n");
            }
            s += &format!("export function f{i}(x) {{\n");
            if let Some(b) = body {
                s += &format!("  {b};\n");
            }
            for c in &m.callees {
                s += &format!("  f{c}(x);\n");
            }
            s += "  return x;\n}\n";
            if let Some(j) = m.entry {
                s += &format!("f{j}(src());\n");
            }
            (format!("src/m{i}.js"), s)
        }
    }
}
/// Normalizes the modules (acyclic calls, no self entry) and computes the
/// expected counts.
fn build(lang: Lang, mut mods: Vec<Module>) -> Target {
    let n = mods.len();
    for (i, m) in mods.iter_mut().enumerate() {
        m.callees = m.callees.iter().map(|c| c % n).filter(|&c| c > i).collect();
        m.entry = m.entry.map(|j| j % n).filter(|&j| j != i);
    }
    // Involved files: importers and the files they call into.
    let mut involved = BTreeSet::new();
    for (i, m) in mods.iter().enumerate() {
        if !m.callees.is_empty() || m.entry.is_some() {
            involved.insert(i);
            involved.extend(m.callees.iter().copied());
            involved.extend(m.entry);
        }
    }
    // Heights, callees first (they have higher indices).
    let mut height = vec![0usize; n];
    for i in (0..n).rev() {
        height[i] = mods[i]
            .callees
            .iter()
            .map(|&c| height[c] + 1)
            .max()
            .unwrap_or(0);
    }
    let per = |h: usize| h.min(CROSS_ROUNDS) + 1;
    let mut bound = 0;
    for &i in &involved {
        bound += per(height[i]);
        bound += per(mods[i].entry.map_or(0, |j| height[j] + 1));
    }
    Target {
        files: mods
            .iter()
            .enumerate()
            .map(|(i, m)| render(lang, i, m))
            .collect(),
        functions: n,
        nodes: 2 * involved.len(),
        bound,
    }
}
fn target() -> impl Strategy<Value = Target> {
    let module = (
        0u8..4,
        prop::collection::btree_set(0usize..8, 0..3),
        prop::option::of(0usize..8),
    )
        .prop_map(|(kind, callees, entry)| Module {
            kind,
            callees,
            entry,
        });
    (
        prop_oneof![Just(Lang::Python), Just(Lang::Js)],
        prop::collection::vec(module, 2..=7),
    )
        .prop_map(|(lang, mods)| build(lang, mods))
}
type Finish = fn(&SastEngine, &ScanContext, &mut dyn Sink, usize, &(dyn Fn() -> Instant + Sync));
/// Runs the cross-file pass on `files` and returns its counters.
/// Counters of one pass read through `test_hooks::cross_stats`.
#[derive(Debug, Clone, Copy)]
struct Counts {
    functions: usize,
    analyses: usize,
    scc_fixpoints: usize,
    fallback_files: usize,
}
fn counters(ctx: &ScanContext, root: &Path, files: &[(String, String)], finish: Finish) -> Counts {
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
    let s = test_hooks::cross_stats();
    Counts {
        functions: s.functions,
        analyses: s.analyses,
        scc_fixpoints: s.scc_fixpoints,
        fallback_files: s.fallback_files,
    }
}
/// Off and on counters of `files`.
fn scan_both(files: &[(String, String)]) -> (Counts, Counts) {
    let _serial = SERIAL.lock().unwrap_or_else(|e| e.into_inner());
    let root = temp_dir("target");
    let rules_dir = temp_dir("rules");
    fs::write(rules_dir.join("a.yml"), rule("code.test.a", "sink")).unwrap();
    fs::write(rules_dir.join("b.yml"), rule("code.test.b", "sink2")).unwrap();
    for (path, text) in files {
        let abs = root.join(path);
        fs::create_dir_all(abs.parent().unwrap()).unwrap();
        fs::write(&abs, text).unwrap();
    }
    let ctx = context(root.clone(), rules_dir.clone());
    let off = counters(&ctx, &root, files, test_hooks::finish_without_prefilter);
    let on = counters(&ctx, &root, files, test_hooks::finish_with);
    let _ = fs::remove_dir_all(&root);
    let _ = fs::remove_dir_all(&rules_dir);
    (off, on)
}
#[test]
fn leaves_once_and_callers_of_leaves_twice() {
    // m0's top level calls f1, m0.f0 calls f2; f1, f2 and the top levels of
    // m1 and m2 are leaves. Per rule: 4 leaves once, 2 callers twice.
    let mods = vec![
        Module {
            kind: 3,
            callees: BTreeSet::from([2]),
            entry: Some(1),
        },
        Module {
            kind: 0,
            callees: BTreeSet::new(),
            entry: None,
        },
        Module {
            kind: 1,
            callees: BTreeSet::new(),
            entry: None,
        },
    ];
    for lang in [Lang::Python, Lang::Js] {
        let t = build(lang, mods.clone());
        assert_eq!((t.functions, t.nodes, t.bound), (3, 6, 8));
        let (off, _) = scan_both(&t.files);
        assert_eq!(off.functions, 3, "{off:?}");
        assert_eq!(off.analyses, NR * 8, "{lang:?} {off:?}");
    }
}
proptest! {
    // Feature: sast-summaries-once, Property 3: Acyclic functions are analyzed once
    // **Validates: Requirements 3.2, 3.3**
    #![proptest_config(ProptestConfig::with_cases(100))]
    #[test]
    fn acyclic_functions_are_analyzed_once(t in target()) {
        let (off, on) = scan_both(&t.files);
        let files = t.files.iter().map(|(p, s)| format!("--- {p}\n{s}")).collect::<String>();
        prop_assert_eq!(off.functions, t.functions, "{}", files);
        prop_assert_eq!((off.scc_fixpoints, off.fallback_files), (0, 0), "{}", files);
        prop_assert!(
            off.analyses >= NR * t.nodes,
            "every pair analyzed: {} < {}\n{}", off.analyses, NR * t.nodes, files
        );
        prop_assert!(
            off.analyses <= NR * t.bound,
            "prefilter off: {} > {}\n{}", off.analyses, NR * t.bound, files
        );
        prop_assert!(
            on.analyses <= NR * t.bound,
            "prefilter on: {} > {}\n{}", on.analyses, NR * t.bound, files
        );
    }
}
