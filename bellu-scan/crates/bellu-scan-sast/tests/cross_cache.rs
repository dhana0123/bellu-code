//! Cross entries in the File_Cache (sast-cross-file-speed, Req 4).
//! Cross-file interprocedural taint (task 21.26, Req 18.9). Each test writes
//! a small project to a temporary Target, runs the SastEngine the way the
//! Orchestrator does (`prepare`, `wants` and `scan_file` per file, then
//! `finish`) and checks the Findings `finish` reports. Fixtures are written
//! by the Bellu Code team (Req 43.14).
use std::collections::BTreeSet;
use std::fs;
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::{Arc, Mutex};
use std::time::Duration;

use bellu_scan_cache::{Cache, CacheOptions};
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

fn context(root: PathBuf, cache: Option<Arc<Cache>>) -> ScanContext {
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
        cache,
        artifacts: Arc::new(ArtifactStore::default()),
        net: NetPolicy {
            offline: true,
            proxy_unix: None,
        },
        target_root: root,
    }
}

static SERIAL: Mutex<()> = Mutex::new(());
/// Findings as `(file, line)`, and the parses, Round-1 analyses, node
/// analyses and tables reused from the cache of a scan.
struct Run {
    at: Vec<(String, u32)>,
    parses: usize,
    round1: usize,
    analyses: usize,
    reused: usize,
}
/// Scans `files` (written under `root`) like the Orchestrator, with `cache`.
fn run(root: &Path, files: &[(&str, &str)], cache: Option<Arc<Cache>>) -> Run {
    let _serial = SERIAL.lock().unwrap_or_else(|e| e.into_inner());
    let ctx = context(root.to_path_buf(), cache);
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
    let mut at: Vec<_> = sink
        .findings
        .iter()
        .map(|f| (f.finding.file().as_str().to_owned(), f.finding.start_line()))
        .collect();
    at.sort();
    let stats = test_hooks::cross_stats();
    Run {
        at,
        parses: test_hooks::cross_parse_count() - p0,
        round1: test_hooks::cross_round1_count() - r0,
        analyses: stats.analyses,
        reused: stats.cache_reused,
    }
}
fn open(dir: &PathBuf) -> Option<Arc<Cache>> {
    Some(Arc::new(Cache::open(CacheOptions::new(dir))))
}
const CHAIN: &[(&str, &str)] = &[
    (
        "app/m0.py",
        "from app.m1 import g1\n\ndef start():\n    g1(src())\n",
    ),
    (
        "app/m1.py",
        "from app.m2 import g2\n\ndef g1(x):\n    g2(x)\n",
    ),
    ("app/m2.py", "def g2(x):\n    sink(x)\n"),
    ("app/lone.py", "def lone():\n    return 1\n"),
];
#[test]
fn a_warm_cache_gives_the_findings_of_a_cold_scan_without_parsing() {
    let root = temp_dir("target");
    let dir = temp_dir("cache");
    let none = run(&root, CHAIN, None);
    let cold = run(&root, CHAIN, open(&dir));
    let warm = run(&root, CHAIN, open(&dir));
    assert_eq!(none.at, [("app/m2.py".to_owned(), 2)]);
    assert_eq!(cold.at, none.at);
    assert_eq!(warm.at, none.at);
    assert_eq!((cold.parses, cold.round1), (4, 3));
    // Only the importers are parsed again, for the Final_Pass, plus the
    // files whose summaries changed in a round.
    assert!(warm.parses < cold.parses, "{} parses", warm.parses);
    assert_eq!(warm.round1, 0);
}
#[test]
fn a_changed_file_is_analyzed_again_and_the_rest_comes_from_the_cache() {
    let root = temp_dir("target");
    let dir = temp_dir("cache");
    run(&root, CHAIN, open(&dir));
    let mut files = CHAIN.to_vec();
    // The edit keeps a sink in m2.py, so the Rule_Prefilter still analyzes
    // the chain; only the flow into it is gone.
    files[2] = ("app/m2.py", "def g2(x):\n    sink('a')\n    return x\n");
    let warm = run(&root, &files, open(&dir));
    let cold = run(&root, &files, None);
    assert!(warm.at.is_empty(), "{:?}", warm.at);
    assert_eq!(warm.at, cold.at);
    assert_eq!(warm.round1, 1);
}
#[test]
fn a_corrupt_entry_is_replaced_and_findings_stay() {
    let root = temp_dir("target");
    let dir = temp_dir("cache");
    run(&root, CHAIN, open(&dir));
    let mut n = 0;
    let mut stack = vec![dir.clone()];
    while let Some(d) = stack.pop() {
        for e in fs::read_dir(&d).unwrap().flatten() {
            let p = e.path();
            if p.is_dir() {
                stack.push(p);
            } else if p.to_string_lossy().contains("cross") {
                fs::write(&p, b"garbage").unwrap();
                n += 1;
            }
        }
    }
    assert!(n > 0, "no cross entries on disk");
    let again = run(&root, CHAIN, open(&dir));
    assert_eq!(again.at, [("app/m2.py".to_owned(), 2)]);
    assert_eq!(again.round1, 3);
    let warm = run(&root, CHAIN, open(&dir));
    assert_eq!(warm.round1, 0);
}
/// Every file under `dir` with its bytes, for before/after comparison.
fn snapshot(dir: &Path) -> std::collections::BTreeMap<PathBuf, Vec<u8>> {
    let mut out = std::collections::BTreeMap::new();
    let mut stack = vec![dir.to_path_buf()];
    while let Some(d) = stack.pop() {
        for e in fs::read_dir(&d).unwrap().flatten() {
            let p = e.path();
            if p.is_dir() {
                stack.push(p);
            } else {
                let bytes = fs::read(&p).unwrap();
                out.insert(p, bytes);
            }
        }
    }
    out
}
#[test]
fn a_scan_without_a_cache_leaves_the_cache_directory_untouched() {
    let root = temp_dir("target");
    let dir = temp_dir("cache");
    run(&root, CHAIN, open(&dir));
    let before = snapshot(&dir);
    assert!(!before.is_empty(), "warm run wrote nothing");
    let none = run(&root, CHAIN, None);
    assert_eq!(snapshot(&dir), before);
    let off = run(&root, CHAIN, Some(Arc::new(Cache::disabled())));
    assert_eq!(snapshot(&dir), before);
    assert_eq!(none.at, [("app/m2.py".to_owned(), 2)]);
    assert_eq!(off.at, none.at);
    // A changed file would have been stored if the cache were on.
    let mut files = CHAIN.to_vec();
    files[2] = ("app/m2.py", "def g2(x):\n    return x\n");
    run(&root, &files, None);
    run(&root, &files, Some(Arc::new(Cache::disabled())));
    assert_eq!(snapshot(&dir), before);
}

