//! Validation of selection and limit arguments (Requirements 1.2, 1.3, 1.10,
//! 6.4, 7.2; design Property 1). Every function is pure and returns an error
//! whose text names the bad value and the valid values, ready for stderr.

use std::collections::BTreeSet;
use std::fmt;
use std::num::NonZeroUsize;

use bellu_scan_finding::{Engine, Severity};

/// Engine names accepted by `--engines`, in the order Requirement 1.1 lists
/// them. `license` is not selectable: it runs under `sbom`.
pub const SELECTABLE_ENGINES: [Engine; 7] = [
    Engine::Secrets,
    Engine::Sbom,
    Engine::Vuln,
    Engine::Iac,
    Engine::Code,
    Engine::Crypto,
    Engine::Ai,
];

/// A usage error: the run exits with code 2 before any Engine starts.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct UsageError {
    message: String,
}

impl UsageError {
    /// An error with a ready-made message.
    pub fn new(message: impl Into<String>) -> Self {
        UsageError {
            message: message.into(),
        }
    }

    /// The text for standard error.
    pub fn message(&self) -> &str {
        &self.message
    }
}

impl fmt::Display for UsageError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(&self.message)
    }
}

impl std::error::Error for UsageError {}

fn valid_engine_names() -> String {
    SELECTABLE_ENGINES
        .iter()
        .map(|e| e.as_str())
        .collect::<Vec<_>>()
        .join(", ")
}

/// Parses the `--engines` value: names separated by `,` with no spaces.
/// An unknown name or an empty item is an error.
pub fn parse_engines(list: &str) -> Result<BTreeSet<Engine>, UsageError> {
    let mut out = BTreeSet::new();
    for item in list.split(',') {
        if item.is_empty() {
            return Err(UsageError::new(format!(
                "invalid --engines value `{list}`: empty engine name; valid names: {}",
                valid_engine_names()
            )));
        }
        match SELECTABLE_ENGINES.iter().find(|e| e.as_str() == item) {
            Some(e) => {
                out.insert(*e);
            }
            None => {
                return Err(UsageError::new(format!(
                    "invalid engine name `{item}` in --engines; valid names: {}",
                    valid_engine_names()
                )));
            }
        }
    }
    Ok(out)
}

/// Parses a severity level for `flag` (`--severity` or `--fail-on`).
pub fn parse_severity(flag: &str, value: &str) -> Result<Severity, UsageError> {
    value.parse::<Severity>().map_err(|_| {
        let valid: Vec<&str> = Severity::ALL.iter().rev().map(|s| s.as_str()).collect();
        UsageError::new(format!(
            "invalid {flag} value `{value}`; valid values: {}",
            valid.join(", ")
        ))
    })
}

/// Parses `--threads`: a decimal integer of at least 1.
pub fn parse_threads(value: &str) -> Result<NonZeroUsize, UsageError> {
    let digits = !value.is_empty() && value.bytes().all(|b| b.is_ascii_digit());
    digits
        .then(|| value.parse::<NonZeroUsize>().ok())
        .flatten()
        .ok_or_else(|| {
            UsageError::new(format!(
                "invalid --threads value `{value}`: expected an integer of at least 1"
            ))
        })
}

#[cfg(test)]
mod tests {
    use super::*;
    use proptest::prelude::*;

    #[test]
    fn engines_accept_each_valid_name() {
        let got = parse_engines("secrets,sbom,vuln,iac,code,crypto,ai").unwrap();
        assert_eq!(got, SELECTABLE_ENGINES.into_iter().collect());
        assert_eq!(parse_engines("ai").unwrap().len(), 1);
        assert_eq!(parse_engines("ai,ai").unwrap().len(), 1);
    }

    #[test]
    fn engines_reject_unknown_empty_and_spaced_items() {
        for bad in [
            "", "secrets,", ",ai", "ai,,code", "sast", "ai, code", "license",
        ] {
            let msg = parse_engines(bad).unwrap_err().to_string();
            assert!(msg.contains("secrets, sbom, vuln, iac, code, crypto, ai"));
        }
        let msg = parse_engines("ai,sast").unwrap_err().to_string();
        assert!(msg.contains("`sast`"), "{msg}");
    }

    #[test]
    fn severity_names_flag_and_valid_values() {
        assert_eq!(parse_severity("--fail-on", "high").unwrap(), Severity::High);
        let msg = parse_severity("--fail-on", "HIGH").unwrap_err().to_string();
        assert!(msg.contains("--fail-on") && msg.contains("`HIGH`"));
        assert!(msg.contains("critical, high, medium, low, info"));
    }

    #[test]
    fn threads_need_a_positive_integer() {
        assert_eq!(parse_threads("4").unwrap().get(), 4);
        for bad in [
            "0",
            "",
            "-1",
            "+1",
            "1.5",
            "x",
            " 1",
            "99999999999999999999999",
        ] {
            let msg = parse_threads(bad).unwrap_err().to_string();
            assert!(msg.contains(&format!("`{bad}`")), "{msg}");
        }
    }

    proptest! {
        /// Property 1 (engine list): a list of valid names selects exactly
        /// that set; a list with any other item is rejected naming the item
        /// and all valid names.
        #[test]
        fn engine_list_selects_exactly_the_named_set(
            idx in proptest::collection::vec(0usize..7, 1..12),
        ) {
            let names: Vec<&str> = idx.iter().map(|i| SELECTABLE_ENGINES[*i].as_str()).collect();
            let want: BTreeSet<Engine> = idx.iter().map(|i| SELECTABLE_ENGINES[*i]).collect();
            prop_assert_eq!(parse_engines(&names.join(",")).unwrap(), want);
        }

        #[test]
        fn engine_list_with_a_bad_item_is_rejected(
            idx in proptest::collection::vec(0usize..7, 0..5),
            bad in "[a-zA-Z ]{0,8}",
            pos in 0usize..6,
        ) {
            prop_assume!(!SELECTABLE_ENGINES.iter().any(|e| e.as_str() == bad));
            let mut items: Vec<String> =
                idx.iter().map(|i| SELECTABLE_ENGINES[*i].as_str().to_owned()).collect();
            items.insert(pos.min(items.len()), bad.clone());
            let err = parse_engines(&items.join(",")).unwrap_err().to_string();
            for e in SELECTABLE_ENGINES {
                prop_assert!(err.contains(e.as_str()));
            }
            if !bad.is_empty() {
                prop_assert!(err.contains(&bad));
            }
        }
    }
}
