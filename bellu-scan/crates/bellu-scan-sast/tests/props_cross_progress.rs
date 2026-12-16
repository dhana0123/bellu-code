//! Feature: sast-cross-file-speed, Property 5: Progress is monotonic and
//! rate-limited. Percent never decreases and stays below 100 until the scan
//! ends, and "linked N of M files" notes are spaced by 250 ms of injected time.
use std::collections::BTreeSet;
use std::fs;
use std::path::PathBuf;
use std::sync::Arc;
use std::sync::Mutex;
use std::sync::atomic::{AtomicU64, AtomicUsize, Ordering};
use std::time::{Duration, Instant};

use bellu_scan_config::Settings;
use bellu_scan_core::progress::{ProgressLine, ProgressSink, ScanEvent};
use bellu_scan_core::{
    ArtifactStore, Budget, BufferSink, Engine, Interest, NetPolicy, ScanContext,
};
use bellu_scan_finding::RelPath;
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

#[derive(Clone, Default)]
struct Buf(Arc<Mutex<Vec<u8>>>);
impl std::io::Write for Buf {
    fn write(&mut self, b: &[u8]) -> std::io::Result<usize> {
        self.0.lock().unwrap().extend_from_slice(b);
        Ok(b.len())
    }
    fn flush(&mut self) -> std::io::Result<()> {
        Ok(())
    }
}
/// Runs the pass; returns the written lines and the total injected ms.
fn run(
    root: &std::path::Path,
    rules_dir: PathBuf,
    files: &[(String, String)],
    threads: usize,
    steps: &[u64],
) -> (Vec<ProgressLine>, u64) {
    let buf = Buf::default();
    let sink_out = ProgressSink::new(Box::new(buf.clone()));
    sink_out.set_engine_total(1);
    let mut ctx = context(root.to_path_buf(), rules_dir);
    ctx.progress = Some(Arc::new(sink_out));
    let engine = SastEngine::new();
    engine.prepare(&ctx).unwrap();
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
            .scan_file(
                &ctx,
                &input,
                &Budget::new(Duration::from_secs(60)),
                &mut per,
            )
            .unwrap();
    }
    let base = Instant::now();
    let elapsed = AtomicU64::new(0);
    let calls = AtomicUsize::new(0);
    let clock = || {
        let i = calls.fetch_add(1, Ordering::SeqCst);
        let step = steps[i % steps.len()];
        base + Duration::from_millis(elapsed.fetch_add(step, Ordering::SeqCst) + step)
    };
    let mut sink = BufferSink::default();
    test_hooks::finish_with(&engine, &ctx, &mut sink, threads, &clock);
    let text = String::from_utf8(buf.0.lock().unwrap().clone()).unwrap();
    let lines = text
        .lines()
        .map(|l| serde_json::from_str::<ProgressLine>(l).unwrap())
        .collect();
    (lines, elapsed.load(Ordering::SeqCst))
}
proptest! {
    // Feature: sast-cross-file-speed, Property 5: Progress is monotonic and rate-limited
    // **Validates: Requirements 6.2, 6.3**
    #![proptest_config(ProptestConfig::with_cases(100))]
    #[test]
    fn progress_is_monotonic_and_rate_limited(
        files in target(),
        steps in prop::collection::vec(0u64..=600, 1..8),
        threads in 1usize..=4,
    ) {
        let root = temp_dir("target");
        let rules_dir = temp_dir("rules");
        fs::write(rules_dir.join("cross.yml"), rule()).unwrap();
        for (path, text) in &files {
            let abs = root.join(path);
            fs::create_dir_all(abs.parent().unwrap()).unwrap();
            fs::write(&abs, text).unwrap();
        }
        let (lines, total_ms) = run(&root, rules_dir.clone(), &files, threads, &steps);
        let _ = fs::remove_dir_all(&root);
        let _ = fs::remove_dir_all(&rules_dir);
        let mut last = 0u8;
        let mut notes = 0usize;
        for l in &lines {
            match l {
                ProgressLine::Progress { percent, .. } => {
                    prop_assert!(*percent >= last, "percent decreased: {last} -> {percent}");
                    prop_assert!(*percent < 100, "percent {percent} reached 100 while running");
                    last = *percent;
                }
                ProgressLine::Event { event: ScanEvent::Warning { message }, .. }
                    if message.starts_with("code: linked ") =>
                {
                    notes += 1;
                }
                _ => {}
            }
        }
        // The last note is the final one (forced); every other note needs a
        // fresh 250 ms interval on the injected clock.
        if notes > 0 {
            prop_assert!(
                (notes - 1) as u64 <= 1 + total_ms / 250,
                "{notes} notes in {total_ms} ms"
            );
        }
    }
}