// Incremental reuse (sast-summaries-once, task 4.2, Req 4.2 to 4.5, 4.7).

#[test]
fn an_unchanged_warm_scan_reuses_every_table_without_an_analysis() {
    let root = temp_dir("target");
    let dir = temp_dir("cache");
    let mut files = CHAIN.to_vec();
    // A cycle across two files, reused as a whole.
    files.push((
        "app/c1.py",
        "from app.c2 import b\n\ndef a(x):\n    b(x)\n    return x\n\na(src())\n",
    ));
    files.push((
        "app/c2.py",
        "from app.c1 import a\n\ndef b(y):\n    a(y)\n    sink(y)\n",
    ));
    let none = run(&root, &files, None);
    let cold = run(&root, &files, open(&dir));
    let warm = run(&root, &files, open(&dir));
    assert_eq!(cold.at, none.at);
    assert_eq!(warm.at, none.at);
    assert!(
        none.at.contains(&("app/c2.py".to_owned(), 5)),
        "{:?}",
        none.at
    );
    assert_eq!(cold.reused, 0);
    assert!(cold.analyses > 0);
    assert_eq!(warm.analyses, 0);
    assert!(warm.reused > 0);
    assert_eq!(warm.parses, 0);
}

#[test]
fn editing_a_leaf_sink_analyzes_the_file_and_its_callers_only() {
    let root = temp_dir("target");
    let dir = temp_dir("cache");
    let mut files = CHAIN.to_vec();
    // A linked pair the edit does not reach.
    files.push(("lib/x.py", "from lib.y import h\n\nh(src())\n"));
    files.push(("lib/y.py", "def h(v):\n    sink(v)\n"));
    run(&root, &files, open(&dir));
    // The sink of g2 moves a line down: g2's summary changes, so g1 and
    // start, which read it, are analyzed again.
    files[2] = ("app/m2.py", "def g2(x):\n    y = x\n    sink(y)\n");
    let warm = run(&root, &files, open(&dir));
    let cold = run(&root, &files, None);
    assert_eq!(
        cold.at,
        [("app/m2.py".to_owned(), 3), ("lib/y.py".to_owned(), 2)]
    );
    assert_eq!(warm.at, cold.at);
    // Parsed: m2.py (changed) and its callers m1.py and m0.py.
    assert_eq!(warm.parses, 3);
    // Reused: the top levels of m0.py and m1.py (they call nothing), and
    // the top levels of lib/x.py and lib/y.py and lib/y.h.
    assert_eq!(warm.reused, 5);
    assert!(warm.analyses > 0);
}

#[test]
fn a_definition_added_in_another_file_changes_the_link_targets() {
    // Same-package Go calls link to every file of the directory defining
    // the name (build-tag variants define it more than once).
    let root = temp_dir("target");
    let dir = temp_dir("cache");
    let base = [
        (
            "cmd/main.go",
            "package main\n\nfunc main() {\n\thelper(src())\n}\n",
        ),
        (
            "cmd/util.go",
            "package main\n\nfunc helper(x string) string {\n\tsink(\"a\")\n\treturn x\n}\n",
        ),
    ];
    let first = run(&root, &base, open(&dir));
    assert!(first.at.is_empty(), "{:?}", first.at);
    let mut more = base.to_vec();
    more.push((
        "cmd/util_linux.go",
        "package main\n\nfunc helper(x string) {\n\tsink(x)\n}\n",
    ));
    let warm = run(&root, &more, open(&dir));
    let cold = run(&root, &more, None);
    assert_eq!(cold.at, [("cmd/util_linux.go".to_owned(), 4)]);
    assert_eq!(warm.at, cold.at);
    // The file is gone again: main.go's stored tables read two targets.
    let back = run(&root, &base, open(&dir));
    assert!(back.at.is_empty(), "{:?}", back.at);
    let warm = run(&root, &base, open(&dir));
    assert_eq!((warm.at.len(), warm.analyses), (0, 0));
}
