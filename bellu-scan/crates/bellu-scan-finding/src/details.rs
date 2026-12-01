//! Kind-specific `details`, a tagged union keyed by `type` (the Kind name).
//! Optional fields are omitted from JSON when absent, never written as null.

use schemars::JsonSchema;
use serde::{Deserialize, Serialize};

use crate::kind::Kind;
use crate::location::RelPath;

/// Kind-specific fields of a Finding. The `type` tag equals the Kind name.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize, JsonSchema)]
#[serde(tag = "type", rename_all = "snake_case")]
pub enum Details {
    Sbom(SbomDetails),
    Vulnerability(VulnerabilityDetails),
    Misconfiguration(MisconfigurationDetails),
    Secret(SecretDetails),
    Posture(MisconfigurationDetails),
    DataClassification(DataClassificationDetails),
    AiInventory(AiInventoryDetails),
    Code(CodeDetails),
}

impl Details {
    /// The Kind this variant belongs to.
    pub const fn kind(&self) -> Kind {
        match self {
            Details::Sbom(_) => Kind::Sbom,
            Details::Vulnerability(_) => Kind::Vulnerability,
            Details::Misconfiguration(_) => Kind::Misconfiguration,
            Details::Secret(_) => Kind::Secret,
            Details::Posture(_) => Kind::Posture,
            Details::DataClassification(_) => Kind::DataClassification,
            Details::AiInventory(_) => Kind::AiInventory,
            Details::Code(_) => Kind::Code,
        }
    }
}

/// How a package entered the dependency graph.
#[derive(
    Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Hash, Serialize, Deserialize, JsonSchema,
)]
#[serde(rename_all = "snake_case")]
pub enum Relationship {
    Direct,
    Transitive,
    Unknown,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize, JsonSchema)]
pub struct SbomDetails {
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
}

/// Where vulnerability data came from.
#[derive(
    Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Hash, Serialize, Deserialize, JsonSchema,
)]
#[serde(rename_all = "snake_case")]
pub enum AdvisorySource {
    Bskg,
    Osv,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize, JsonSchema)]
pub struct VulnerabilityDetails {
    pub advisory_id: String,
    pub aliases: Vec<String>,
    pub purl: String,
    pub installed_version: String,
    /// Empty when no fixed version is known.
    pub fixed_version: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub cvss: Option<f64>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub cvss_vector: Option<String>,
    /// Absent when unknown.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub kev: Option<bool>,
    /// Absent when unknown.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub epss: Option<f64>,
    pub source: AdvisorySource,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub ignore_expired: Option<bool>,
}

/// Fields shared by `misconfiguration` and `posture` Findings.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize, JsonSchema)]
pub struct MisconfigurationDetails {
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub resource: Option<String>,
    pub resolution: String,
}

/// Live_Verification result [S].
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize, JsonSchema)]
#[serde(rename_all = "snake_case")]
pub enum Verification {
    Active,
    Inactive,
    Unknown,
}

#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize, JsonSchema)]
pub struct SecretDetails {
    /// The redacted secret value: first 4 characters + `****`, or `****`
    /// alone for values of 8 characters or fewer.
    pub redacted: String,
    /// Omitted unless `--verify-secrets` was passed.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub verification: Option<Verification>,
    /// Commit that added the secret; only with `--git-history` [S].
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub commit: Option<String>,
    /// Author name of that commit; only with `--git-history` [S].
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub author: Option<String>,
    /// Commit date (ISO 8601) of that commit; only with `--git-history` [S].
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub date: Option<String>,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize, JsonSchema)]
pub struct DataClassificationDetails {
    /// The data category; the matched value is never included.
    pub category: String,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize, JsonSchema)]
pub struct AiInventoryDetails {
    pub provider: String,
    pub model_or_sdk: String,
}

/// Role of a step in a taint trace.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize, JsonSchema)]
#[serde(rename_all = "snake_case")]
pub enum TraceStepKind {
    Source,
    Propagate,
    Sink,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize, JsonSchema)]
