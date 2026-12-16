//! Wire types for the `--progress` stream: newline-delimited JSON written to
//! file descriptor 3 while a scan runs.
//!
//! Only additive changes (new optional fields, new variants under existing
//! tags) keep [`SCHEMA_VERSION`]; a breaking change bumps it.

use std::io::Write;
use std::sync::{Mutex, MutexGuard};
use std::time::{Duration, Instant, SystemTime, UNIX_EPOCH};

use serde::{Deserialize, Serialize};

/// Current `schema_version` of every [`ProgressLine`].
pub const SCHEMA_VERSION: u32 = 1;

/// One line of the progress stream.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(tag = "type", rename_all = "snake_case")]
pub enum ProgressLine {
    /// Overall completion, 0 to 100.
    Progress {
        schema_version: u32,
        ts: String,
        percent: u8,
    },
    /// A scan event.
    Event {
        schema_version: u32,
        ts: String,
        event: ScanEvent,
    },
}

/// An event emitted during a scan.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(tag = "kind", rename_all = "snake_case")]
pub enum ScanEvent {
    EngineStart {
        engine: String,
    },
    EngineEnd {
        engine: String,
        status: EngineEndStatus,
    },
    /// File being processed, relative to the scan root.
    File {
        path: String,
    },
    Warning {
        message: String,
    },
}

/// How an engine finished.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum EngineEndStatus {
    Ran,
    Skipped,
    Failed,
}

impl ProgressLine {
    /// A `progress` line with the current schema version.
    #[must_use]
    pub fn progress(ts: impl Into<String>, percent: u8) -> Self {
        Self::Progress {
            schema_version: SCHEMA_VERSION,
            ts: ts.into(),
            percent,
        }
    }

    /// An `event` line with the current schema version.
    #[must_use]
    pub fn event(ts: impl Into<String>, event: ScanEvent) -> Self {
        Self::Event {
            schema_version: SCHEMA_VERSION,
            ts: ts.into(),
            event,
        }
    }
}

/// Minimum spacing between file events: at most 10 per second (Req 5.9).
pub const FILE_EVENT_INTERVAL: Duration = Duration::from_millis(100);
/// Highest percent reported before the scan ends; 100 is reserved for the
/// final line.
const MAX_RUNNING_PERCENT: u8 = 99;

/// Writes the progress stream: one JSON object per line.
///
/// Percent never decreases and stays within 0..=100. File events are
/// coalesced to at most one per [`FILE_EVENT_INTERVAL`]: the first file after
/// a quiet period is written at once, later files only replace the held
/// path, and the held path is written once the interval has passed (on the
/// next event, or at [`ProgressSink::finish`]). A failing writer disables
/// the sink; progress never affects the scan.
pub struct ProgressSink {
    inner: Mutex<Inner>,
}

struct Inner {
    out: Box<dyn Write + Send>,
    broken: bool,
    max_percent_seen: u8,
    engines_total: usize,
    engines_ended: usize,
    last_file_emit: Option<Instant>,
    pending_file: Option<String>,
}

impl ProgressSink {
    /// A sink writing to `out`.
    pub fn new(out: Box<dyn Write + Send>) -> Self {
        Self {
            inner: Mutex::new(Inner {
                out,
                broken: false,
                max_percent_seen: 0,
                engines_total: 0,
                engines_ended: 0,
                last_file_emit: None,
                pending_file: None,
            }),
        }
    }

