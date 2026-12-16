//! Property 4 of spec sast-cross-file-speed: exactly one budget warning on
//! expiry. The cross-file pass runs on generated Python chains with a
//! generated budget and a scripted clock.
//!
//! **Validates: Requirements 5.4, 5.5, 5.6**
use std::collections::BTreeSet;
use std::fs;
use std::path::PathBuf;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};

use bellu_scan_config::Settings;
use bellu_scan_core::{
    ArtifactStore, Budget, BufferSink, Engine, Interest, NetPolicy, ScanContext,
};
use bellu_scan_finding::RelPath;
use bellu_scan_rules::{LoadOptions, RulePack};
use bellu_scan_sast::SastEngine;
use bellu_scan_walker::{FileInput, FileMeta};
use proptest::prelude::*;

const RULE: &str = "id: code.test.cross\ntitle: cross\nlanguages: [python]\nmessage: tainted value reaches sink\nseverity: high\ncwe: [CWE-78]\nowasp: [A03:2021]\nauthor: t\nsource: bellu-code-team\ntaint:\n  sources: [ { call: src } ]\n  sinks: [ { call: sink, arg: 0 } ]\n  sanitizers: [ { call: clean } ]\nexamples:\n  positive: [\"sink(src())\\n\"]\n  negative: [\"sink('a')\\n\"]\n";

fn temp_dir(tag: &str) -> PathBuf {
    static N: AtomicUsize = AtomicUsize::new(0);
    let dir = std::env::temp_dir().join(format!(
        "bellu-scan-pbudget-{tag}-{}-{}",
        std::process::id(),
        N.fetch_add(1, Ordering::Relaxed)
    ));
    fs::create_dir_all(&dir).unwrap();
    dir
}

/// A chain of `n` Python files: m0 calls f1(src()), f_i calls f_{i+1}, the
/// last one reaches `sink`. All `n` files are linked.
fn chain(n: usize) -> Vec<(String, String)> {
    (0..n)
        .map(|i| {
            let text = if i == 0 {
                "from m1 import f1\nf1(src())\n".to_string()
            } else if i + 1 == n {
                format!("def f{i}(x):\n    sink(x)\n")
            } else {
                format!(
                    "from m{} import f{}\ndef f{i}(x):\n    f{}(x)\n",
                    i + 1,
                    i + 1,
                    i + 1
                )
            };
            (format!("m{i}.py"), text)
        })
        .collect()
}

#[derive(Debug, Clone)]
enum Script {
    /// Never moves.
    Frozen,
    /// The first call is the start; call `k` and later are an hour later.
    JumpAfter(usize),
    /// Each call advances by the next step (ms), cycling.
    Steps(Vec<u64>),
}

struct Out {
    warnings: Vec<bellu_scan_finding::Warning>,
    cross: BTreeSet<String>,
}

fn run(files: &[(String, String)], budget: Duration, script: &Script) -> Out {
    let root = temp_dir("t");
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
    settings.limits.cross_file_budget = Some(budget);
    let ctx = ScanContext {
        walk: Default::default(),
        progress: None,
        settings: Arc::new(settings),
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
    let base = Instant::now();
    let state = Mutex::new((0usize, 0u64));
    let script = script.clone();
    // The pass reads the clock for its timing marks (pass start, end of
    // Pass_1, end of linking) before the budget starts; those reads see
    // `base`, and the script counts from the budget start.
    const TIMING_READS: usize = 3;
    let clock = move || {
        let mut s = state.lock().unwrap();
        if s.0 < TIMING_READS {
            s.0 += 1;
            return base;
        }
        let call = s.0 - TIMING_READS;
        s.0 += 1;
        match &script {
            Script::Frozen => base,
            Script::JumpAfter(k) => {
                if call >= *k {
                    base + Duration::from_secs(3600)
                } else {
                    base
                }
            }
            Script::Steps(steps) => {
                let at = base + Duration::from_millis(s.1);
                s.1 += steps[call % steps.len()];
                at
            }
        }
    };
    let mut sink = BufferSink::default();
    bellu_scan_sast::test_hooks::finish_with(&engine, &ctx, &mut sink, 1, &clock);
    let _ = fs::remove_dir_all(&root);
    Out {
        warnings: sink.warnings,
        cross: sink
            .findings
            .iter()
            .map(|f| format!("{:?}", f.finding))
            .collect(),
    }
}

/// `d` in the config duration notation, as the engine prints it.
fn fmt(d: Duration) -> String {
    let ms = d.as_millis();
    if !ms.is_multiple_of(1000) {
        return format!("{ms}ms");
    }
    let s = ms / 1000;
    let mut out = String::new();
    for (n, u) in [(s / 3600, "h"), (s % 3600 / 60, "m"), (s % 60, "s")] {
        if n > 0 {
            out.push_str(&format!("{n}{u}"));
        }
    }
    if out.is_empty() {
        out.push_str("0s");
    }
    out
}

fn budget_strategy() -> impl Strategy<Value = Duration> {
    prop_oneof![
        (0u64..=300).prop_map(Duration::from_secs),
        (0u64..=300_000).prop_map(Duration::from_millis),
    ]
}

fn script_strategy(n: usize) -> impl Strategy<Value = Script> {
    prop_oneof![
        Just(Script::Frozen),
        (1..=n).prop_map(Script::JumpAfter),
        (1..=60usize).prop_map(Script::JumpAfter),
        prop::collection::vec(0u64..=120_000, 1..6).prop_map(Script::Steps),
    ]
}

proptest! {
    // Each case writes a small project and runs the engine; 100 cases.
    #![proptest_config(ProptestConfig::with_cases(100))]

    // Feature: sast-cross-file-speed, Property 4: Exactly one budget warning on expiry
    #[test]
    fn exactly_one_budget_warning_on_expiry(
        (n, budget, script) in (2usize..=6).prop_flat_map(|n| {
            (Just(n), budget_strategy(), script_strategy(n))
        })
    ) {
        let files = chain(n);
        // Reference: a frozen clock and an hour of budget never expires.
        let full = run(&files, Duration::from_secs(3600), &Script::Frozen);
        prop_assert!(full.warnings.is_empty(), "{:?}", full.warnings);
        prop_assert!(!full.cross.is_empty());

        let got = run(&files, budget, &script);
        let warns: Vec<_> = got
            .warnings
            .iter()
            .filter(|w| w.code == "cross_file_budget")
            .collect();
        prop_assert!(warns.len() <= 1, "{warns:?}");

        // Expiry is certain when the clock jumps within the first round's
        // calls, or when the budget is zero (a frozen clock is already at
        // the deadline).
        let certain = matches!(script, Script::JumpAfter(k) if k <= n)
            || budget.is_zero();
        if certain {
            prop_assert_eq!(warns.len(), 1, "{:?}", got.warnings);
        }
        if matches!(script, Script::Frozen) && !budget.is_zero() {
            prop_assert!(warns.is_empty(), "{warns:?}");
        }
        if let Some(w) = warns.first() {
            prop_assert!(w.message.contains(&fmt(budget)), "{}", w.message);
            let linked = format!("{n} linked files");
            prop_assert!(w.message.contains(&linked), "{}", w.message);
        }
        // Partial results are sound: nothing the expired run reports is
        // missing from the complete run.
        prop_assert!(got.cross.is_subset(&full.cross));
        if warns.is_empty() {
            prop_assert_eq!(&got.cross, &full.cross);
        }
    }
}
