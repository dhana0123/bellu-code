//! The Finding type (Finding_Format, schema 1.0; Requirement 2.1–2.6,
//! 2.11–2.14, 9.1, 9.3).

use std::collections::BTreeSet;
use std::fmt;

use schemars::JsonSchema;
use serde::{Deserialize, Serialize};

use crate::details::{Details, Verification};
use crate::ids::{FingerprintSource, evidence_fingerprint, fingerprint, is_stable_id, stable_id};
use crate::kind::{Engine, Kind};
use crate::location::{LineRange, LocationError, RelPath};
use crate::severity::Severity;
use crate::text::{MAX_EVIDENCE_CHARS, redact, redact_in, truncate_evidence};

/// Error for a Finding that breaks an invariant of the Finding_Format.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum FindingError {
    EmptyRuleId,
    NoEngine,
    /// A `secret` Finding must be fingerprinted from its secret value, so
    /// that the value is hashed and redacted rather than stored.
    SecretWithoutSecretSource,
    KindMismatch {
        kind: Kind,
        details: Kind,
    },
    EvidenceTooLong(usize),
    BadStableId(String),
    BadEvidenceFingerprint(String),
    Location(LocationError),
}

impl fmt::Display for FindingError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            FindingError::EmptyRuleId => f.write_str("rule_id is empty"),
            FindingError::NoEngine => f.write_str("engines is empty"),
            FindingError::SecretWithoutSecretSource => {
                f.write_str("secret finding must be fingerprinted from the secret value")
            }
            FindingError::KindMismatch { kind, details } => {
                write!(f, "kind {kind} does not match details type {details}")
            }
            FindingError::EvidenceTooLong(n) => {
                write!(
                    f,
                    "evidence has {n} characters, more than {MAX_EVIDENCE_CHARS}"
                )
            }
            FindingError::BadStableId(s) => {
                write!(f, "stable_id {s:?} is not 64 lowercase hex characters")
            }
            FindingError::BadEvidenceFingerprint(s) => {
                write!(
                    f,
                    "evidence_fingerprint {s:?} is not 64 lowercase hex characters"
                )
            }
            FindingError::Location(e) => e.fmt(f),
        }
    }
}

impl std::error::Error for FindingError {}

impl From<LocationError> for FindingError {
    fn from(e: LocationError) -> Self {
        FindingError::Location(e)
    }
}

/// Engine-side input for [`Finding::new`].
#[derive(Debug, Clone)]
pub struct NewFinding<'a> {
    pub rule_id: String,
    pub title: String,
    pub description: String,
    pub severity: Severity,
    pub file: RelPath,
    pub lines: LineRange,
    /// Evidence text as found. With [`FingerprintSource::Secret`], every
    /// occurrence of the secret value is redacted before it is stored.
    pub evidence: String,
    /// What the line-independent fingerprint is computed from.
    pub fingerprint: FingerprintSource<'a>,
    /// CWE, OWASP and CVE identifiers in the form the Rule or advisory uses.
    pub tags: Vec<String>,
    pub engines: Vec<Engine>,
    pub resolution: Option<String>,
    /// Kind-specific fields; their variant decides the Finding's Kind.
    pub details: Details,
}

/// One result of a scan, in Finding_Format 1.0.
///
/// Fields are private so every value upholds the invariants: valid Kind,
/// Target-relative `/` path, `1 ≤ start_line ≤ end_line`, evidence of at most
/// 1000 characters with secrets redacted, 64-hex `stable_id`, sorted and
/// distinct `tags` and `engines`, and `details` of the same Kind.
///
/// `evidence_fingerprint` is the rule-independent evidence hash used as the
/// dedupe key (Requirement 3.4); see [`evidence_fingerprint`].
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize, JsonSchema)]
#[serde(try_from = "RawFinding")]
#[schemars(description = "One scan result (Finding_Format 1.0).")]
pub struct Finding {
    kind: Kind,
    rule_id: String,
    title: String,
    description: String,
    severity: Severity,
    file: RelPath,
    start_line: u32,
    end_line: u32,
    evidence: String,
    stable_id: String,
    evidence_fingerprint: String,
    tags: BTreeSet<String>,
    engines: BTreeSet<Engine>,
    #[serde(skip_serializing_if = "Option::is_none")]
    resolution: Option<String>,
    details: Details,
}

