//! Cross-file timings and counters (sast-summaries-once, Req 1.1, 1.2, 1.4).
//! Runs a small two-file project through the cross-file pass with a
//! progress sink and checks the two notes and `test_hooks::cross_stats`.
//! One test per binary: the stats hook keeps the latest pass of the process,
//! so no other pass may run alongside. Fixtures are written by the Bellu Code
//! team (Req 43.14).
use std::collections::BTreeSet;
use std::fs;
use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::{Arc, Mutex};
use std::time::Duration;

use bellu_scan_config::Settings;
use bellu_scan_core::progress::ProgressSink;
use bellu_scan_core::{
    ArtifactStore, Budget, BufferSink, Engine, Interest, NetPolicy, ScanContext,
};
use bellu_scan_finding::RelPath;
use bellu_scan_rules::{LoadOptions, RulePack};
use bellu_scan_sast::SastEngine;
use bellu_scan_walker::{FileInput, FileMeta};

const RULE: &str = "id: code.test.cross\ntitle: cross\nlanguages: [python]\nmessage: tainted value reaches sink\nseverity: high\ncwe: [CWE-78]\nowasp: [A03:2021]\nauthor: t\nsource: bellu-code-team\ntaint:\n  sources: [ { call: src } ]\n  sinks: [ { call: sink, arg: 0 } ]\nexamples:\n  positive: [\"sink(src())\\n\"]\n  negative: [\"sink('a')\\n\"]\n";

const FILES: [(&str, &str); 2] = [
    ("a.py", "from b import get\nsink(get())\n"),
    ("b.py", "def get():\n    return src()\n"),
];

#[derive(Clone, Default)]
struct Out(Arc<Mutex<Vec<u8>>>);
impl std::io::Write for Out {
    fn write(&mut self, b: &[u8]) -> std::io::Result<usize> {
        self.0.lock().unwrap().extend_from_slice(b);
        Ok(b.len())
    }
    fn flush(&mut self) -> std::io::Result<()> {
        Ok(())
    }
}

fn secs(d: Duration) -> String {
    format!("{:.3}s", d.as_secs_f64())
}

/// Req 1.1, 1.2, 1.4: with progress on, the pass sends the timings note and
/// the counters note once each, and `cross_stats()` returns the same values.
#[test]
fn cross_file_pass_sends_timings_and_counters_once_and_fills_the_hook() {
    let dir = std::env::temp_dir().join(format!("bellu-scan-cross-stats-{}", std::process::id()));
    let (rules, root) = (dir.join("rules"), dir.join("target"));
    fs::create_dir_all(&rules).unwrap();
    fs::create_dir_all(&root).unwrap();
    fs::write(rules.join("cross.yml"), RULE).unwrap();
    let pack = RulePack::load(&LoadOptions {
        skip_builtin: true,
        user_dir: Some(rules),
        ..LoadOptions::default()
    })
    .unwrap_or_else(|e| panic!("{e}"));
    let selected: BTreeSet<String> = pack.rules().iter().map(|r| r.meta.id.clone()).collect();
    let out = Out::default();
    let progress = Arc::new(ProgressSink::new(Box::new(out.clone())));
    progress.set_engine_total(1);
    let ctx = ScanContext {
        walk: Default::default(),
        progress: Some(progress),
        settings: Arc::new(Settings::defaults(None)),
        rules: Arc::new(pack),
        selected_rules: Arc::new(selected),
        cache: None,
        artifacts: Arc::new(ArtifactStore::default()),
        net: NetPolicy {
            offline: true,
            proxy_unix: None,
        },
        target_root: root.clone(),
    };
    let engine = SastEngine::new();
    engine.prepare(&ctx).unwrap();
    let mut per = BufferSink::default();
    for (path, text) in FILES {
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
    // Each clock read is 1 ms after the previous one, so every phase that
    // ends gets a non-zero time.
    let base = std::time::Instant::now();
    let reads = AtomicU64::new(0);
    let clock = move || base + Duration::from_millis(reads.fetch_add(1, Ordering::Relaxed));
    let mut sink = BufferSink::default();
    bellu_scan_sast::test_hooks::finish_with(&engine, &ctx, &mut sink, 1, &clock);
    let _ = fs::remove_dir_all(&dir);
    assert_eq!(sink.findings.len(), 1, "the fixture links a.py to b.py");

    let text = String::from_utf8(out.0.lock().unwrap().clone()).unwrap();
    assert_eq!(
        text.matches("code: cross-file timings: ").count(),
        1,
        "{text}"
    );
    assert_eq!(
        text.matches("code: cross-file counters: ").count(),
        1,
        "{text}"
    );

    let s = bellu_scan_sast::test_hooks::cross_stats();
    assert!(s.pass1 > Duration::ZERO, "{s:?}");
    assert!(s.final_pass > Duration::ZERO, "{s:?}");
    let timings = format!(
        "code: cross-file timings: pass1 {}, graph {}, summaries {}, final_pass {}",
        secs(s.pass1),
        secs(s.graph),
        secs(s.summaries),
        secs(s.final_pass)
    );
    let counters = format!(
        "code: cross-file counters: functions {}, analyses {}, scc_fixpoints {}, prefilter_skips {}, cache_reused {}, fallback_files {}",
        s.functions,
        s.analyses,
        s.scc_fixpoints,
        s.prefilter_skips,
        s.cache_reused,
        s.fallback_files
    );
    assert!(text.contains(&timings), "{timings}\n{text}");
    assert!(text.contains(&counters), "{counters}\n{text}");
}
