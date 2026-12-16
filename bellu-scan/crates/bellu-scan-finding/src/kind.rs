//! Finding Kind (Requirement 2.5) and Engine names (Requirement 3.4).

use std::fmt;
use std::str::FromStr;

use schemars::JsonSchema;
use serde::{Deserialize, Serialize};

/// The finding category. The eight values match the bellud kinds in
/// `services/bellud/internal/scanners/types.go`.
#[derive(
    Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Hash, Serialize, Deserialize, JsonSchema,
)]
#[serde(rename_all = "snake_case")]
pub enum Kind {
    Sbom,
    Vulnerability,
    Misconfiguration,
    Secret,
    Posture,
    DataClassification,
    AiInventory,
    Code,
}

impl Kind {
    /// All Kinds in declaration order.
    pub const ALL: [Kind; 8] = [
        Kind::Sbom,
        Kind::Vulnerability,
        Kind::Misconfiguration,
        Kind::Secret,
        Kind::Posture,
        Kind::DataClassification,
        Kind::AiInventory,
        Kind::Code,
    ];

    /// The wire name, identical to the bellud kind string.
    pub const fn as_str(self) -> &'static str {
        match self {
            Kind::Sbom => "sbom",
            Kind::Vulnerability => "vulnerability",
            Kind::Misconfiguration => "misconfiguration",
            Kind::Secret => "secret",
            Kind::Posture => "posture",
            Kind::DataClassification => "data_classification",
            Kind::AiInventory => "ai_inventory",
            Kind::Code => "code",
        }
    }
}

impl fmt::Display for Kind {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(self.as_str())
    }
}

/// Error for an unknown Kind or Engine name.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct UnknownName {
    pub what: &'static str,
    pub name: String,
}

impl fmt::Display for UnknownName {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(f, "unknown {} {:?}", self.what, self.name)
    }
}

impl std::error::Error for UnknownName {}

impl FromStr for Kind {
    type Err = UnknownName;

    fn from_str(s: &str) -> Result<Self, Self::Err> {
        Kind::ALL
            .into_iter()
            .find(|k| k.as_str() == s)
            .ok_or_else(|| UnknownName {
                what: "kind",
                name: s.to_owned(),
            })
    }
}

/// An Engine name as it appears in `--engines` and in a Finding's `engines`.
///
/// Variants are declared in alphabetical order of their names so that the
/// derived `Ord` sorts the same way as the strings do.
#[derive(
    Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Hash, Serialize, Deserialize, JsonSchema,
)]
#[serde(rename_all = "snake_case")]
pub enum Engine {
    Ai,
    Code,
    Crypto,
    Iac,
    License,
    Sbom,
    Secrets,
    Vuln,
}

impl Engine {
    /// All Engines in sorted order.
    pub const ALL: [Engine; 8] = [
        Engine::Ai,
        Engine::Code,
        Engine::Crypto,
        Engine::Iac,
        Engine::License,
        Engine::Sbom,
        Engine::Secrets,
        Engine::Vuln,
    ];

    pub const fn as_str(self) -> &'static str {
        match self {
            Engine::Ai => "ai",
            Engine::Code => "code",
            Engine::Crypto => "crypto",
            Engine::Iac => "iac",
            Engine::License => "license",
            Engine::Sbom => "sbom",
            Engine::Secrets => "secrets",
            Engine::Vuln => "vuln",
        }
    }
}

impl fmt::Display for Engine {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(self.as_str())
    }
}

impl FromStr for Engine {
    type Err = UnknownName;

    fn from_str(s: &str) -> Result<Self, Self::Err> {
        Engine::ALL
            .into_iter()
            .find(|e| e.as_str() == s)
            .ok_or_else(|| UnknownName {
                what: "engine",
                name: s.to_owned(),
            })
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn kind_names_match_bellud() {
        let names: Vec<&str> = Kind::ALL.iter().map(|k| k.as_str()).collect();
        assert_eq!(
            names,
            [
                "sbom",
                "vulnerability",
                "misconfiguration",
                "secret",
                "posture",
                "data_classification",
                "ai_inventory",
                "code"
            ]
        );
    }

    #[test]
    fn kind_serde_and_parse_agree_with_as_str() {
        for k in Kind::ALL {
            let json = serde_json::to_string(&k).unwrap();
            assert_eq!(json, format!("\"{}\"", k.as_str()));
            assert_eq!(serde_json::from_str::<Kind>(&json).unwrap(), k);
            assert_eq!(k.as_str().parse::<Kind>().unwrap(), k);
        }
        assert!("Secret".parse::<Kind>().is_err());
        assert!(serde_json::from_str::<Kind>("\"license\"").is_err());
    }

    #[test]
    fn engine_ord_matches_name_ord() {
        let mut by_name = Engine::ALL;
        by_name.sort_by_key(|e| e.as_str());
        assert_eq!(by_name, Engine::ALL);
        for e in Engine::ALL {
            assert_eq!(e.as_str().parse::<Engine>().unwrap(), e);
            assert_eq!(serde_json::to_string(&e).unwrap(), format!("\"{e}\""));
        }
        assert!("sast".parse::<Engine>().is_err());
    }
}
