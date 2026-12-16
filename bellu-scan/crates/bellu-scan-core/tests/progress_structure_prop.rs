//! Property 10: Progress_Line structure and ordering.
//!
//! **Validates: Requirements 5.4, 5.5, 5.6**
use std::io::Write;
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};

use bellu_scan_core::progress::{EngineEndStatus, ProgressSink};
use proptest::prelude::*;

#[derive(Clone, Default)]
struct Buf(Arc<Mutex<Vec<u8>>>);

impl Write for Buf {
    fn write(&mut self, b: &[u8]) -> std::io::Result<usize> {
        self.0.lock().unwrap().extend_from_slice(b);
        Ok(b.len())
    }
    fn flush(&mut self) -> std::io::Result<()> {
        Ok(())
    }
}

#[derive(Debug, Clone)]
enum Op {
    Total(usize),
    Percent(u8),
    Start(String),
    End(String, u8),
    Warn(String),
    File(String, u64),
}

fn op() -> impl Strategy<Value = Op> {
    prop_oneof![
        (0usize..6).prop_map(Op::Total),
        any::<u8>().prop_map(Op::Percent),
        "[a-z]{1,8}".prop_map(Op::Start),
        ("[a-z]{1,8}", 0u8..3).prop_map(|(e, s)| Op::End(e, s)),
        "[ -~]{0,20}".prop_map(Op::Warn),
        ("[a-z/._]{1,16}", 0u64..5_000).prop_map(|(p, ms)| Op::File(p, ms)),
    ]
}

proptest! {
    #![proptest_config(ProptestConfig::with_cases(128))]

    #[test]
    fn progress_stream_structure(ops in proptest::collection::vec(op(), 0..60)) {
        let buf = Buf::default();
        let sink = ProgressSink::new(Box::new(buf.clone()));
        // Base in the past so `finish` never needs to sleep.
        let base = Instant::now()
            .checked_sub(Duration::from_secs(60))
            .unwrap_or_else(Instant::now);
        let mut clock = 0u64;
        for o in &ops {
            match o {
                Op::Total(n) => sink.set_engine_total(*n),
                Op::Percent(p) => sink.percent(*p),
                Op::Start(e) => sink.engine_start(e),
                Op::End(e, s) => sink.engine_end(e, match s {
                    0 => EngineEndStatus::Ran,
                    1 => EngineEndStatus::Skipped,
                    _ => EngineEndStatus::Failed,
                }),
                Op::Warn(m) => sink.warning(m),
                Op::File(p, ms) => {
                    clock = clock.max(*ms);
                    sink.file_at(p, base + Duration::from_millis(clock));
                }
            }
        }
        sink.finish();

        let raw = String::from_utf8(buf.0.lock().unwrap().clone()).unwrap();
        let values: Vec<serde_json::Value> = raw
            .lines()
            .map(|l| serde_json::from_str(l).expect("line is JSON"))
            .collect();
        prop_assert!(!values.is_empty());

        let mut last_pct: Option<u64> = None;
        for v in &values {
            prop_assert!(v.get("schema_version").is_some_and(serde_json::Value::is_u64));
            prop_assert!(v.get("ts").is_some_and(serde_json::Value::is_string));
            let ty = v.get("type").and_then(serde_json::Value::as_str);
            prop_assert!(matches!(ty, Some("progress" | "event")));
            if ty == Some("progress") {
                let p = v["percent"].as_u64().expect("percent is integer");
                prop_assert!(p <= 100);
                if let Some(prev) = last_pct {
                    prop_assert!(p >= prev, "percent decreased: {prev} -> {p}");
                }
                last_pct = Some(p);
            }
        }
        let last = values.last().unwrap();
        prop_assert_eq!(last["type"].as_str(), Some("progress"));
        prop_assert_eq!(last["percent"].as_u64(), Some(100));
    }
}
