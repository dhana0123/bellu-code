//! Feature: sast-summaries-once, Property 2: Prefilter never removes a
//! finding. For any generated target, the cross-file pass with the
//! Rule_Prefilter on reports the same findings and warnings as with it off,
//! and as Reference_Mode. The rule set mixes a sink that some files call, a
//! sink no file calls, and a regex sink with no extractable keyword
//! (`Required::Always`); modules put sinks in importers, in callees, or
//! nowhere on a chain. Generators follow tests/props_cross_rounds.rs.
use std::collections::BTreeSet;
use std::fs;
use std::path::PathBuf;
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
/// `called` is a function name the sink pattern matches, for the examples.
fn rule(id: &str, sink_name: &str, called: &str) -> String {
    format!(
        "id: {id}\ntitle: cross\nlanguages: {LANGS}\nmessage: tainted value reaches sink\nseverity: high\ncwe: [CWE-78]\nowasp: [A03:2021]\nauthor: t\nsource: bellu-code-team\ntaint:\n  sources: [ {{ call: src }} ]\n  sinks: [ {{ call: {sink_name:?}, arg: 0 }} ]\n  sanitizers: [ {{ call: clean }} ]\nexamples:\n  positive: [\"{called}(src())\\n\"]\n  negative: [\"{called}('a')\\n\"]\n"
    )
}

/// Sink in some files, sink in no file, regex sink (relevant everywhere).
fn rules() -> [(&'static str, String); 4] {
    [
        ("cross.yml", rule("code.test.cross", "sink", "sink")),
        ("other.yml", rule("code.test.other", "sink2", "sink2")),
        (
            "never.yml",
            rule("code.test.never", "never_called", "never_called"),
        ),
        ("regex.yml", rule("code.test.regex", "/^sink2$/", "sink2")),
    ]
}

fn temp_dir(tag: &str) -> PathBuf {
    static N: AtomicUsize = AtomicUsize::new(0);
    let dir = std::env::temp_dir().join(format!(
        "bellu-scan-prefilter-{tag}-{}-{}",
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

/// Top-level code of a module.
#[derive(Debug, Clone, Copy)]
enum Entry {
    /// `f_j(src())`: sink, if any, is in the callee chain.
    Call(usize),
    /// `sink(f_j(src()))`: sink in the importer, callee forwards or sources.
    Wrap(usize),
}

/// One generated module `m{i}` defining `f{i}(x)`.
#[derive(Debug, Clone)]
struct Module {
    /// 0: sink(x), 1: sink(clean(x)), 2: only forwards to callees,
    /// 3: sink2(x), 4: returns src() instead of x.
    kind: u8,
    /// Indices (taken modulo the module count) of called functions.
    callees: Vec<usize>,
    entry: Option<Entry>,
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
    let entry = m
        .entry
        .map(|e| match e {
            Entry::Call(j) => Entry::Call(j % n),
            Entry::Wrap(j) => Entry::Wrap(j % n),
        })
        .filter(|e| !matches!(e, Entry::Call(j) | Entry::Wrap(j) if *j == i));
    let imports: BTreeSet<usize> = callees
        .iter()
        .copied()
        .chain(entry.map(|e| match e {
            Entry::Call(j) | Entry::Wrap(j) => j,
        }))
        .collect();
    let (body, ret) = match m.kind {
        0 => (Some("sink(x)"), "x"),
        1 => (Some("sink(clean(x))"), "x"),
        3 => (Some("sink2(x)"), "x"),
        4 => (None, "src()"),
        _ => (None, "x"),
    };
    let top = entry.map(|e| match e {
        Entry::Call(j) => format!("f{j}(src())"),
        Entry::Wrap(j) => format!("sink(f{j}(src()))"),
    });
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
            for c in &callees {
                s += &format!("    f{c}(x)\n");
            }
            s += &format!("    return {ret}\n");
            if let Some(t) = top {
                s += &format!("{t}\n");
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
            for c in &callees {
                s += &format!("  f{c}(x);\n");
            }
            s += &format!("  return {ret};\n}}\n");
            if let Some(t) = top {
                s += &format!("{t};\n");
            }
            (format!("src/m{i}.js"), s)
        }
    }
}

fn target() -> impl Strategy<Value = Vec<(String, String)>> {
    let entry = prop::option::of(prop_oneof![
        (0usize..8).prop_map(Entry::Call),
        (0usize..8).prop_map(Entry::Wrap),
    ]);
    let module = (0u8..5, prop::collection::vec(0usize..8, 0..3), entry).prop_map(
        |(kind, callees, entry)| Module {
            kind,
            callees,
            entry,
        },
    );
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

type Finish = fn(&SastEngine, &ScanContext, &mut dyn Sink, usize, &(dyn Fn() -> Instant + Sync));

/// Stable text of everything `finish` reports, in reported order.
fn run(
    ctx: &ScanContext,
    root: &std::path::Path,
    files: &[(String, String)],
    finish: Finish,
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

proptest! {
    // Feature: sast-summaries-once, Property 2: Prefilter never removes a finding
    // **Validates: Requirements 2.1, 2.2, 2.3, 2.4**
    #![proptest_config(ProptestConfig::with_cases(100))]
    #[test]
    fn prefilter_never_removes_a_finding(files in target()) {
        let root = temp_dir("target");
        let rules_dir = temp_dir("rules");
        for (name, text) in rules() {
            fs::write(rules_dir.join(name), text).unwrap();
        }
        for (path, text) in &files {
            let abs = root.join(path);
            fs::create_dir_all(abs.parent().unwrap()).unwrap();
            fs::write(&abs, text).unwrap();
        }
        let ctx = context(root.clone(), rules_dir.clone());
        let on = run(&ctx, &root, &files, test_hooks::finish_with);
        let off = run(&ctx, &root, &files, test_hooks::finish_without_prefilter);
        let reference = run(&ctx, &root, &files, test_hooks::finish_reference);
        let _ = fs::remove_dir_all(&root);
        let _ = fs::remove_dir_all(&rules_dir);
        prop_assert!(on == off, "prefilter on vs off\n--- on\n{on}\n--- off\n{off}");
        prop_assert!(
            on == reference,
            "prefilter on vs reference\n--- on\n{on}\n--- reference\n{reference}"
        );
    }
}
