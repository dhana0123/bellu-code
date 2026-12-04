//! `bellu-scan-crypto`: the Crypto_Engine (Requirement 29).
//!
//! * Source rules (`rules/crypto/`, [`source`]): weak hash, weak cipher, ECB,
//!   short RSA keys, hard-coded IV or key, and a public-key inventory, run on
//!   the SAST matcher and parse API. [`pq`] adds an inventory of post-quantum
//!   algorithm names (ML-KEM, ML-DSA, SLH-DSA, XMSS, LMS). Findings are Kind `code` with tag `crypto`.
//! * Certificates and keys ([`material`]): PEM and DER files are parsed in
//!   `finish`, with one run-wide clock, so expiry never depends on the file
//!   cache (Req 7.16).
//!
//! Study note: `~/scanner-ref/notes/crypto.md`.
mod algorithms;
mod checks;
mod material;
mod pq;
mod source;
pub use algorithms::{ALGORITHMS, Algorithm, Family, Weakness, fold_string, weak_transformation};
use bellu_scan_core::{
    Budget, Engine, EngineError, EngineOutcome, Interest, PrepareError, ScanContext, Sink,
};
use bellu_scan_finding::{Engine as EngineName, RelPath, Warning};
use bellu_scan_walker::{FileInput, FileMeta};
pub use checks::{
    RULE_EXPIRED, RULE_INVENTORY, RULE_PQ_INVENTORY, RULE_SMALL_KEY, RULE_SOURCE_PQ_INVENTORY,
    RULE_WEAK_CURVE, RULE_WEAK_SIGNATURE, WARN_PARSE_FAILED, builtin_checks, now_override,
};
pub use material::{
    Asset, AssetKind, CURVES, Curve, KeyAlg, MIN_CURVE_FIELD_BITS, Parsed, parse_material,
};
use source::SourceRules;
use std::sync::{Mutex, OnceLock};
/// Part of the file-cache key. Bump it when output for the same input changes.
const VERSION: &str = "crypto-3";
/// Candidate extensions for certificate and key files (case-insensitive).
const MATERIAL_EXTENSIONS: &[&str] = &["pem", "crt", "cer", "der", "key", "pub"];
/// Files larger than this are not read (design: 10 MiB cap).
const MAX_MATERIAL_BYTES: u64 = 10 * 1024 * 1024;
fn is_material(path: &str) -> bool {
    path.rsplit_once('.').is_some_and(|(_, ext)| {
        MATERIAL_EXTENSIONS
            .iter()
            .any(|m| m.eq_ignore_ascii_case(ext))
    })
}
/// The Crypto_Engine.
#[derive(Default)]
pub struct CryptoEngine {
    source: OnceLock<SourceRules>,
    now: OnceLock<i64>,
    /// Certificate and key files seen by `wants`, read again in `finish`.
    candidates: Mutex<Vec<RelPath>>,
    /// Clock for tests; `None` reads `BELLU_SCAN_NOW`, then the system time.
    fixed_now: Option<i64>,
}
impl CryptoEngine {
    pub fn new() -> Self {
        CryptoEngine::default()
    }
    /// An Engine whose expiry checks use `unix_seconds` as the current time.
    pub fn with_now(unix_seconds: i64) -> Self {
        CryptoEngine {
            fixed_now: Some(unix_seconds),
            ..CryptoEngine::default()
        }
    }
}
impl Engine for CryptoEngine {
    fn name(&self) -> EngineName {
        EngineName::Crypto
    }
    fn version(&self) -> &'static str {
        VERSION
    }
    fn wants(&self, meta: &FileMeta) -> Interest {
        let path = meta.path.as_str();
        // Certificate and key files are handled in `finish` from the path
        // recorded here, so a warm file cache cannot hide them. `wants` runs
        // before the cache lookup for every file.
        if is_material(path) {
            if let Ok(mut c) = self.candidates.lock() {
                c.push(meta.path.clone());
            }
            return Interest::Skip;
        }
        if meta.minified || meta.binary || SourceRules::language_of(path).is_none() {
            Interest::Skip
        } else {
            Interest::Text
        }
    }
    fn prepare(&self, ctx: &ScanContext) -> Result<(), PrepareError> {
        let now = match self.fixed_now {
            Some(n) => n,
            None => checks::run_clock().map_err(PrepareError::new)?,
        };
        let source = SourceRules::prepare(ctx)?;
        // A second `prepare` keeps the first result.
        let _ = self.now.set(now);
        let _ = self.source.set(source);
        Ok(())
    }
    fn scan_file(
        &self,
        ctx: &ScanContext,
        file: &FileInput,
        engine_budget: &Budget,
        sink: &mut dyn Sink,
    ) -> Result<(), EngineError> {
        let Some(rules) = self.source.get() else {
            return Err(EngineError::new("crypto engine used before prepare"));
        };
        let Some(language) = SourceRules::language_of(file.meta.path.as_str()) else {
            return Ok(());
        };
        if ctx.check_enabled(RULE_SOURCE_PQ_INVENTORY) {
            pq::scan(file, language.rule_name(), sink);
        }
        rules.scan(ctx, file, language, engine_budget, sink)
    }
    fn finish(&self, ctx: &ScanContext, sink: &mut dyn Sink) -> Result<EngineOutcome, EngineError> {
        let now = self.now.get().copied().unwrap_or(0);
        let mut files: Vec<RelPath> = self
            .candidates
            .lock()
            .map(|mut c| std::mem::take(&mut *c))
            .unwrap_or_default();
        files.sort();
        files.dedup();
        for rel in files {
            checks::scan_material(ctx, &rel, now, sink);
        }
        Ok(EngineOutcome::ran())
    }
}
/// Reads a candidate within the size cap; `None` when it cannot be read.
pub(crate) fn read_candidate(root: &std::path::Path, rel: &RelPath) -> Result<Vec<u8>, Warning> {
    use std::io::Read;
    let path = root.join(rel.as_str());
    let warn = |why: String| {
        Warning::new(
            WARN_PARSE_FAILED,
            format!("cannot read {}: {why}", rel.as_str()),
        )
        .with_file(rel.clone())
    };
    // A symlink could point outside the Target; the Walker does not follow
    // them for content, so neither does this read.
    let meta = std::fs::symlink_metadata(&path).map_err(|e| warn(e.to_string()))?;
    if !meta.is_file() || meta.len() > MAX_MATERIAL_BYTES {
        return Ok(Vec::new());
    }
    let mut buf = Vec::new();
    std::fs::File::open(&path)
        .and_then(|f| f.take(MAX_MATERIAL_BYTES).read_to_end(&mut buf))
        .map_err(|e| warn(e.to_string()))?;
    Ok(buf)
}
