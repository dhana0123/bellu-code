//! The committed output schema matches the types, and sample Reports
//! validate against it (Requirement 2.7, 2.10, 2.16, 2.17).

use std::path::PathBuf;

use bellu_scan_finding::{
    AdvisorySource, AiInventoryDetails, CodeDetails, DataClassificationDetails, Dependency,
    Details, Engine, EngineStatus, Finding, FingerprintSource, LineRange, MisconfigurationDetails,
    NewFinding, OUTPUT_SCHEMA_FILE, Package, Reachable, RelPath, Relationship, Report, SbomDetails,
    SecretDetails, Severity, SkipReason, Skipped, SuppressedFinding, Suppression,
    SuppressionSource, Tool, TraceStep, TraceStepKind, VulnerabilityDetails, Warning, dedupe,
    output_schema, output_schema_text, sort_findings,
};
use serde_json::{Value, json};

fn schema_path() -> PathBuf {
    PathBuf::from(env!("CARGO_MANIFEST_DIR"))
        .join("../../schema")
        .join(OUTPUT_SCHEMA_FILE)
}

#[test]
fn committed_schema_is_up_to_date() {
    let generated = output_schema_text();
    let path = schema_path();
    if std::env::var_os("BELLU_SCAN_UPDATE_SCHEMA").is_some() {
        std::fs::write(&path, &generated).unwrap();
    }
    let committed = std::fs::read_to_string(&path).unwrap_or_else(|e| {
        panic!(
            "read {}: {e}; regenerate with BELLU_SCAN_UPDATE_SCHEMA=1",
            path.display()
        )
    });
    assert!(
        committed == generated,
        "{} is stale; regenerate with BELLU_SCAN_UPDATE_SCHEMA=1 cargo test -p bellu-scan-finding --test schema",
        path.display()
    );
}

fn p(s: &str) -> RelPath {
    RelPath::parse(s).unwrap()
}

fn finding(
    rule: &str,
    file: &str,
    lines: LineRange,
    ev: &str,
    fp: FingerprintSource<'_>,
    d: Details,
) -> Finding {
    Finding::new(NewFinding {
        rule_id: rule.into(),
        title: format!("title of {rule}"),
        description: format!("description of {rule}"),
        severity: Severity::Medium,
        file: p(file),
        lines,
        evidence: ev.into(),
        fingerprint: fp,
        tags: vec!["CWE-1".into()],
        engines: vec![match d.kind() {
            bellu_scan_finding::Kind::Sbom => Engine::Sbom,
            bellu_scan_finding::Kind::Vulnerability => Engine::Vuln,
            bellu_scan_finding::Kind::Misconfiguration | bellu_scan_finding::Kind::Posture => {
                Engine::Iac
            }
            bellu_scan_finding::Kind::Secret | bellu_scan_finding::Kind::DataClassification => {
                Engine::Secrets
            }
            bellu_scan_finding::Kind::AiInventory => Engine::Ai,
            bellu_scan_finding::Kind::Code => Engine::Code,
        }],
        resolution: Some("fix it".into()),
        details: d,
    })
    .unwrap()
}

