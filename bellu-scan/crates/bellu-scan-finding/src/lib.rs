//! `bellu-scan-finding`: Finding, Kind, Severity, Report and related types
//! for bellu-scan (Finding_Format, schema 1.0).
//!
//! Every Engine builds Findings through [`Finding::new`], which enforces the
//! format's invariants: Target-relative `/` paths, `1 ≤ start_line ≤
//! end_line`, evidence of at most 1000 characters, redacted secrets, a
//! line-independent `stable_id`, and sorted, distinct `tags` and `engines`.
//!
//! Post-processing helpers: [`severity_from_cvss`] (CVSS bands), [`dedupe`]
//! and [`sort_findings`]. [`output_schema`] generates the published JSON
//! Schema.

mod baseline;
mod context;
mod crypto;
mod cvss;
mod dedupe;
mod details;
mod finding;
mod fix;
mod ids;
mod kind;
mod location;
mod report;
mod schema;
mod severity;
mod text;

pub use baseline::{BASELINE_VERSION, Baseline, BaselineError};
pub use context::{CONTEXT_LINES, context_window};
pub use crypto::{
    ALGORITHM_TAG_PREFIX, AlgorithmInfo, CRYPTO_ALGORITHMS, Cnsa2Status, CryptoAsset,
    CryptoAssetKind, CryptoFormat, CryptoOccurrence, KEY_BITS_TAG_PREFIX, PARAMETER_SET_TAG_PREFIX,
    algorithm_info, cnsa2_guidance, cnsa2_status, merge_crypto_assets, nist_quantum_level,
};
pub use cvss::{WARN_INVALID_CVSS, cvss_band, severity_from_cvss};
pub use dedupe::{DedupeKey, dedupe, output_order, sort_findings};
pub use details::{
    AdvisorySource, AiInventoryDetails, CodeDetails, DataClassificationDetails, Details,
    MisconfigurationDetails, Reachable, Relationship, SbomDetails, SecretDetails, TraceStep,
    TraceStepKind, Verification, VulnerabilityDetails,
};
pub use finding::{Finding, FindingError, NewFinding};
pub use fix::{Applied, FixEdit, FixOverlap, FixSuggestion, apply_edits, content_digest};
pub use ids::{
    FingerprintSource, evidence_fingerprint, fingerprint, is_stable_id, sha256_hex, stable_id,
    to_hex,
};
pub use kind::{Engine, Kind, UnknownName};
pub use location::{LineRange, LocationError, RelPath};
pub use report::{
    Dependency, EngineState, EngineStatus, MissingReason, Package, Report, SCHEMA_VERSION,
    SkipReason, Skipped, SuppressedFinding, Suppression, SuppressionSource, TOOL_NAME, Tool,
    Warning,
};
pub use schema::{OUTPUT_SCHEMA_FILE, output_schema, output_schema_text};
pub use severity::Severity;
pub use text::{
    MAX_EVIDENCE_CHARS, REDACTION_KEEP, REDACTION_MASK, REDACTION_SHORT_MAX, TRUNCATION_MARKER,
    normalize_ws, redact, redact_in, truncate_evidence,
};
