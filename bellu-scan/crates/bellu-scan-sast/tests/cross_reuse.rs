//! Cross-file interprocedural taint (task 21.26, Req 18.9). Each test writes
//! a small project to a temporary Target, runs the SastEngine the way the
//! Orchestrator does (`prepare`, `wants` and `scan_file` per file, then
//! `finish`) and checks the Findings `finish` reports. Fixtures are written
//! by the Bellu Code team (Req 43.14).
use std::collections::BTreeSet;
use std::fs;
use std::path::PathBuf;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::{Arc, Mutex};
use std::time::Duration;

use bellu_scan_config::Settings;
use bellu_scan_core::{
    ArtifactStore, Budget, BufferSink, Engine, Interest, NetPolicy, ScanContext,
};
use bellu_scan_finding::RelPath;
use bellu_scan_rules::{LoadOptions, RulePack};
use bellu_scan_sast::{SastEngine, test_hooks};
use bellu_scan_walker::{FileInput, FileMeta};

const LANGS: &str = "[python, javascript, typescript, go, java, ruby, php, csharp, kotlin]";

fn rule() -> String {
    format!(
        "id: code.test.cross\ntitle: cross\nlanguages: {LANGS}\nmessage: tainted value reaches sink\nseverity: high\ncwe: [CWE-78]\nowasp: [A03:2021]\nauthor: t\nsource: bellu-code-team\ntaint:\n  sources: [ {{ call: src }}, {{ call: Src }} ]\n  sinks: [ {{ call: sink, arg: 0 }}, {{ call: Sink, arg: 0 }} ]\n  sanitizers: [ {{ call: clean }} ]\nexamples:\n  positive: [\"sink(src())\\n\"]\n  negative: [\"sink('a')\\n\"]\n"
    )
}

fn temp_dir(tag: &str) -> PathBuf {
    static N: AtomicUsize = AtomicUsize::new(0);
    let dir = std::env::temp_dir().join(format!(
        "bellu-scan-cross-{tag}-{}-{}",
        std::process::id(),
        N.fetch_add(1, Ordering::Relaxed)
    ));
    fs::create_dir_all(&dir).unwrap();
    dir
}

fn context(root: PathBuf) -> ScanContext {
    let rules = temp_dir("rules");
    fs::write(rules.join("cross.yml"), rule()).unwrap();
    let pack = RulePack::load(&LoadOptions {
        skip_builtin: true,
        user_dir: Some(rules),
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

static SERIAL: Mutex<()> = Mutex::new(());
/// Cross-file findings as `(file, line)` and the counters of one scan.
struct Run {
    at: Vec<(String, u32)>,
    parses: usize,
    round1: usize,
    rounds: Vec<usize>,
}
/// Scans `files` like the Orchestrator and reads the pass counters. The
/// counters are process-wide, so scans run one at a time.
fn run(files: &[(String, String)]) -> Run {
    let _serial = SERIAL.lock().unwrap_or_else(|e| e.into_inner());
    let root = temp_dir("target");
    let ctx = context(root.clone());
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
    let (p0, r0) = (
        test_hooks::cross_parse_count(),
        test_hooks::cross_round1_count(),
    );
    let mut sink = BufferSink::default();
    engine.finish(&ctx, &mut sink).unwrap();
    let _ = fs::remove_dir_all(&root);
    let mut at: Vec<_> = sink
        .findings
        .iter()
        .map(|f| (f.finding.file().as_str().to_owned(), f.finding.start_line()))
        .collect();
    at.sort();
    Run {
        at,
        parses: test_hooks::cross_parse_count() - p0,
        round1: test_hooks::cross_round1_count() - r0,
        rounds: test_hooks::cross_round_work(),
    }
}
fn f(p: &str, t: &str) -> (String, String) {
    (p.to_owned(), t.to_owned())
}
/// `app/m0.py` calls `m1.g1`, ..., the last module holds the sink.
fn chain(n: usize) -> Vec<(String, String)> {
    let mut v = vec![f(
        "app/m0.py",
        "from app.m1 import g1\n\ndef start():\n    g1(src())\n",
    )];
    for i in 1..n - 1 {
        v.push(f(
            &format!("app/m{i}.py"),
            &format!(
                "from app.m{} import g{}\n\ndef g{i}(x):\n    g{}(x)\n",
                i + 1,
                i + 1,
                i + 1
            ),
        ));
    }
    v.push(f(
        &format!("app/m{}.py", n - 1),
        &format!("def g{}(x):\n    sink(x)\n", n - 1),
    ));
    v
}
#[test]
fn chain_parses_and_analyzes_each_file_once() {
    let r = run(&chain(3));
    assert_eq!(r.parses, 3);
    assert_eq!(r.round1, 3);
    assert_eq!(r.at, [("app/m2.py".to_owned(), 2)]);
    // Round 1 takes every file; then only files that read a changed summary.
    assert_eq!(r.rounds, [3, 2, 1]);
}
#[test]
fn converging_callers_share_one_helper() {
    let r = run(&[
        f("app/a.py", "from app.h import g\ng(src())\n"),
        f("app/b.py", "from app.h import g\ng(src())\n"),
        f("app/h.py", "def g(x):\n    sink(x)\n"),
    ]);
    assert_eq!(r.parses, 3);
    assert_eq!(r.round1, 3);
    assert_eq!(r.at, [("app/h.py".to_owned(), 2)]);
    assert_eq!(r.rounds, [3, 2]);
}
#[test]
fn long_chain_stops_at_the_round_limit() {
    let r = run(&chain(9));
    assert_eq!(r.parses, 9);
    assert_eq!(r.round1, 9);
    // The rounds end at the limit, and a flow longer than the rounds can
    // compose is not reported.
    assert_eq!(r.rounds.len(), 5);
    assert_eq!(r.rounds[0], 9);
    assert!(r.rounds.iter().skip(1).all(|n| *n < 9));
    assert!(r.at.is_empty(), "{:?}", r.at);
}
#[test]
fn chain_within_the_round_limit_is_reported() {
    let r = run(&chain(5));
    assert_eq!((r.parses, r.round1), (5, 5));
    assert!(r.rounds.len() <= 5);
    assert_eq!(r.at, [("app/m4.py".to_owned(), 2)]);
}
