//! Example runner for secrets rules (Requirements 8.4–8.7, 10.4).
//!
//! The matching code lives in `bellu-scan-secrets` and is shared with the
//! Secrets_Engine, so an example behaves like a scan. An example is plain
//! text with no file path, so path allowlists do not apply.
use bellu_scan_rules::SecretsRule;

pub use bellu_scan_secrets::entropy;

/// True when the rule reports at least one secret in `text`.
pub fn matches(rule: &SecretsRule, text: &str) -> bool {
    bellu_scan_secrets::rule_matches(rule, text)
}
