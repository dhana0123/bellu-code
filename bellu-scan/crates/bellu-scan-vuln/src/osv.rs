//! The part of the OSV schema that range matching reads.
//!
//! Unknown fields are ignored and every field has a default, so a partial record
//! from BSKG or OSV still deserializes. Validation and size caps belong to the
//! client (task 11.3).

use serde::{Deserialize, Serialize};

/// An OSV advisory record.
#[derive(Clone, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default)]
pub struct Advisory {
    /// Record id (`GHSA-...`, `CVE-...`, `MAL-...`).
    pub id: String,
    /// Other ids for the same vulnerability.
    pub aliases: Vec<String>,
    /// Set when the record was withdrawn.
    pub withdrawn: Option<String>,
    /// Affected packages.
    pub affected: Vec<Affected>,
}

/// One `affected[]` entry. A record can name several packages.
#[derive(Clone, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default)]
pub struct Affected {
    /// The package this entry is about.
    pub package: Option<AffectedPackage>,
    /// Version ranges; several ranges are or-ed.
    pub ranges: Vec<Range>,
    /// Explicit affected versions.
    pub versions: Vec<String>,
    /// Ecosystem-specific data. Reachability reads the Go `imports[].symbols`
    /// and the Rust `affects.functions` / `affected_functions` lists from it.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub ecosystem_specific: Option<serde_json::Value>,
}

/// The package named by an `affected[]` entry.
#[derive(Clone, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default)]
pub struct AffectedPackage {
    /// OSV ecosystem, possibly with a `:release` suffix.
    pub ecosystem: String,
    /// Package name in that ecosystem.
    pub name: String,
}

/// A version range.
#[derive(Clone, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default)]
pub struct Range {
    /// `SEMVER`, `ECOSYSTEM` or `GIT`.
    #[serde(rename = "type")]
    pub kind: String,
    /// Range events in any order.
    pub events: Vec<Event>,
}

/// One range event. Exactly one field is set in a valid record.
#[derive(Clone, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default)]
pub struct Event {
    /// First affected version (`0` means the lowest version).
    pub introduced: Option<String>,
    /// First unaffected version (exclusive bound).
    pub fixed: Option<String>,
    /// Last affected version (inclusive bound).
    pub last_affected: Option<String>,
    /// Exclusive upper limit for the range.
    pub limit: Option<String>,
}
