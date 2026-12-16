//! Property test for engine lifecycle events in the progress stream
//! (Property 11), through the Orchestrator with stub Engines.
use std::collections::BTreeSet;
use std::io::Write;
use std::sync::{Arc, Mutex, OnceLock};

use bellu_scan_config::{IgnoreDate, Settings};
use bellu_scan_core::progress::{EngineEndStatus, ProgressLine, ProgressSink, ScanEvent};
use bellu_scan_core::{
    Budget, Engine, EngineError, EngineName, EngineOutcome, Interest, Orchestrator, PrepareError,
    ScanContext, ScanRequest, Sink,
};
use bellu_scan_rules::RulePack;
use bellu_scan_walker::{FileInput, FileMeta};
use proptest::prelude::*;

#[derive(Debug, Clone, Copy)]
enum Behavior {
    Ran,
    Skipped,
    FailedOutcome,
    Err,
    Panic,
}

const NO_REQ: &[EngineName] = &[];
const REQ_SBOM: &[EngineName] = &[EngineName::Sbom];
const REQ_CODE: &[EngineName] = &[EngineName::Code];
const REQ_SECRETS: &[EngineName] = &[EngineName::Secrets];
const REQ_VULN: &[EngineName] = &[EngineName::Vuln];
const REQS: [&[EngineName]; 5] = [NO_REQ, REQ_SBOM, REQ_CODE, REQ_SECRETS, REQ_VULN];

struct Stub {
    name: EngineName,
    requires: &'static [EngineName],
    behavior: Behavior,
}

impl Engine for Stub {
    fn name(&self) -> EngineName {
        self.name
    }
    fn version(&self) -> &'static str {
        "1"
    }
    fn requires(&self) -> &'static [EngineName] {
        self.requires
    }
    fn wants(&self, _: &FileMeta) -> Interest {
        Interest::Skip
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
        match self.behavior {
            Behavior::Ran => Ok(EngineOutcome::ran()),
            Behavior::Skipped => Ok(EngineOutcome::skipped("nothing to do")),
            Behavior::FailedOutcome => Ok(EngineOutcome::failed("broken")),
            Behavior::Err => Err(EngineError::new("boom")),
            Behavior::Panic => panic!("stub panic"),
        }
    }
}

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

fn pack() -> Arc<RulePack> {
    static PACK: OnceLock<Arc<RulePack>> = OnceLock::new();
    Arc::clone(PACK.get_or_init(|| Arc::new(RulePack::builtin().unwrap())))
}

/// Runs the scan and returns the engine events in stream order.
fn run(
    engines: &[(EngineName, usize, Behavior)],
    selected: &BTreeSet<EngineName>,
) -> Vec<(String, Option<EngineEndStatus>)> {
    let stubs: Vec<Arc<dyn Engine>> = engines
        .iter()
        .map(|&(name, req, behavior)| {
            Arc::new(Stub {
                name,
                requires: REQS[req],
                behavior,
            }) as Arc<dyn Engine>
        })
        .collect();
    let buf = Buf::default();
    let sink = Arc::new(ProgressSink::new(Box::new(buf.clone())));
    let mut settings = Settings::defaults(None);
    settings.engines = selected.clone();
    let req = ScanRequest {
        target: std::env::temp_dir(),
        settings,
        threads: None,
        fail_on: None,
        rules: pack(),
        ignore_file: None,
        cache: None,
        tool_version: "0.0.0-test".into(),
        today: IgnoreDate::new(2025, 1, 1).unwrap(),
    };
    Orchestrator::new(stubs)
        .no_walk()
        .stream_progress(sink)
        .run(req)
        .expect("scan runs");
    let text = String::from_utf8(buf.0.lock().unwrap().clone()).unwrap();
    text.lines()
        .filter_map(|l| match serde_json::from_str::<ProgressLine>(l).unwrap() {
            ProgressLine::Event {
                event: ScanEvent::EngineStart { engine },
                ..
            } => Some((engine, None)),
            ProgressLine::Event {
                event: ScanEvent::EngineEnd { engine, status },
                ..
            } => Some((engine, Some(status))),
            _ => None,
        })
        .collect()
}

fn behavior() -> impl Strategy<Value = Behavior> {
    prop_oneof![
        Just(Behavior::Ran),
        Just(Behavior::Skipped),
        Just(Behavior::FailedOutcome),
        Just(Behavior::Err),
        Just(Behavior::Panic),
    ]
}

proptest! {
    #![proptest_config(ProptestConfig::with_cases(200))]

    // Feature: project-scan-dashboard, Property 11: Engine lifecycle events
    /// **Validates: Requirements 5.2**
    #[test]
    fn prop11_engine_lifecycle_events(
        // Per engine name: registered?, requirement choice, behaviour, selected?
        cfg in prop::collection::vec(
            (any::<bool>(), 0usize..REQS.len(), behavior(), any::<bool>()),
            EngineName::ALL.len(),
        ),
    ) {
        let mut engines = Vec::new();
        let mut selected = BTreeSet::new();
        for (name, &(registered, req, b, sel)) in EngineName::ALL.iter().zip(&cfg) {
            if registered {
                engines.push((*name, req, b));
            }
            if sel {
                selected.insert(*name);
            }
        }
        let events = run(&engines, &selected);

        // Every registered engine selected to run: a start and exactly one end.
        for (name, _, _) in &engines {
            if !selected.contains(name) {
                continue;
            }
            let n = name.to_string();
            let starts = events.iter().filter(|(e, s)| *e == n && s.is_none()).count();
            let ends = events.iter().filter(|(e, s)| *e == n && s.is_some()).count();
            prop_assert!(starts >= 1, "{n}: no start event in {events:?}");
            prop_assert_eq!(ends, 1, "{}: end count in {:?}", n, events);
            let start_at = events.iter().position(|(e, s)| *e == n && s.is_none()).unwrap();
            let end_at = events.iter().position(|(e, s)| *e == n && s.is_some()).unwrap();
            prop_assert!(start_at < end_at, "{n}: end before start in {events:?}");
        }
        // No engine ends without starting or ends twice (required engines included).
        for (n, s) in &events {
            if s.is_some() {
                let ends = events.iter().filter(|(e, s)| e == n && s.is_some()).count();
                let starts = events.iter().filter(|(e, s)| e == n && s.is_none()).count();
                prop_assert_eq!(ends, 1, "{} ends in {:?}", n, events);
                prop_assert!(starts >= 1, "{n} ended without start in {events:?}");
            }
        }
    }
}