/// A Report with one Finding of every Kind and an entry in every list.
fn full_report() -> Report {
    let purl = "pkg:npm/lodash@4.17.20";
    let one = LineRange::line(3).unwrap();
    let mut findings = vec![
        finding(
            "sbom.package",
            "package-lock.json",
            LineRange::whole_file(),
            "lodash@4.17.20",
            FingerprintSource::Package {
                purl,
                advisory_group: None,
            },
            Details::Sbom(SbomDetails {
                name: "lodash".into(),
                version: "4.17.20".into(),
                ecosystem: "npm".into(),
                purl: purl.into(),
                cpe: Some("cpe:2.3:a:lodash:lodash:4.17.20:*:*:*:*:*:*:*".into()),
                relationship: Relationship::Direct,
                source_file: p("package-lock.json"),
                licenses: vec!["MIT".into()],
            }),
        ),
        finding(
            "GHSA-35jh-r3h4-6jhm",
            "package-lock.json",
            LineRange::whole_file(),
            "lodash@4.17.20",
            FingerprintSource::Package {
                purl,
                advisory_group: Some("CVE-2021-23337"),
            },
            Details::Vulnerability(VulnerabilityDetails {
                advisory_id: "GHSA-35jh-r3h4-6jhm".into(),
                aliases: vec!["CVE-2021-23337".into()],
                purl: purl.into(),
                installed_version: "4.17.20".into(),
                fixed_version: "4.17.21".into(),
                cvss: Some(7.2),
                cvss_vector: Some("CVSS:3.1/AV:N/AC:L/PR:H/UI:N/S:U/C:H/I:H/A:H".into()),
                kev: Some(false),
                epss: Some(0.01),
                source: AdvisorySource::Bskg,
                ignore_expired: Some(true),
                reachable: Some(Reachable::Unknown),
            }),
        ),
        finding(
            "iac.k8s.privileged",
            "k8s/pod.yaml",
            LineRange::new(4, 6).unwrap(),
            "privileged: true",
            FingerprintSource::Snippet("privileged: true"),
            Details::Misconfiguration(MisconfigurationDetails {
                resource: Some("Pod/web".into()),
                resolution: "Set privileged to false.".into(),
            }),
        ),
        finding(
            "posture.tls",
            "nginx.conf",
            one,
            "ssl_protocols TLSv1",
            FingerprintSource::Snippet("ssl_protocols TLSv1"),
            Details::Posture(MisconfigurationDetails {
                resource: None,
                resolution: "Use TLS 1.2+.".into(),
            }),
        ),
        finding(
            "secrets.aws.access-key-id",
            ".env",
            one,
            "AWS=AKIAIOSFODNN7EXAMPLE",
            FingerprintSource::Secret("AKIAIOSFODNN7EXAMPLE"),
            Details::Secret(SecretDetails {
                redacted: String::new(),
                verification: None,
                ..Default::default()
            }),
        ),
        finding(
            "data.email",
            "users.csv",
            LineRange::whole_file(),
            "email detected",
            FingerprintSource::Snippet("email"),
            Details::DataClassification(DataClassificationDetails {
                category: "email".into(),
            }),
        ),
        finding(
            "ai.sdk",
            "src/日本/app.py",
            one,
            "import openai",
            FingerprintSource::Snippet("import openai"),
            Details::AiInventory(AiInventoryDetails {
                provider: "openai".into(),
                model_or_sdk: "openai".into(),
            }),
        ),
        finding(
            "code.py.sqli",
            "app/db.py",
            LineRange::new(10, 12).unwrap(),
            "cur.execute(\"...\" + q)",
            FingerprintSource::Snippet("cur.execute(\"...\" + q)"),
            Details::Code(CodeDetails {
                language: "python".into(),
                cwe: "CWE-89".into(),
                trace: vec![
                    TraceStep {
                        file: p("app/web.py"),
                        line: 2,
                        step: TraceStepKind::Source,
                    },
                    TraceStep {
                        file: p("app/db.py"),
                        line: 11,
                        step: TraceStepKind::Propagate,
                    },
                    TraceStep {
                        file: p("app/db.py"),
                        line: 12,
                        step: TraceStepKind::Sink,
                    },
                ],
                context: Some("def f(q):".into()),
                fix: None,
            }),
        ),
    ];
    findings = dedupe(findings);
    sort_findings(&mut findings);
    let suppressed_one = findings.pop().unwrap();
    let mut r = Report::new(Tool::new("0.1.0", "2025.1.0"), ".");
    r.findings = findings;
    r.suppressed = vec![SuppressedFinding {
        finding: suppressed_one,
        suppression: Suppression {
            source: SuppressionSource::IgnoreFile,
            reason: "test data".into(),
        },
    }];
    r.skipped = vec![Skipped {
        file: p("big.bin"),
        reason: SkipReason::TooLarge,
    }];
    r.warnings = vec![
        Warning::new("regex_timeout", "rule stopped")
            .with_file(p("min.js"))
            .with_rule_id("r"),
    ];
    let mut vuln = EngineStatus::failed(Engine::Vuln, "bskg: timeout; osv: http 503");
    vuln.data_source = Some("osv".into());
    vuln.unresolved_purls = Some(41);
    r.engines = vec![
        EngineStatus::ran(Engine::Secrets),
        EngineStatus::skipped(Engine::Ai, "not selected"),
        vuln,
    ];
    r.packages = vec![Package {
        name: "lodash".into(),
        version: "4.17.20".into(),
        ecosystem: "npm".into(),
        purl: purl.into(),
        cpe: None,
        relationship: Relationship::Direct,
        source_file: p("package-lock.json"),
        licenses: vec!["MIT".into()],
        tags: vec![],
    }];
    r.dependencies = vec![Dependency {
        from: "pkg:npm/app@1.0.0".into(),
        to: purl.into(),
    }];
    r
}

