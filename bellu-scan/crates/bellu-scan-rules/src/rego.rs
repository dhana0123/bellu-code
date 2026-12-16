//! Rego misconfiguration rule metadata (design "Rego misconfiguration rule",
//! Requirement 26). Only the `# METADATA` comment block is read here; the
//! IaC_Engine compiles and evaluates the policy.

use std::path::{Path, PathBuf};

use serde::de::Error as _;
use serde::{Deserialize, Deserializer, Serialize};

use bellu_scan_finding::{Kind, Severity};

use crate::error::{RuleError, RuleErrorKind, tagged};
use crate::values;
use crate::yaml;

/// The `# METADATA` block: OPA annotation keys that bellu-scan reads.
#[derive(Debug, Clone, PartialEq, Deserialize)]
#[serde(deny_unknown_fields)]
struct MetadataBlock {
    #[serde(default)]
    #[allow(dead_code)]
    scope: Option<String>,
    #[serde(default)]
    title: Option<String>,
    custom: RegoMeta,
}

/// The `custom:` part of the metadata block.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct RegoMeta {
    pub id: String,
    #[serde(with = "values::severity")]
    pub severity: Severity,
    #[serde(deserialize_with = "values::non_empty")]
    pub description: String,
    #[serde(deserialize_with = "values::non_empty")]
    pub resolution: String,
    #[serde(default)]
    pub author: String,
    #[serde(default)]
    pub source: String,
    /// `misconfiguration` (default) or `posture`.
    #[serde(default = "default_kind", deserialize_with = "rego_kind")]
    pub kind: Kind,
    /// Input formats the policy reads, for example `kubernetes`, `terraform`.
    #[serde(
        default,
        skip_serializing_if = "Vec::is_empty",
        deserialize_with = "values::string_set"
    )]
    pub inputs: Vec<String>,
    /// Compliance control IDs [S].
    #[serde(
        default,
        skip_serializing_if = "Vec::is_empty",
        deserialize_with = "compliance_set"
    )]
    pub compliance: Vec<String>,
}

fn compliance_set<'de, D: Deserializer<'de>>(d: D) -> Result<Vec<String>, D::Error> {
    let v = values::string_set(d)?;
    for tag in &v {
        crate::compliance::check_control_tag(tag)
            .map_err(|m| D::Error::custom(tagged(RuleErrorKind::InvalidValue, m)))?;
    }
    Ok(v)
}
fn default_kind() -> Kind {
    Kind::Misconfiguration
}

fn rego_kind<'de, D: Deserializer<'de>>(d: D) -> Result<Kind, D::Error> {
    let s = String::deserialize(d)?;
    match s.as_str() {
        "misconfiguration" => Ok(Kind::Misconfiguration),
        "posture" => Ok(Kind::Posture),
        _ => Err(D::Error::custom(tagged(
            RuleErrorKind::InvalidValue,
            format!("`{s}` is not a Rego rule kind; valid: misconfiguration, posture"),
        ))),
    }
}

/// A fixture file next to a Rego rule: `<stem>.fail.<ext>` must give at
/// least one result, `<stem>.pass.<ext>` none (Requirements 26.2–26.4).
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Fixture {
    pub path: PathBuf,
    pub text: String,
}

/// A Rego rule: metadata plus the policy text and its fixtures.
#[derive(Debug, Clone, PartialEq)]
pub struct RegoRule {
    pub meta: RegoMeta,
    /// `title` from the metadata block, if any.
    pub title: Option<String>,
    /// The `package` path, if the file declares one.
    pub package: Option<String>,
    /// Full policy text, for the IaC_Engine to compile.
    pub policy: String,
    pub fail_fixtures: Vec<Fixture>,
    pub pass_fixtures: Vec<Fixture>,
}

