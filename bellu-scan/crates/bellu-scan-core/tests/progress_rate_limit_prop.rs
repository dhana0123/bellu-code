//! Property 14: File-progress rate limiting preserves the final file.
//!
//! **Validates: Requirements 5.9**
use std::io::Write;
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};

use bellu_scan_core::progress::{FILE_EVENT_INTERVAL, ProgressLine, ProgressSink, ScanEvent};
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

fn file_paths(b: &Buf) -> Vec<String> {
    let raw = b.0.lock().unwrap().clone();
    String::from_utf8(raw)
        .unwrap()
        .lines()
        .filter_map(|l| match serde_json::from_str::<ProgressLine>(l).unwrap() {
            ProgressLine::Event {
                event: ScanEvent::File { path },
                ..
            } => Some(path),
            _ => None,
        })
        .collect()
}

proptest! {
    #![proptest_config(ProptestConfig::with_cases(100))]

    #[test]
    fn rate_limited_and_final_file_preserved(
        gaps in proptest::collection::vec(0u64..250, 1..60),
    ) {
        let buf = Buf::default();
        let sink = ProgressSink::new(Box::new(buf.clone()));
        let t0 = Instant::now();

        // Synthetic emission time (ms) of each file line written during a call.
        let mut emit_times: Vec<u64> = Vec::new();
        let mut seen = 0usize;
        let mut offset = 0u64;
        let n = gaps.len();
        for (i, gap) in gaps.iter().enumerate() {
            offset += gap;
            sink.file_at(&format!("f{i}"), t0 + Duration::from_millis(offset));
            let now_count = file_paths(&buf).len();
            for _ in seen..now_count {
                emit_times.push(offset);
            }
            seen = now_count;
        }
        // At most one file line per call.
        prop_assert!(seen <= n);

        let interval = FILE_EVENT_INTERVAL.as_millis() as u64;
        // Consecutive emissions are at least one interval apart.
        for w in emit_times.windows(2) {
            prop_assert!(w[1] - w[0] >= interval, "emissions too close: {:?}", w);
        }
        // Hence at most 10 per one-second window.
        for i in 0..emit_times.len() {
            let in_window = emit_times[i..]
                .iter()
                .take_while(|t| **t - emit_times[i] < 1000)
                .count();
            prop_assert!(in_window <= 10, "{in_window} lines in one second");
        }

        sink.finish();
        let paths = file_paths(&buf);
        prop_assert_eq!(paths.last().cloned(), Some(format!("f{}", n - 1)));
        // Each path is written at most once, in input order.
        let idx: Vec<usize> = paths.iter().map(|p| p[1..].parse().unwrap()).collect();
        prop_assert!(idx.windows(2).all(|w| w[0] < w[1]));
    }
}