fn validator() -> jsonschema::Validator {
    jsonschema::validator_for(&output_schema()).expect("schema compiles")
}

#[test]
fn sample_reports_validate() {
    let v = validator();
    for r in [
        Report::new(Tool::new("0.1.0", "2025.1.0"), "."),
        full_report(),
    ] {
        let doc = serde_json::to_value(&r).unwrap();
        let errors: Vec<String> = v
            .iter_errors(&doc)
            .map(|e| format!("{e} at {}", e.instance_path))
            .collect();
        assert!(errors.is_empty(), "{errors:#?}");
    }
}

#[test]
fn full_report_round_trips() {
    let r = full_report();
    let s1 = serde_json::to_string(&r).unwrap();
    let back: Report = serde_json::from_str(&s1).unwrap();
    assert_eq!(back, r);
    assert_eq!(serde_json::to_string(&back).unwrap(), s1);
    let doc: Value = serde_json::from_str(&s1).unwrap();
    assert_eq!(doc["suppressed"][0]["suppression"]["source"], "ignore_file");
    assert!(
        doc["suppressed"][0]["stable_id"].is_string(),
        "suppressed entry carries Finding fields"
    );
    assert!(!s1.contains("AKIAIOSFODNN7EXAMPLE"));
}

/// A named edit that breaks the output contract.
type Break = (&'static str, Box<dyn Fn(&mut Value)>);

#[test]
fn schema_rejects_contract_breaks() {
    let v = validator();
    let good = serde_json::to_value(full_report()).unwrap();
    assert!(v.is_valid(&good));
    let breaks: Vec<Break> = vec![
        (
            "missing list",
            Box::new(|d| drop(d.as_object_mut().unwrap().remove("skipped"))),
        ),
        (
            "start_line 0",
            Box::new(|d| d["findings"][0]["start_line"] = json!(0)),
        ),
        (
            "absolute file",
            Box::new(|d| d["findings"][0]["file"] = json!("/etc/passwd")),
        ),
        (
            "dot-dot file",
            Box::new(|d| d["findings"][0]["file"] = json!("a/../b")),
        ),
        (
            "bad kind",
            Box::new(|d| d["findings"][0]["kind"] = json!("license")),
        ),
        (
            "bad severity",
            Box::new(|d| d["findings"][0]["severity"] = json!("HIGH")),
        ),
        (
            "long evidence",
            Box::new(|d| d["findings"][0]["evidence"] = json!("x".repeat(1001))),
        ),
        (
            "bad stable_id",
            Box::new(|d| d["findings"][0]["stable_id"] = json!("ABC")),
        ),
        (
            "empty engines",
            Box::new(|d| d["findings"][0]["engines"] = json!([])),
        ),
        (
            "duplicate tags",
            Box::new(|d| d["findings"][0]["tags"] = json!(["a", "a"])),
        ),
        (
            "failed without reason",
            Box::new(|d| drop(d["engines"][2].as_object_mut().unwrap().remove("reason"))),
        ),
        (
            "bad schema_version",
            Box::new(|d| d["schema_version"] = json!("1")),
        ),
        (
            "bad skip reason",
            Box::new(|d| d["skipped"][0]["reason"] = json!("huge")),
        ),
    ];
    for (name, f) in breaks {
        let mut d = good.clone();
        f(&mut d);
        assert!(!v.is_valid(&d), "{name} should fail validation");
    }
    // `..x` and `.env` are legal segments.
    let mut d = good.clone();
    d["findings"][0]["file"] = json!(".config/..x/a");
    assert!(v.is_valid(&d));
}
