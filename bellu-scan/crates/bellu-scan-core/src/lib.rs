//! `bellu-scan-core`: the Engine contract, the Orchestrator, argument
//! validation and exit codes for bellu-scan.
//!
//! The crate depends on the finding, config, walker, cache and rules crates
//! and on no Engine crate; Engines depend on it (design "Dependency
//! direction").

mod args;
mod compliance;
mod engine;
mod exit;
pub mod image;
mod orchestrator;
mod plan;
pub mod progress;
mod vex;

pub use args::{SELECTABLE_ENGINES, UsageError, parse_engines, parse_severity, parse_threads};
/// The Engine names of the Finding_Format, as used by `--engines`.
pub use bellu_scan_finding::Engine as EngineName;
pub use bellu_scan_walker::GitMode;
pub use compliance::{ControlRow, MappedRule, compliance_rows, render_compliance};
pub use engine::{
    Artifact, ArtifactStore, Budget, BufferSink, Engine, EngineError, EngineOutcome, Interest,
    NetPolicy, PrepareError, RawFinding, ScanContext, Sink,
};
pub use exit::{ExitCode, exit_code};
pub use orchestrator::{
    IncrementalStats, Orchestrator, PER_FILE_BUDGET, ScanError, ScanOutcome, ScanRequest,
    StreamSink, WARN_BASELINE_SUPPRESSED, WARN_ENGINE_ERROR, WARN_FILE_TIMEOUT, WARN_PARSER_PANIC,
};
pub use vex::{TAG_VEX_UNDER_INVESTIGATION, VexSource, VexVerdict, apply_vex};