impl Finding {
    /// Builds a Finding: validates the input, redacts the secret value (for
    /// [`FingerprintSource::Secret`]) and then truncates the evidence,
    /// computes the Stable_ID, and sorts tags and engines.
    pub fn new(input: NewFinding<'_>) -> Result<Self, FindingError> {
        let NewFinding {
            rule_id,
            title,
            description,
            severity,
            file,
            lines,
            evidence,
            fingerprint: source,
            tags,
            engines,
            resolution,
            mut details,
        } = input;
        if rule_id.is_empty() {
            return Err(FindingError::EmptyRuleId);
        }
        if engines.is_empty() {
            return Err(FindingError::NoEngine);
        }
        let kind = details.kind();
        if kind == Kind::Secret && !matches!(source, FingerprintSource::Secret(_)) {
            return Err(FindingError::SecretWithoutSecretSource);
        }
        // Redact before truncating so a secret cut by the truncation point
        // cannot survive as an unmatched clear-text prefix.
        let evidence = match source {
            FingerprintSource::Secret(value) => {
                if let Details::Secret(d) = &mut details {
                    d.redacted = redact(value);
                }
                truncate_evidence(&redact_in(&evidence, value)).into_owned()
            }
            _ => truncate_evidence(&evidence).into_owned(),
        };
        let fp = fingerprint(&rule_id, &file, &description, source);
        let stable_id = stable_id(kind, &rule_id, &file, &fp);
        let evidence_fingerprint = evidence_fingerprint(source);
        Ok(Finding {
            kind,
            rule_id,
            title,
            description,
            severity,
            file,
            start_line: lines.start(),
            end_line: lines.end(),
            evidence,
            stable_id,
            evidence_fingerprint,
            tags: tags.into_iter().collect(),
            engines: engines.into_iter().collect(),
            resolution,
            details,
        })
    }

    pub fn kind(&self) -> Kind {
        self.kind
    }
    pub fn rule_id(&self) -> &str {
        &self.rule_id
    }
    pub fn title(&self) -> &str {
        &self.title
    }
    pub fn description(&self) -> &str {
        &self.description
    }
    pub fn severity(&self) -> Severity {
        self.severity
    }
    pub fn file(&self) -> &RelPath {
        &self.file
    }
    pub fn lines(&self) -> LineRange {
        // Invariant upheld by construction and deserialization.
        LineRange::new(self.start_line, self.end_line).unwrap_or(LineRange::whole_file())
    }
    pub fn start_line(&self) -> u32 {
        self.start_line
    }
    pub fn end_line(&self) -> u32 {
        self.end_line
    }
    pub fn evidence(&self) -> &str {
        &self.evidence
    }
    pub fn stable_id(&self) -> &str {
        &self.stable_id
    }
    /// Rule- and Engine-independent hash of the evidence (dedupe key part).
    pub fn evidence_fingerprint(&self) -> &str {
        &self.evidence_fingerprint
    }
    /// Sorted and distinct.
    pub fn tags(&self) -> &BTreeSet<String> {
        &self.tags
    }
    /// Sorted and distinct.
    pub fn engines(&self) -> &BTreeSet<Engine> {
        &self.engines
    }
    pub fn resolution(&self) -> Option<&str> {
        self.resolution.as_deref()
    }
    pub fn details(&self) -> &Details {
        &self.details
    }

    /// Adds a tag, for example the layer of an image the file came from. The
    /// Stable_ID does not depend on tags, so it does not change.
    pub fn add_tag(&mut self, tag: String) {
        self.tags.insert(tag);
    }

    /// Replaces the Severity, e.g. after CVSS normalization or a KEV bump.
    pub fn set_severity(&mut self, severity: Severity) {
        self.severity = severity;
    }

