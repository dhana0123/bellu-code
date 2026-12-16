//! Rule_Prefilter of the cross-file pass (sast-summaries-once, Req 2.1-2.4).
//! A (file, rule) pair is skipped only when no file of its call chain can
//! name a sink of the rule; findings equal those with the prefilter off and
//! those of Reference_Mode. One test per binary: the stats hook keeps the
//! latest pass of the process. Fixtures are written by the Bellu Code team
//! (Req 43.14).
use std::collections::BTreeSet;
use std::fs;
use std::sync::Arc;

use bellu_scan_config::Settings;
use bellu_scan_core::{ArtifactStore, BufferSink, Engine, Interest, NetPolicy, ScanContext};
use bellu_scan_finding::RelPath;
use bellu_scan_rules::{LoadOptions, RulePack};
use bellu_scan_sast::{SastEngine, test_hooks};
use bellu_scan_walker::FileMeta;

fn rule(id: &str, sink: &str) -> String {
    format!(
        "id: {id}\ntitle: cross\nlanguages: [python]\nmessage: tainted value reaches sink\nseverity: high\ncwe: [CWE-78]\nowasp: [A03:2021]\nauthor: t\nsource: bellu-code-team\ntaint:\n  sources: [ {{ call: src }} ]\n  sinks: [ {{ call: {sink}, arg: 0 }} ]\nexamples:\n  positive: [\"{sink}(src())\\n\"]\n  negative: [\"{sink}('a')\\n\"]\n"
    )
}

/// a/b: sink in the importer, source returned from the callee (forward
/// closure). c/d: sink in the callee (reverse closure). e/f: no sink.
const FILES: [(&str, &str); 6] = [
    ("a.py", "from b import get\nsink(get())\n"),
    ("b.py", "def get():\n    return src()\n"),
    ("c.py", "from d import run\nrun(src())\n"),
    ("d.py", "def run(x):\n    sink(x)\n"),
    ("e.py", "from f import h\nh(src())\n"),
    ("f.py", "def h(x):\n    return x\n"),
];

type Finish = fn(
    &SastEngine,
    &ScanContext,
    &mut dyn bellu_scan_core::Sink,
    usize,
    &(dyn Fn() -> std::time::Instant + Sync),
);

fn findings(engine: &SastEngine, ctx: &ScanContext, finish: Finish) -> Vec<String> {
    for (path, text) in FILES {
        let meta = FileMeta {
            path: RelPath::parse(path).unwrap(),
            size: text.len() as u64,
            binary: false,
            minified: false,
            vendored: false,
            generated: false,
        };
        assert_ne!(engine.wants(&meta), Interest::Skip);
    }
    let mut sink = BufferSink::default();
    finish(engine, ctx, &mut sink, 2, &std::time::Instant::now);
    let mut out: Vec<String> = sink.findings.iter().map(|f| format!("{f:?}")).collect();
    out.sort();
    out
}

/// Req 2.1-2.4: the prefilter skips exactly the pairs with no sink on their
/// chain and keeps every finding.
#[test]
fn prefilter_skips_sinkless_chains_and_keeps_every_finding() {
    let dir = std::env::temp_dir().join(format!("bellu-scan-cross-pf-{}", std::process::id()));
    let (rules, root) = (dir.join("rules"), dir.join("target"));
    fs::create_dir_all(&rules).unwrap();
    fs::create_dir_all(&root).unwrap();
    fs::write(rules.join("a.yml"), rule("code.test.cross", "sink")).unwrap();
    fs::write(rules.join("b.yml"), rule("code.test.never", "never_called")).unwrap();
    for (path, text) in FILES {
        fs::write(root.join(path), text).unwrap();
    }
    let pack = RulePack::load(&LoadOptions {
        skip_builtin: true,
        user_dir: Some(rules),
        ..LoadOptions::default()
    })
    .unwrap_or_else(|e| panic!("{e}"));
    let selected: BTreeSet<String> = pack.rules().iter().map(|r| r.meta.id.clone()).collect();
    let ctx = ScanContext {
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
    };
    let engine = SastEngine::new();
    engine.prepare(&ctx).unwrap();

    let off = findings(&engine, &ctx, test_hooks::finish_without_prefilter);
    assert_eq!(test_hooks::cross_stats().prefilter_skips, 0);
    let reference = findings(&engine, &ctx, test_hooks::finish_reference);
    let on = findings(&engine, &ctx, test_hooks::finish_with);
    let skips = test_hooks::cross_stats().prefilter_skips;
    let _ = fs::remove_dir_all(&dir);

    assert_eq!(on.len(), 2, "a/b and c/d each give one flow: {on:#?}");
    assert_eq!(on, off);
    assert_eq!(on, reference);
    // `code.test.cross` on e.py and f.py, `code.test.never` on all six.
    assert_eq!(skips, 8);
}
