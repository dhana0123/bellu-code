//! `--vex` application to vulnerability Findings (Req 16.2 to 16.4).
use bellu_scan_core::{TAG_VEX_UNDER_INVESTIGATION, apply_vex};
use bellu_scan_finding::{
    AdvisorySource, Details, Engine, Finding, FingerprintSource, LineRange, NewFinding, RelPath,
    Severity, SuppressionSource, VulnerabilityDetails,
};
use bellu_scan_vuln::VexDocument;

fn vuln(purl: &str, id: &str, aliases: &[&str]) -> Finding {
    Finding::new(NewFinding {
        rule_id: "vuln.advisory".into(),
        title: format!("{id} in {purl}"),
        description: "d".into(),
        severity: Severity::High,
        file: RelPath::parse("package-lock.json").unwrap(),
        lines: LineRange::whole_file(),
        evidence: purl.into(),
        fingerprint: FingerprintSource::Package {
            purl,
            advisory_group: Some(id),
        },
        tags: vec![],
        engines: vec![Engine::Vuln],
        resolution: None,
        details: Details::Vulnerability(VulnerabilityDetails {
            advisory_id: id.into(),
            aliases: aliases.iter().map(|a| (*a).to_owned()).collect(),
            purl: purl.into(),
            installed_version: "1".into(),
            fixed_version: String::new(),
            cvss: None,
            cvss_vector: None,
            kev: None,
            epss: None,
            source: AdvisorySource::Bskg,
            ignore_expired: None,
            reachable: None,
        }),
    })
    .unwrap()
}

const DOC: &str = r#"{"@context":"https://openvex.dev/ns/v0.2.0","statements":[
  {"vulnerability":{"name":"CVE-1","aliases":["GHSA-1"]},"products":[{"@id":"pkg:npm/a@1"}],
   "status":"not_affected","justification":"component_not_present"},
  {"vulnerability":{"name":"CVE-2"},"products":[{"@id":"pkg:npm/a@1"}],"status":"under_investigation"},
  {"vulnerability":{"name":"CVE-3"},"products":[{"@id":"pkg:npm/a@1"}],"status":"affected"}]}"#;

#[test]
fn matching_findings_are_suppressed_with_the_justification_and_the_rest_pass() {
    let doc = VexDocument::parse(DOC).unwrap();
    let findings = vec![
        vuln("pkg:npm/a@1", "GHSA-1", &["CVE-1"]),
        vuln("pkg:npm/b@1", "CVE-1", &[]),
        vuln("pkg:npm/a@1", "CVE-2", &[]),
        vuln("pkg:npm/a@1", "CVE-3", &[]),
    ];
    let (kept, suppressed) = apply_vex(&doc, findings);
    assert_eq!(suppressed.len(), 1);
    assert_eq!(suppressed[0].suppression.source, SuppressionSource::Vex);
    assert_eq!(suppressed[0].suppression.reason, "component_not_present");
    assert_eq!(kept.len(), 3);
    let tagged: Vec<&str> = kept
        .iter()
        .filter(|f| f.tags().contains(TAG_VEX_UNDER_INVESTIGATION))
        .map(|f| f.title())
        .collect();
    assert_eq!(tagged, ["CVE-2 in pkg:npm/a@1"]);
}

#[test]
fn bad_documents_report_the_first_error_and_a_missing_file_is_an_error() {
    assert!(
        VexDocument::parse("{}")
            .unwrap_err()
            .contains("not an OpenVEX")
    );
    let e = VexDocument::load(std::path::Path::new("/nonexistent/vex.json")).unwrap_err();
    assert!(!e.is_empty());
}
