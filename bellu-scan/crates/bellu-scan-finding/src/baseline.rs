//! The Baseline_File: accepted Stable_IDs (Requirement 6.7–6.10).
//!
//! ```json
//! { "version": 1, "stable_ids": ["<64 lowercase hex>", "..."] }
//! ```
//!
//! The file holds Stable_IDs only. A Stable_ID is a hash that never contains
//! a secret value (Req 9.3), so the file holds none either (Req 9.2).
use std::collections::BTreeSet;
use std::fmt;

use serde::{Deserialize, Serialize};

use crate::ids::is_stable_id;

/// The only Baseline_File version.
pub const BASELINE_VERSION: u32 = 1;

/// A set of accepted Stable_IDs.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct Baseline {
    ids: BTreeSet<String>,
}

#[derive(Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
struct BaselineDoc {
    version: u32,
    stable_ids: Vec<String>,
}

/// Why a Baseline_File text was rejected.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct BaselineError(String);

impl fmt::Display for BaselineError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(&self.0)
    }
}

impl std::error::Error for BaselineError {}

impl Baseline {
    /// A Baseline of the given Stable_IDs (duplicates collapse).
    pub fn from_ids<I, S>(ids: I) -> Self
    where
        I: IntoIterator<Item = S>,
        S: Into<String>,
    {
        Baseline {
            ids: ids.into_iter().map(Into::into).collect(),
        }
    }

    /// Parses Baseline_File JSON. Unknown keys, another `version`, and any
    /// entry that is not a Stable_ID are errors.
    pub fn parse(text: &str) -> Result<Self, BaselineError> {
        let doc: BaselineDoc =
            serde_json::from_str(text).map_err(|e| BaselineError(e.to_string()))?;
        if doc.version != BASELINE_VERSION {
            return Err(BaselineError(format!(
                "unsupported baseline version {}; expected {BASELINE_VERSION}",
                doc.version
            )));
        }
        if let Some(bad) = doc.stable_ids.iter().find(|s| !is_stable_id(s)) {
            return Err(BaselineError(format!(
                "`{}` is not a stable_id (64 lowercase hex characters)",
                bad.chars().take(80).collect::<String>()
            )));
        }
        Ok(Baseline::from_ids(doc.stable_ids))
    }

    /// True when `stable_id` is in the Baseline.
    pub fn contains(&self, stable_id: &str) -> bool {
        self.ids.contains(stable_id)
    }

    pub fn len(&self) -> usize {
        self.ids.len()
    }

    pub fn is_empty(&self) -> bool {
        self.ids.is_empty()
    }

    /// The Stable_IDs, sorted and distinct.
    pub fn ids(&self) -> impl Iterator<Item = &str> {
        self.ids.iter().map(String::as_str)
    }

    /// Pretty JSON with a trailing newline; IDs sorted and distinct.
    pub fn to_json(&self) -> String {
        let doc = BaselineDoc {
            version: BASELINE_VERSION,
            stable_ids: self.ids.iter().cloned().collect(),
        };
        let mut s = serde_json::to_string_pretty(&doc).unwrap_or_default();
        s.push('\n');
        s
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    const A: &str = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa";
    const B: &str = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef";

    #[test]
    fn round_trip_sorts_and_dedupes() {
        let b = Baseline::from_ids([A, B, A]);
        assert_eq!(b.len(), 2);
        let text = b.to_json();
        assert!(text.find(B).unwrap() < text.find(A).unwrap());
        assert_eq!(Baseline::parse(&text).unwrap(), b);
    }

    #[test]
    fn rejects_bad_documents() {
        for bad in [
            "",
            "[]",
            r#"{"version":2,"stable_ids":[]}"#,
            r#"{"version":1}"#,
            r#"{"version":1,"stable_ids":["xyz"]}"#,
            r#"{"version":1,"stable_ids":[],"extra":1}"#,
        ] {
            assert!(Baseline::parse(bad).is_err(), "{bad}");
        }
        assert!(Baseline::parse(r#"{"version":1,"stable_ids":[]}"#).is_ok());
    }
}
