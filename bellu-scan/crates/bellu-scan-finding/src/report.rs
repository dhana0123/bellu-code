//! The JSON Report root (Requirement 2.7–2.10, 5.8) and its list entries.

use std::fmt;

use schemars::JsonSchema;
use serde::{Deserialize, Serialize};

use crate::crypto::CryptoAsset;
use crate::details::Relationship;
use crate::finding::Finding;
use crate::kind::Engine;
use crate::location::RelPath;

/// Current Finding_Format / Report schema version (`MAJOR.MINOR`). MAJOR goes
/// up for breaking changes, MINOR for additive ones (Requirement 2.7–2.9).
pub const SCHEMA_VERSION: &str = "1.0";

/// Tool name written in `tool.name`.
pub const TOOL_NAME: &str = "bellu-scan";

/// Root of the JSON output. Every list is always written, empty when it has
/// no entries (Requirement 2.10); reading JSON rejects a missing list.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize, JsonSchema)]
pub struct Report {
    /// `MAJOR.MINOR`; `1.0` for this format.
    #[schemars(regex(pattern = r"^[0-9]+\.[0-9]+$"))]
    pub schema_version: String,
    pub tool: Tool,
    /// The Target as given on the command line.
    pub target: String,
    pub findings: Vec<Finding>,
    pub suppressed: Vec<SuppressedFinding>,
    pub skipped: Vec<Skipped>,
    pub warnings: Vec<Warning>,
    /// One entry per selected Engine.
    pub engines: Vec<EngineStatus>,
    pub packages: Vec<Package>,
    pub dependencies: Vec<Dependency>,
    /// Certificates and keys found by the crypto Engine, input of
    /// `--format cbom`. Additive to 1.0: omitted when empty.
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub crypto_assets: Vec<CryptoAsset>,
}

impl Report {
    /// An empty Report with schema version [`SCHEMA_VERSION`].
    pub fn new(tool: Tool, target: impl Into<String>) -> Self {
        Report {
            schema_version: SCHEMA_VERSION.to_owned(),
            tool,
            target: target.into(),
            findings: Vec::new(),
            suppressed: Vec::new(),
            skipped: Vec::new(),
            warnings: Vec::new(),
            engines: Vec::new(),
            packages: Vec::new(),
            dependencies: Vec::new(),
            crypto_assets: Vec::new(),
        }
    }
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize, JsonSchema)]
pub struct Tool {
    /// Always `bellu-scan`.
    pub name: String,
    pub version: String,
    pub rule_pack_version: String,
}

impl Tool {
    pub fn new(version: impl Into<String>, rule_pack_version: impl Into<String>) -> Self {
        Tool {
            name: TOOL_NAME.to_owned(),
            version: version.into(),
            rule_pack_version: rule_pack_version.into(),
        }
    }
}

/// Where a suppression came from (Requirement 5.8).
#[derive(
    Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Hash, Serialize, Deserialize, JsonSchema,
)]
#[serde(rename_all = "snake_case")]
pub enum SuppressionSource {
    Inline,
    IgnoreFile,
    Vex,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize, JsonSchema)]
pub struct Suppression {
    pub source: SuppressionSource,
    pub reason: String,
}

/// A suppressed Finding: every Finding field plus `suppression`.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize, JsonSchema)]
pub struct SuppressedFinding {
    #[serde(flatten)]
    pub finding: Finding,
    pub suppression: Suppression,
}

/// Why the Walker did not scan a file.
#[derive(
    Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Hash, Serialize, Deserialize, JsonSchema,
)]
#[serde(rename_all = "snake_case")]
pub enum SkipReason {
    TooLarge,
    Unreadable,
    SymlinkOutsideTarget,
    Binary,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize, JsonSchema)]
pub struct Skipped {
    pub file: RelPath,
    pub reason: SkipReason,
}

/// A non-fatal problem. `code` is a stable string such as
/// `file_limit_reached`, `regex_timeout` or `invalid_cvss`.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize, JsonSchema)]
pub struct Warning {
    #[schemars(length(min = 1))]
    pub code: String,
    pub message: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub file: Option<RelPath>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub rule_id: Option<String>,
}

impl Warning {
    pub fn new(code: impl Into<String>, message: impl Into<String>) -> Self {
        Warning {
            code: code.into(),
            message: message.into(),
            file: None,
            rule_id: None,
        }
    }
    pub fn with_file(mut self, file: RelPath) -> Self {
        self.file = Some(file);
        self
    }
    pub fn with_rule_id(mut self, rule_id: impl Into<String>) -> Self {
        self.rule_id = Some(rule_id.into());
        self
    }
}

/// Run status of one selected Engine (Requirement 2.10).
#[derive(
    Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Hash, Serialize, Deserialize, JsonSchema,
)]
#[serde(rename_all = "snake_case")]
pub enum EngineState {
    Ran,
    Skipped,
    Failed,
}

/// Error for an `engines[]` entry that is `skipped` or `failed` without a
/// reason.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct MissingReason(pub Engine);

impl fmt::Display for MissingReason {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(f, "engine {} is skipped or failed without a reason", self.0)
    }
}

impl std::error::Error for MissingReason {}

/// One `engines[]` entry. `reason` is present for `skipped` and `failed`.
/// `data_source` and `unresolved_purls` are set by the vuln Engine only.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize, JsonSchema)]
#[serde(try_from = "RawEngineStatus")]
pub struct EngineStatus {
    pub name: Engine,
    pub status: EngineState,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub reason: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub data_source: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub unresolved_purls: Option<u64>,
}

