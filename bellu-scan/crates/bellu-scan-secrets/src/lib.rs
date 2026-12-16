//! `bellu-scan-secrets`: the Secrets_Engine (Requirements 8 to 10).
//!
//! [`matcher`] holds the rule matching code (keyword pre-filter, regex,
//! placeholder, allowlist and entropy filters). The Engine in [`engine`] and
//! the example harness in `bellu-scan-rule-tests` both call it, so a rule
//! behaves the same in a scan and under `bellu-scan rules test`.
pub mod archive;
pub mod dataclass;
pub mod decode;
pub mod engine;
pub mod history;
pub mod matcher;
pub mod nondata;
pub mod verify;
pub mod weak;

pub use archive::{
    ArchiveLimits, WARN_ARCHIVE_LIMIT, WARN_ARCHIVE_UNREADABLE, WARN_ARCHIVE_UNSAFE_PATH,
};
pub use engine::{
    SecretsEngine, WARN_DATA_CLASSIFICATION_TRUNCATED, WARN_HISTORY_FILES_SKIPPED,
    WARN_PRIVATE_KEY_UNTERMINATED, WARN_REGEX_TIMEOUT,
};
pub use history::WARN_HISTORY_INCOMPLETE;
pub use matcher::{
    Candidate, CompiledRule, PathRule, entropy, is_placeholder, keyword_automaton, rule_matches,
};
pub use nondata::is_non_data_file;
pub use verify::{
    Verifier, VerifyError, VerifyRequest, VerifyTransport, WARN_VERIFICATION_OFFLINE, map_status,
};