/// Reads the metadata of one Rego file. A file with no `# METADATA` block,
/// or a block without `custom.id`, `severity`, `description` and
/// `resolution`, is a `MissingMetadata` error naming the file (Req 26.5).
pub fn parse_rego(text: &str, path: &Path) -> Result<RegoRule, Vec<RuleError>> {
    let Some((first_line, block)) = metadata_block(text) else {
        return Err(vec![RuleError::new(
            RuleErrorKind::MissingMetadata,
            path,
            "no `# METADATA` comment block with `custom:` id, severity, description and resolution",
        )]);
    };
    // Line N of the block text is line N + first_line of the file.
    yaml::parse_value(&block, path, first_line).map_err(|e| vec![*e])?;
    let parsed: MetadataBlock = yaml::parse_typed(&block, path, first_line).map_err(|mut e| {
        let missing = e.kind == RuleErrorKind::MissingField
            && matches!(
                e.key.as_deref(),
                Some(
                    "custom"
                        | "custom.id"
                        | "custom.severity"
                        | "custom.description"
                        | "custom.resolution"
                )
            );
        if missing {
            e.kind = RuleErrorKind::MissingMetadata;
        }
        vec![*e]
    })?;
    let package = text.lines().find_map(|l| {
        let rest = l.trim().strip_prefix("package ")?;
        Some(rest.trim().to_owned())
    });
    Ok(RegoRule {
        meta: parsed.custom,
        title: parsed.title,
        package,
        policy: text.to_owned(),
        fail_fixtures: Vec::new(),
        pass_fixtures: Vec::new(),
    })
}

/// Returns the 0-based line of the `# METADATA` marker and the YAML text of
/// the comment lines that follow it, with the `#` and one space removed.
fn metadata_block(text: &str) -> Option<(usize, String)> {
    let mut lines = text.lines().enumerate();
    let (marker, _) = lines.by_ref().find(|(_, l)| l.trim() == "# METADATA")?;
    let mut block = String::new();
    for (_, line) in lines {
        let Some(rest) = line.trim_start().strip_prefix('#') else {
            break;
        };
        block.push_str(rest.strip_prefix(' ').unwrap_or(rest));
        block.push('\n');
    }
    Some((marker + 1, block))
}

#[cfg(test)]
mod tests {
    use super::*;

    const GOOD: &str = "\
# METADATA
# title: Example
# custom:
#   id: iac.k8s.example
#   severity: high
#   description: Something is wrong.
#   resolution: Fix it.
#   author: bellu
#   source: bellu-code-team
#   inputs: [kubernetes]
package bellu.iac.k8s.example

deny contains msg if { false }
";

    #[test]
    fn reads_custom_metadata() {
        let r = parse_rego(GOOD, Path::new("x.rego")).unwrap();
        assert_eq!(r.meta.id, "iac.k8s.example");
        assert_eq!(r.meta.severity, Severity::High);
        assert_eq!(r.meta.kind, Kind::Misconfiguration);
        assert_eq!(r.meta.inputs, ["kubernetes"]);
        assert_eq!(r.title.as_deref(), Some("Example"));
        assert_eq!(r.package.as_deref(), Some("bellu.iac.k8s.example"));
    }

    #[test]
    fn file_without_metadata_names_the_path() {
        let e = parse_rego("package a\n", Path::new("rules/iac/a.rego"))
            .unwrap_err()
            .remove(0);
        assert_eq!(e.kind, RuleErrorKind::MissingMetadata);
        assert!(
            e.to_string()
                .starts_with("rules/iac/a.rego: missing metadata"),
            "{e}"
        );
    }

    #[test]
    fn missing_resolution_is_missing_metadata() {
        let t = GOOD.replace("#   resolution: Fix it.\n", "");
        let e = parse_rego(&t, Path::new("x.rego")).unwrap_err().remove(0);
        assert_eq!(e.kind, RuleErrorKind::MissingMetadata, "{e}");
        assert_eq!(e.key.as_deref(), Some("custom.resolution"));
    }

    #[test]
    fn unknown_key_and_bad_severity_have_file_lines() {
        let t = GOOD.replace("#   inputs: [kubernetes]", "#   input: [kubernetes]");
        let e = parse_rego(&t, Path::new("x.rego")).unwrap_err().remove(0);
        assert_eq!(e.kind, RuleErrorKind::UnknownKey);
        assert_eq!(e.line, Some(10), "{e}");
        let t = GOOD.replace("severity: high", "severity: HIGH");
        let e = parse_rego(&t, Path::new("x.rego")).unwrap_err().remove(0);
        assert_eq!(e.kind, RuleErrorKind::InvalidSeverity);
        assert_eq!(e.line, Some(5), "{e}");
    }
}
