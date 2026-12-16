//! `bellu-scan-license`: SPDX license normalization and policy for bellu-scan
//! (Req 28). It parses SPDX expressions, maps declared license strings to
//! SPDX ids, checks them against `licenses.allow` and `licenses.deny`, and
//! runs as the License_Engine under the engine name `sbom`. It also
//! classifies `LICENSE` and `COPYING` texts against SPDX texts (Req 28.9).
mod classify;
mod engine;
mod expr;
mod normalize;
mod policy;
mod table;

pub use classify::{
    MAX_TEXT_BYTES, MIN_SIMILARITY, Match, best_match, classify, corpus_len, is_license_file_name,
};
pub use engine::{
    ENGINE_VERSION, LicenseEngine, RULE_DENIED, RULE_NOT_ALLOWED, RULE_TEXT, builtin_checks,
    license_finding, license_text_finding,
};
pub use expr::{Expr, ParseError};
pub use normalize::{
    NOASSERTION, normalize, normalize_all, normalize_str, sanitize_ref, spdx_expression,
};
pub use policy::{Policy, Verdict, check_list_value};
pub use table::{canonical_license_id, exception_id, is_license_id, license_id};