    /// Records the commit that added a secret (`--git-history`). Returns
    /// false and changes nothing when the Finding is not a secret.
    pub fn set_commit(&mut self, commit: String, author: String, date: String) -> bool {
        match &mut self.details {
            Details::Secret(d) => {
                d.commit = Some(commit);
                d.author = Some(author);
                d.date = Some(date);
                true
            }
            _ => false,
        }
    }

    /// Records the Live_Verification result of a secret (`--verify-secrets`).
    /// An `active` result raises the Severity to critical (Requirement 9.13).
    /// Returns false and changes nothing when the Finding is not a secret.
    pub fn set_verification(&mut self, verification: Verification) -> bool {
        match &mut self.details {
            Details::Secret(d) => {
                d.verification = Some(verification);
                if verification == Verification::Active {
                    self.severity = Severity::Critical;
                }
                true
            }
            _ => false,
        }
    }
    /// Merge step of dedupe: highest Severity, union of tags and engines.
    /// Sets stay sorted and distinct by construction.
    pub(crate) fn absorb(&mut self, other: &Finding) {
        self.severity = self.severity.max(other.severity);
        self.tags.extend(other.tags.iter().cloned());
        self.engines.extend(other.engines.iter().copied());
    }
}

/// Wire form used to validate Findings read from JSON. Its JSON Schema is
/// the published schema of a Finding (named `Finding`).
#[derive(Deserialize, JsonSchema)]
#[schemars(rename = "Finding")]
struct RawFinding {
    kind: Kind,
    #[schemars(length(min = 1))]
    rule_id: String,
    title: String,
    description: String,
    severity: Severity,
    file: RelPath,
    #[schemars(range(min = 1))]
    start_line: u32,
    #[schemars(range(min = 1))]
    end_line: u32,
    /// At most 1000 characters; secret values are redacted.
    #[schemars(length(max = 1000))]
    evidence: String,
    #[schemars(regex(pattern = r"^[0-9a-f]{64}$"))]
    stable_id: String,
    /// Rule- and Engine-independent evidence hash; the dedupe key part.
    #[schemars(regex(pattern = r"^[0-9a-f]{64}$"))]
    evidence_fingerprint: String,
    tags: BTreeSet<String>,
    #[schemars(length(min = 1))]
    engines: BTreeSet<Engine>,
    #[serde(default)]
    resolution: Option<String>,
    details: Details,
}

impl TryFrom<RawFinding> for Finding {
    type Error = FindingError;

    fn try_from(r: RawFinding) -> Result<Self, Self::Error> {
        if r.rule_id.is_empty() {
            return Err(FindingError::EmptyRuleId);
        }
        if r.engines.is_empty() {
            return Err(FindingError::NoEngine);
        }
        if r.details.kind() != r.kind {
            return Err(FindingError::KindMismatch {
                kind: r.kind,
                details: r.details.kind(),
            });
        }
        LineRange::new(r.start_line, r.end_line)?;
        let n = r.evidence.chars().count();
        if n > MAX_EVIDENCE_CHARS {
            return Err(FindingError::EvidenceTooLong(n));
        }
        if !is_stable_id(&r.stable_id) {
            return Err(FindingError::BadStableId(r.stable_id));
        }
        if !is_stable_id(&r.evidence_fingerprint) {
            return Err(FindingError::BadEvidenceFingerprint(r.evidence_fingerprint));
        }
        Ok(Finding {
            kind: r.kind,
            rule_id: r.rule_id,
            title: r.title,
            description: r.description,
            severity: r.severity,
            file: r.file,
            start_line: r.start_line,
            end_line: r.end_line,
            evidence: r.evidence,
            stable_id: r.stable_id,
            evidence_fingerprint: r.evidence_fingerprint,
            tags: r.tags,
            engines: r.engines,
            resolution: r.resolution,
            details: r.details,
        })
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::details::{CodeDetails, MisconfigurationDetails, SecretDetails};
    use serde_json::{Value, json};

    const AWS_KEY: &str = "AKIAIOSFODNN7EXAMPLE";

    fn secret_input(lines: LineRange) -> NewFinding<'static> {
        NewFinding {
            rule_id: "secrets.aws.access-key-id".into(),
            title: "AWS access key ID".into(),
            description: "An AWS access key ID is committed to the repository.".into(),
            severity: Severity::High,
            file: RelPath::parse("src/config/aws.ts").unwrap(),
            lines,
            evidence: format!("const key = \"{AWS_KEY}\""),
            fingerprint: FingerprintSource::Secret(AWS_KEY),
            tags: vec!["CWE-798".into()],
            engines: vec![Engine::Secrets],
            resolution: Some("Rotate the key and load it from the environment.".into()),
            details: Details::Secret(SecretDetails {
                redacted: String::new(),
                verification: None,
                ..Default::default()
            }),
        }
    }