pub struct TraceStep {
    pub file: RelPath,
    pub line: u32,
    pub step: TraceStepKind,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize, JsonSchema)]
pub struct CodeDetails {
    pub language: String,
    pub cwe: String,
    pub trace: Vec<TraceStep>,
    /// [S] surrounding code context.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub context: Option<String>,
}

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::json;

    #[test]
    fn tag_equals_kind_name() {
        let all = [
            Details::Sbom(SbomDetails {
                name: "n".into(),
                version: "1".into(),
                ecosystem: "npm".into(),
                purl: "pkg:npm/n@1".into(),
                cpe: None,
                relationship: Relationship::Direct,
                source_file: RelPath::parse("package.json").unwrap(),
                licenses: vec![],
            }),
            Details::Vulnerability(VulnerabilityDetails {
                advisory_id: "GHSA-1".into(),
                aliases: vec![],
                purl: "pkg:npm/n@1".into(),
                installed_version: "1".into(),
                fixed_version: String::new(),
                cvss: None,
                cvss_vector: None,
                kev: None,
                epss: None,
                source: AdvisorySource::Osv,
                ignore_expired: None,
            }),
            Details::Misconfiguration(MisconfigurationDetails {
                resource: None,
                resolution: "r".into(),
            }),
            Details::Secret(SecretDetails {
                redacted: "****".into(),
                verification: None,
                ..Default::default()
            }),
            Details::Posture(MisconfigurationDetails {
                resource: None,
                resolution: "r".into(),
            }),
            Details::DataClassification(DataClassificationDetails {
                category: "pii".into(),
            }),
            Details::AiInventory(AiInventoryDetails {
                provider: "p".into(),
                model_or_sdk: "m".into(),
            }),
            Details::Code(CodeDetails {
                language: "py".into(),
                cwe: "CWE-89".into(),
                trace: vec![],
                context: None,
            }),
        ];
        for d in all {
            let v = serde_json::to_value(&d).unwrap();
            assert_eq!(v["type"], d.kind().as_str());
            assert_eq!(serde_json::from_value::<Details>(v).unwrap(), d);
        }
    }

    #[test]
    fn optional_fields_are_omitted_not_null() {
        let d = Details::Vulnerability(VulnerabilityDetails {
            advisory_id: "GHSA-1".into(),
            aliases: vec!["CVE-2024-1".into()],
            purl: "pkg:npm/n@1".into(),
            installed_version: "1".into(),
            fixed_version: String::new(),
            cvss: Some(9.8),
            cvss_vector: None,
            kev: None,
            epss: None,
            source: AdvisorySource::Bskg,
            ignore_expired: None,
        });
        assert_eq!(
            serde_json::to_value(&d).unwrap(),
            json!({
                "type": "vulnerability",
                "advisory_id": "GHSA-1",
                "aliases": ["CVE-2024-1"],
                "purl": "pkg:npm/n@1",
                "installed_version": "1",
                "fixed_version": "",
                "cvss": 9.8,
                "source": "bskg"
            })
        );
        let s = Details::Secret(SecretDetails {
            redacted: "AKIA****".into(),
            verification: None,
            ..Default::default()
        });
        assert_eq!(
            serde_json::to_value(&s).unwrap(),
            json!({"type": "secret", "redacted": "AKIA****"})
        );
    }

    #[test]
    fn code_trace_serializes_steps() {
        let d = Details::Code(CodeDetails {
            language: "python".into(),
            cwe: "CWE-89".into(),
            trace: vec![
                TraceStep {
                    file: RelPath::parse("app.py").unwrap(),
                    line: 3,
                    step: TraceStepKind::Source,
                },
                TraceStep {
                    file: RelPath::parse("db.py").unwrap(),
                    line: 9,
                    step: TraceStepKind::Sink,
                },
            ],
            context: None,
        });
        let v = serde_json::to_value(&d).unwrap();
        assert_eq!(
            v["trace"][1],
            json!({"file": "db.py", "line": 9, "step": "sink"})
        );
    }

    #[test]
    fn unknown_tag_is_rejected() {
        assert!(serde_json::from_value::<Details>(json!({"type": "license"})).is_err());
    }
}