    fn lock(&self) -> MutexGuard<'_, Inner> {
        self.inner.lock().unwrap_or_else(|p| p.into_inner())
    }

    /// Sets how many engines will report an end; percent is
    /// `ended / total` until the final line.
    pub fn set_engine_total(&self, total: usize) {
        self.lock().engines_total = total;
    }

    /// Reports a percent; the value written is the highest seen so far,
    /// clamped to 0..=100.
    pub fn percent(&self, percent: u8) {
        self.lock().write_percent(percent.min(100), false);
    }

    /// An engine is about to run.
    pub fn engine_start(&self, engine: &str) {
        let mut g = self.lock();
        g.flush_due(Instant::now());
        g.write_event(ScanEvent::EngineStart {
            engine: engine.to_owned(),
        });
    }

    /// An engine finished. Writes the event, then the updated percent.
    pub fn engine_end(&self, engine: &str, status: EngineEndStatus) {
        let mut g = self.lock();
        g.flush_due(Instant::now());
        g.write_event(ScanEvent::EngineEnd {
            engine: engine.to_owned(),
            status,
        });
        g.engines_ended += 1;
        if g.engines_total > 0 {
            let pct =
                (g.engines_ended * 100 / g.engines_total).min(usize::from(MAX_RUNNING_PERCENT));
            g.write_percent(u8::try_from(pct).unwrap_or(MAX_RUNNING_PERCENT), false);
        }
    }

    /// A warning event.
    pub fn warning(&self, message: &str) {
        let mut g = self.lock();
        g.flush_due(Instant::now());
        g.write_event(ScanEvent::Warning {
            message: message.to_owned(),
        });
    }

    /// An informational note, such as "code: linked 3 of 10 files".
    ///
    /// Sent as a `warning` event, the only free-text kind consumers accept;
    /// consumers show the message and must not treat it as a problem.
    pub fn note(&self, message: &str) {
        self.warning(message);
    }
    /// Reports progress inside the slot of the engine that is running: the
    /// percent is `(ended + fraction) / total`, below the final 100. Needs
    /// [`ProgressSink::set_engine_total`]; like [`ProgressSink::percent`] the
    /// written value never decreases.
    pub fn engine_fraction(&self, fraction: f64) {
        let mut g = self.lock();
        if g.engines_total == 0 {
            return;
        }
        let f = if fraction.is_finite() {
            fraction.clamp(0.0, 1.0)
        } else {
            0.0
        };
        let share = (g.engines_ended as f64 + f) * 100.0 / g.engines_total as f64;
        #[allow(clippy::cast_possible_truncation, clippy::cast_sign_loss)]
        let pct = (share as u64).min(u64::from(MAX_RUNNING_PERCENT)) as u8;
        g.write_percent(pct, false);
    }
    /// A file is being processed; `path` is relative to the scan root.
    pub fn file(&self, path: &str) {
        self.file_at(path, Instant::now());
    }

    /// [`ProgressSink::file`] with an explicit clock reading.
    pub fn file_at(&self, path: &str, now: Instant) {
        let mut g = self.lock();
        g.flush_due(now);
        if g.file_slot_open(now) {
            g.last_file_emit = Some(now);
            g.write_event(ScanEvent::File {
                path: path.to_owned(),
            });
        } else {
            g.pending_file = Some(path.to_owned());
        }
    }

    /// Ends the stream: writes any held file path (waiting out the rest of
    /// its interval), then one `percent: 100` line.
    pub fn finish(&self) {
        let mut g = self.lock();
        if g.pending_file.is_some() {
            if let Some(last) = g.last_file_emit {
                let wait = FILE_EVENT_INTERVAL.saturating_sub(last.elapsed());
                if !wait.is_zero() {
                    std::thread::sleep(wait);
                }
            }
            if let Some(path) = g.pending_file.take() {
                g.last_file_emit = Some(Instant::now());
                g.write_event(ScanEvent::File { path });
            }
        }
        g.write_percent(100, true);
    }
}

impl Inner {
    fn file_slot_open(&self, now: Instant) -> bool {
        self.last_file_emit
            .is_none_or(|t| now.saturating_duration_since(t) >= FILE_EVENT_INTERVAL)
    }

    fn flush_due(&mut self, now: Instant) {
        if self.pending_file.is_some()
            && self.file_slot_open(now)
            && let Some(path) = self.pending_file.take()
        {
            self.last_file_emit = Some(now);
            self.write_event(ScanEvent::File { path });
        }
    }

    fn write_event(&mut self, event: ScanEvent) {
        self.write_line(&ProgressLine::event(now_rfc3339(), event));
    }

    fn write_percent(&mut self, percent: u8, force: bool) {
        let p = percent.max(self.max_percent_seen);
        if !force && p == self.max_percent_seen && self.max_percent_seen != 0 {
            return;
        }
        self.max_percent_seen = p;
        self.write_line(&ProgressLine::progress(now_rfc3339(), p));
    }

    fn write_line(&mut self, line: &ProgressLine) {
        if self.broken {
            return;
        }
        let Ok(mut json) = serde_json::to_vec(line) else {
            return;
        };
        json.push(b'\n');
        if self
            .out
            .write_all(&json)
            .and_then(|()| self.out.flush())
            .is_err()
        {
            self.broken = true;
        }
    }
}

/// The current UTC time as `YYYY-MM-DDTHH:MM:SS.mmmZ`.
fn now_rfc3339() -> String {
    let d = SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .unwrap_or_default();
    format_rfc3339(d.as_secs(), d.subsec_millis())
}

