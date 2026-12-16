//! Property 12: file paths in `--progress` file events are project-relative.
//!
//! **Validates: Requirements 5.3**
use std::collections::BTreeSet;
use std::io::Write;
use std::path::PathBuf;
use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::{Arc, Mutex, OnceLock};

use bellu_scan_config::{IgnoreDate, Settings};
use bellu_scan_core::progress::{ProgressLine, ProgressSink, ScanEvent};
use bellu_scan_core::{
    Budget, Engine, EngineError, EngineName, EngineOutcome, Interest, Orchestrator, PrepareError,
    ScanContext, ScanRequest, Sink,
};
use bellu_scan_rules::RulePack;
use bellu_scan_walker::{FileInput, FileMeta};
use proptest::prelude::*;

static N: AtomicU64 = AtomicU64::new(0);

struct Dir(PathBuf);
impl Dir {
    fn new() -> Self {
        let n = N.fetch_add(1, Ordering::Relaxed);
        let p = std::env::temp_dir().join(format!("bellu-fp-{}-{n}", std::process::id()));
        let _ = std::fs::remove_dir_all(&p);
        std::fs::create_dir_all(&p).unwrap();
        Dir(p)
    }
}
impl Drop for Dir {
    fn drop(&mut self) {
        let _ = std::fs::remove_dir_all(&self.0);
    }
}

/// Engine that wants every text file and reports nothing.
struct Quiet;
impl Engine for Quiet {
    fn name(&self) -> EngineName {
        EngineName::Secrets
    }
    fn version(&self) -> &'static str {
        "1"
    }
    fn wants(&self, _: &FileMeta) -> Interest {
        Interest::Text
    }
    fn prepare(&self, _: &ScanContext) -> Result<(), PrepareError> {
        Ok(())
    }
    fn scan_file(
        &self,
        _: &ScanContext,
        _: &FileInput,
        _: &Budget,
        _: &mut dyn Sink,
    ) -> Result<(), EngineError> {
        Ok(())
    }
    fn finish(&self, _: &ScanContext, _: &mut dyn Sink) -> Result<EngineOutcome, EngineError> {
        Ok(EngineOutcome::ran())
    }
}

#[derive(Clone)]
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

fn pack() -> Arc<RulePack> {
    static PACK: OnceLock<Arc<RulePack>> = OnceLock::new();
    Arc::clone(PACK.get_or_init(|| Arc::new(RulePack::builtin().unwrap())))
}

/// Runs a scan of `files` (relative paths) and returns the file-event paths
/// plus the canonical root string.
fn run(files: &BTreeSet<String>) -> (Vec<String>, String) {
    let dir = Dir::new();
    for f in files {
        let p = dir.0.join(f);
        std::fs::create_dir_all(p.parent().unwrap()).unwrap();
        std::fs::write(p, "hello\n").unwrap();
    }
    let root = dir.0.canonicalize().unwrap();
    let buf = Buf(Arc::new(Mutex::new(Vec::new())));
    let sink = Arc::new(ProgressSink::new(Box::new(buf.clone())));
    let mut settings = Settings::defaults(None);
    settings.engines = [EngineName::Secrets].into_iter().collect();
    let req = ScanRequest {
        target: root.clone(),
        settings,
        threads: None,
        fail_on: None,
        rules: pack(),
        ignore_file: None,
        cache: None,
        tool_version: "0.0.0-test".into(),
        today: IgnoreDate::new(2025, 1, 1).unwrap(),
    };
    Orchestrator::new(vec![Arc::new(Quiet)])
        .stream_progress(Arc::clone(&sink))
        .run(req)
        .unwrap();
    sink.finish();
    let text = String::from_utf8(buf.0.lock().unwrap().clone()).unwrap();
    let paths = text
        .lines()
        .filter_map(|l| match serde_json::from_str::<ProgressLine>(l).unwrap() {
            ProgressLine::Event {
                event: ScanEvent::File { path },
                ..
            } => Some(path),
            _ => None,
        })
        .collect();
    (paths, root.to_string_lossy().into_owned())
}

fn rel_path() -> impl Strategy<Value = String> {
    (
        prop::collection::vec("[a-z]{1,4}", 0..3),
        "[a-z]{1,5}\\.txt",
    )
        .prop_map(|(dirs, name)| {
            let mut p = dirs.join("/");
            if !p.is_empty() {
                p.push('/');
            }
            p + &name
        })
}

proptest! {
    // Each case scans a real tempdir and `finish` may wait up to 100 ms for
    // the coalesced file event, so the case count stays at 100 with small trees.
    #![proptest_config(ProptestConfig::with_cases(100))]

    #[test]
    fn file_events_are_project_relative(
        files in prop::collection::btree_set(rel_path(), 1..6)
    ) {
        // A file name equal to a directory name of another entry cannot coexist.
        let conflict = files.iter().any(|a| files.iter().any(|b| b.starts_with(&format!("{a}/"))));
        prop_assume!(!conflict);
        let (paths, root) = run(&files);
        prop_assert!(!paths.is_empty());
        for p in &paths {
            prop_assert!(!p.starts_with('/'), "absolute: {p}");
            prop_assert!(!p.starts_with(&root), "root-prefixed: {p}");
            prop_assert!(files.contains(p), "not in tree: {p}");
        }
    }
}