    fn code_input(snippet: &str, lines: LineRange) -> NewFinding<'_> {
        NewFinding {
            rule_id: "py.sqli".into(),
            title: "SQL injection".into(),
            description: "User input reaches a SQL query.".into(),
            severity: Severity::Critical,
            file: RelPath::parse("app/db.py").unwrap(),
            lines,
            evidence: snippet.to_owned(),
            fingerprint: FingerprintSource::Snippet(snippet),
            tags: vec!["OWASP-A03".into(), "CWE-89".into(), "CWE-89".into()],
            engines: vec![Engine::Crypto, Engine::Code, Engine::Code],
            resolution: None,
            details: Details::Code(CodeDetails {
                language: "python".into(),
                cwe: "CWE-89".into(),
                trace: vec![],
                context: None,
                fix: None,
            }),
        }
    }

    #[test]
    fn secret_finding_matches_design_example() {
        let f = Finding::new(secret_input(LineRange::line(12).unwrap())).unwrap();
        let text = serde_json::to_string(&f).unwrap();
        let v: Value = serde_json::from_str(&text).unwrap();
        let positions: Vec<usize> = [
            "kind",
            "rule_id",
            "title",
            "description",
            "severity",
            "file",
            "start_line",
            "end_line",
            "evidence",
            "stable_id",
            "evidence_fingerprint",
            "tags",
            "engines",
            "resolution",
            "details",
        ]
        .iter()
        .map(|k| {
            text.find(&format!("\"{k}\":"))
                .unwrap_or_else(|| panic!("missing {k}"))
        })
        .collect();
        assert!(
            positions.windows(2).all(|w| w[0] < w[1]),
            "field order follows the design"
        );
        assert_eq!(v.as_object().unwrap().len(), 15);
        assert_eq!(v["kind"], "secret");
        assert_eq!(v["severity"], "high");
        assert_eq!(v["evidence"], "const key = \"AKIA****\"");
        assert_eq!(
            v["details"],
            json!({"type": "secret", "redacted": "AKIA****"})
        );
        assert_eq!(v["engines"], json!(["secrets"]));
        assert!(is_stable_id(f.stable_id()));
    }

    #[test]
    fn no_secret_value_in_serialized_finding() {
        let f = Finding::new(secret_input(LineRange::line(12).unwrap())).unwrap();
        let s = serde_json::to_string(&f).unwrap();
        assert!(!s.contains(AWS_KEY));
        assert!(!s.contains(&AWS_KEY[..5]));
    }

    #[test]
    fn secret_kind_requires_secret_source() {
        let mut input = secret_input(LineRange::whole_file());
        input.fingerprint = FingerprintSource::Snippet(AWS_KEY);
        assert_eq!(
            Finding::new(input).unwrap_err(),
            FindingError::SecretWithoutSecretSource
        );
    }

    #[test]
    fn stable_id_is_line_independent() {
        let a = Finding::new(code_input(
            "q = \"SELECT \" + x",
            LineRange::line(3).unwrap(),
        ))
        .unwrap();
        let b = Finding::new(code_input(
            "q   =  \"SELECT \" + x",
            LineRange::new(40, 41).unwrap(),
        ))
        .unwrap();
        assert_eq!(a.stable_id(), b.stable_id());
        let c = Finding::new(code_input(
            "q = \"SELECT \" + y",
            LineRange::line(3).unwrap(),
        ))
        .unwrap();
        assert_ne!(a.stable_id(), c.stable_id());
        let s1 = Finding::new(secret_input(LineRange::line(1).unwrap())).unwrap();
        let s2 = Finding::new(secret_input(LineRange::line(99).unwrap())).unwrap();
        assert_eq!(s1.stable_id(), s2.stable_id());
    }

    #[test]
    fn tags_and_engines_are_sorted_and_distinct() {
        let f = Finding::new(code_input("x", LineRange::whole_file())).unwrap();
        let tags: Vec<&str> = f.tags().iter().map(String::as_str).collect();
        assert_eq!(tags, ["CWE-89", "OWASP-A03"]);
        let v = serde_json::to_value(&f).unwrap();
        assert_eq!(v["engines"], json!(["code", "crypto"]));
        assert_eq!(
            (v["start_line"].clone(), v["end_line"].clone()),
            (json!(1), json!(1))
        );
        assert!(
            v.get("resolution").is_none(),
            "absent resolution is omitted"
        );
    }

    #[test]
    fn long_evidence_is_truncated() {
        let long = "y".repeat(5000);
        let f = Finding::new(code_input(&long, LineRange::whole_file())).unwrap();
        assert_eq!(f.evidence().chars().count(), 1000);
        assert!(f.evidence().ends_with("..."));
    }

    #[test]
    fn construction_rejects_bad_input() {
        let mut i = code_input("x", LineRange::whole_file());
        i.rule_id.clear();
        assert_eq!(Finding::new(i).unwrap_err(), FindingError::EmptyRuleId);
        let mut i = code_input("x", LineRange::whole_file());
        i.engines.clear();
        assert_eq!(Finding::new(i).unwrap_err(), FindingError::NoEngine);
    }

    #[test]
    fn json_round_trip() {
        for f in [
            Finding::new(secret_input(LineRange::line(12).unwrap())).unwrap(),
            Finding::new(code_input("eval(x)", LineRange::new(2, 5).unwrap())).unwrap(),
        ] {
            let s1 = serde_json::to_string(&f).unwrap();
            let back: Finding = serde_json::from_str(&s1).unwrap();
            assert_eq!(back, f);
            assert_eq!(serde_json::to_string(&back).unwrap(), s1);
        }
    }

    fn valid_json() -> Value {
        let f = Finding::new(NewFinding {
            rule_id: "iac.k8s.privileged".into(),
            title: "Privileged container".into(),
            description: "d".into(),
            severity: Severity::Medium,
            file: RelPath::parse("k8s/pod.yaml").unwrap(),
            lines: LineRange::new(4, 6).unwrap(),
            evidence: "privileged: true".into(),
            fingerprint: FingerprintSource::Snippet("privileged: true"),
            tags: vec![],
            engines: vec![Engine::Iac],
            resolution: None,
            details: Details::Misconfiguration(MisconfigurationDetails {
                resource: Some("Pod/web".into()),
                resolution: "Set privileged to false.".into(),
            }),
        })
        .unwrap();
        serde_json::to_value(f).unwrap()
    }

    #[test]
    fn deserialize_rejects_broken_invariants() {
        assert!(serde_json::from_value::<Finding>(valid_json()).is_ok());
        let cases: [(&str, Value); 9] = [
            ("evidence_fingerprint", json!("xyz")),
            ("kind", json!("code")),
            ("start_line", json!(0)),
            ("end_line", json!(3)),
            ("file", json!("/abs/path")),
            ("file", json!("a/../b")),
            ("stable_id", json!("ABC")),
            ("evidence", json!("z".repeat(1001))),
            ("engines", json!([])),
        ];
        for (field, bad) in cases {
            let mut v = valid_json();
            v[field] = bad.clone();
            assert!(
                serde_json::from_value::<Finding>(v).is_err(),
                "{field} = {bad}"
            );
        }
        let mut v = valid_json();
        v.as_object_mut().unwrap().remove("tags");
        assert!(
            serde_json::from_value::<Finding>(v).is_err(),
            "required field missing"
        );
    }
}