fn format_rfc3339(secs: u64, millis: u32) -> String {
    let days = i64::try_from(secs / 86_400).unwrap_or(0);
    let rem = secs % 86_400;
    // Civil-from-days (Howard Hinnant).
    let z = days + 719_468;
    let era = z.div_euclid(146_097);
    let doe = z.rem_euclid(146_097);
    let yoe = (doe - doe / 1_460 + doe / 36_524 - doe / 146_096) / 365;
    let doy = doe - (365 * yoe + yoe / 4 - yoe / 100);
    let mp = (5 * doy + 2) / 153;
    let day = doy - (153 * mp + 2) / 5 + 1;
    let month = if mp < 10 { mp + 3 } else { mp - 9 };
    let year = yoe + era * 400 + i64::from(month <= 2);
    format!(
        "{year:04}-{month:02}-{day:02}T{:02}:{:02}:{:02}.{millis:03}Z",
        rem / 3_600,
        rem % 3_600 / 60,
        rem % 60
    )
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::sync::Arc;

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
    fn lines(b: &Buf) -> Vec<ProgressLine> {
        let raw = b.0.lock().unwrap().clone();
        String::from_utf8(raw)
            .unwrap()
            .lines()
            .map(|l| serde_json::from_str(l).unwrap())
            .collect()
    }
    fn file_paths(b: &Buf) -> Vec<String> {
        lines(b)
            .into_iter()
            .filter_map(|l| match l {
                ProgressLine::Event {
                    event: ScanEvent::File { path },
                    ..
                } => Some(path),
                _ => None,
            })
            .collect()
    }

    #[test]
    fn rfc3339_known_instants() {
        assert_eq!(format_rfc3339(0, 0), "1970-01-01T00:00:00.000Z");
        assert_eq!(format_rfc3339(1_709_210_096, 7), "2024-02-29T12:34:56.007Z");
    }

    #[test]
    fn file_burst_emits_first_and_last_within_rate() {
        let buf = Buf::default();
        let sink = ProgressSink::new(Box::new(buf.clone()));
        let t0 = Instant::now();
        for i in 0..50u64 {
            sink.file_at(&format!("f{i}"), t0 + Duration::from_millis(i));
        }
        // Burst of 50 files in 50ms: only the first is written so far.
        assert_eq!(file_paths(&buf), vec!["f0"]);
        sink.file_at("f50", t0 + Duration::from_millis(100));
        // Window elapsed: the held path f49 is written, f50 is held.
        assert_eq!(file_paths(&buf), vec!["f0", "f49"]);
        sink.finish();
        assert_eq!(file_paths(&buf).last().map(String::as_str), Some("f50"));
    }

    #[test]
    fn percent_is_monotonic_and_ends_at_100() {
        let buf = Buf::default();
        let sink = ProgressSink::new(Box::new(buf.clone()));
        sink.set_engine_total(2);
        sink.percent(30);
        sink.percent(10);
        sink.engine_start("secrets");
        sink.engine_end("secrets", EngineEndStatus::Ran);
        sink.engine_end("sast", EngineEndStatus::Skipped);
        sink.finish();
        let ls = lines(&buf);
        let pcts: Vec<u8> = ls
            .iter()
            .filter_map(|l| match l {
                ProgressLine::Progress { percent, .. } => Some(*percent),
                _ => None,
            })
            .collect();
        assert_eq!(pcts, vec![30, 50, 99, 100]);
        assert!(matches!(
            ls.last(),
            Some(ProgressLine::Progress { percent: 100, .. })
        ));
    }

    #[test]
    fn engine_fraction_maps_into_slot_and_stays_below_100() {
        let buf = Buf::default();
        let sink = ProgressSink::new(Box::new(buf.clone()));
        sink.engine_fraction(0.5); // no total yet: ignored
        sink.set_engine_total(4);
        sink.engine_end("secrets", EngineEndStatus::Ran);
        sink.engine_fraction(0.5);
        sink.engine_fraction(0.2); // lower: not written
        sink.engine_fraction(7.0); // clamped to the slot end
        sink.engine_end("a", EngineEndStatus::Ran);
        sink.engine_end("b", EngineEndStatus::Ran);
        sink.engine_fraction(1.0);
        let pcts: Vec<u8> = lines(&buf)
            .iter()
            .filter_map(|l| match l {
                ProgressLine::Progress { percent, .. } => Some(*percent),
                _ => None,
            })
            .collect();
        assert_eq!(pcts, vec![25, 37, 50, 75, 99]);
    }
    #[test]
    fn note_is_a_warning_event() {
        let buf = Buf::default();
        ProgressSink::new(Box::new(buf.clone())).note("hello");
        assert!(matches!(
            lines(&buf).as_slice(),
            [ProgressLine::Event { event: ScanEvent::Warning { message }, .. }] if message == "hello"
        ));
    }
    #[test]
    fn progress_line_wire_shape() {
        let line = ProgressLine::progress("2024-01-01T00:00:00Z", 42);
        assert_eq!(
            serde_json::to_string(&line).unwrap(),
            r#"{"type":"progress","schema_version":1,"ts":"2024-01-01T00:00:00Z","percent":42}"#
        );
    }

    #[test]
    fn event_line_round_trips() {
        let line = ProgressLine::event(
            "t",
            ScanEvent::EngineEnd {
                engine: "secrets".into(),
                status: EngineEndStatus::Skipped,
            },
        );
        let json = serde_json::to_string(&line).unwrap();
        assert_eq!(
            json,
            r#"{"type":"event","schema_version":1,"ts":"t","event":{"kind":"engine_end","engine":"secrets","status":"skipped"}}"#
        );
        assert_eq!(serde_json::from_str::<ProgressLine>(&json).unwrap(), line);
    }
}