impl EngineStatus {
    pub fn ran(name: Engine) -> Self {
        EngineStatus {
            name,
            status: EngineState::Ran,
            reason: None,
            data_source: None,
            unresolved_purls: None,
        }
    }
    pub fn skipped(name: Engine, reason: impl Into<String>) -> Self {
        EngineStatus {
            status: EngineState::Skipped,
            reason: Some(reason.into()),
            ..EngineStatus::ran(name)
        }
    }
    pub fn failed(name: Engine, reason: impl Into<String>) -> Self {
        EngineStatus {
            status: EngineState::Failed,
            reason: Some(reason.into()),
            ..EngineStatus::ran(name)
        }
    }
}

/// Adds "`reason` is required unless `status` is `ran`" to the schema.
fn require_reason_unless_ran(schema: &mut schemars::Schema) {
    schema.insert(
        "if".into(),
        serde_json::json!({ "properties": { "status": { "enum": ["skipped", "failed"] } } }),
    );
    schema.insert("then".into(), serde_json::json!({ "required": ["reason"] }));
}

/// Wire form of [`EngineStatus`]; its schema is published as `EngineStatus`.
#[derive(Deserialize, JsonSchema)]
#[schemars(rename = "EngineStatus", transform = require_reason_unless_ran)]
struct RawEngineStatus {
    name: Engine,
    status: EngineState,
    /// Required for `skipped` and `failed`.
    #[serde(default)]
    reason: Option<String>,
    /// Vuln Engine only: where advisory data came from.
    #[serde(default)]
    data_source: Option<String>,
    /// Vuln Engine only: purls no source could resolve.
    #[serde(default)]
    unresolved_purls: Option<u64>,
}

impl TryFrom<RawEngineStatus> for EngineStatus {
    type Error = MissingReason;

    fn try_from(r: RawEngineStatus) -> Result<Self, Self::Error> {
        if r.status != EngineState::Ran && r.reason.is_none() {
            return Err(MissingReason(r.name));
        }
        Ok(EngineStatus {
            name: r.name,
            status: r.status,
            reason: r.reason,
            data_source: r.data_source,
            unresolved_purls: r.unresolved_purls,
        })
    }
}

/// One package of the SBOM graph (`packages[]`). `purl` and `ecosystem` are
/// kept as strings here; the SBOM Engine owns purl parsing.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize, JsonSchema)]
pub struct Package {
    pub name: String,
    pub version: String,
    pub ecosystem: String,
    pub purl: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub cpe: Option<String>,
    pub relationship: Relationship,
    pub source_file: RelPath,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub licenses: Vec<String>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub tags: Vec<String>,
}

/// A dependency edge `from` → `to`, both purls of `packages[]` entries.
#[derive(
    Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Hash, Serialize, Deserialize, JsonSchema,
)]
pub struct Dependency {
    pub from: String,
    pub to: String,
}

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::json;

    #[test]
    fn empty_report_writes_every_list() {
        let r = Report::new(Tool::new("0.1.0", "2025.1.0"), ".");
        let v = serde_json::to_value(&r).unwrap();
        assert_eq!(v["schema_version"], "1.0");
        assert_eq!(
            v["tool"],
            json!({"name": "bellu-scan", "version": "0.1.0", "rule_pack_version": "2025.1.0"})
        );
        for list in [
            "findings",
            "suppressed",
            "skipped",
            "warnings",
            "engines",
            "packages",
            "dependencies",
        ] {
            assert_eq!(v[list], json!([]), "{list}");
        }
        assert_eq!(serde_json::from_value::<Report>(v).unwrap(), r);
    }

    #[test]
    fn missing_list_is_rejected() {
        let mut v = serde_json::to_value(Report::new(Tool::new("0.1.0", "1"), ".")).unwrap();
        v.as_object_mut().unwrap().remove("warnings");
        assert!(serde_json::from_value::<Report>(v).is_err());
    }

    #[test]
    fn engine_status_reason_rules() {
        assert_eq!(
            serde_json::to_value(EngineStatus::ran(Engine::Sbom)).unwrap(),
            json!({"name": "sbom", "status": "ran"})
        );
        let mut f = EngineStatus::failed(Engine::Vuln, "bskg: timeout; osv: http 503");
        f.data_source = Some("osv".into());
        f.unresolved_purls = Some(41);
        let v = serde_json::to_value(&f).unwrap();
        assert_eq!(
            v,
            json!({"name": "vuln", "status": "failed", "reason": "bskg: timeout; osv: http 503",
                   "data_source": "osv", "unresolved_purls": 41})
        );
        assert_eq!(serde_json::from_value::<EngineStatus>(v).unwrap(), f);
        assert!(
            serde_json::from_value::<EngineStatus>(json!({"name": "iac", "status": "skipped"}))
                .is_err()
        );
    }

    #[test]
    fn skipped_and_warning_shapes() {
        let s = Skipped {
            file: RelPath::parse("big.bin").unwrap(),
            reason: SkipReason::SymlinkOutsideTarget,
        };
        assert_eq!(
            serde_json::to_value(&s).unwrap(),
            json!({"file": "big.bin", "reason": "symlink_outside_target"})
        );
        let w = Warning::new("regex_timeout", "m")
            .with_file(RelPath::parse("a.js").unwrap())
            .with_rule_id("r");
        assert_eq!(
            serde_json::to_value(&w).unwrap(),
            json!({"code": "regex_timeout", "message": "m", "file": "a.js", "rule_id": "r"})
        );
        assert_eq!(
            serde_json::to_value(Warning::new("c", "m")).unwrap(),
            json!({"code": "c", "message": "m"})
        );
    }
}
