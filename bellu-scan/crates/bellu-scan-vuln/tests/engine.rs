//! Vuln_Engine tests with an in-process transport; no socket is opened
//! (Req 14.20). Fixtures are written for these tests.
use std::collections::BTreeSet;
use std::path::PathBuf;
use std::sync::{Arc, Mutex};

use bellu_scan_config::{Secret, Settings};
use bellu_scan_core::{ArtifactStore, BufferSink, Engine, EngineOutcome, NetPolicy, ScanContext};
use bellu_scan_finding::{
    AdvisorySource, Details, EngineState, Package, RelPath, Relationship, Severity,
};
use bellu_scan_rules::{LoadOptions, RulePack};
use bellu_scan_vuln::{HttpRequest, HttpResponse, Transport, TransportError, VulnEngine};
use serde_json::{Value, json};

type Handler = dyn Fn(&HttpRequest) -> Result<HttpResponse, TransportError> + Send + Sync;

struct Fake {
    handler: Box<Handler>,
    seen: Mutex<Vec<String>>,
}

impl Fake {
    fn new(
        h: impl Fn(&HttpRequest) -> Result<HttpResponse, TransportError> + Send + Sync + 'static,
    ) -> Arc<Self> {
        Arc::new(Fake {
            handler: Box::new(h),
            seen: Mutex::default(),
        })
    }
}

impl Transport for Fake {
    fn send(&self, req: &HttpRequest) -> Result<HttpResponse, TransportError> {
        self.seen.lock().unwrap().push(req.url.clone());
        (self.handler)(req)
    }
}

fn ok(v: &Value) -> Result<HttpResponse, TransportError> {
    Ok(HttpResponse {
        status: 200,
        body: serde_json::to_vec(v).unwrap(),
    })
}

fn pkg(eco: &str, name: &str, version: &str, file: &str) -> Package {
    let ty = eco;
    Package {
        name: name.to_owned(),
        version: version.to_owned(),
        ecosystem: eco.to_owned(),
        purl: format!("pkg:{ty}/{name}@{version}"),
        cpe: None,
        relationship: Relationship::Direct,
        source_file: RelPath::parse(file).unwrap(),
        licenses: Vec::new(),
        tags: Vec::new(),
    }
}

fn context(packages: Vec<Package>, f: impl FnOnce(&mut Settings, &mut NetPolicy)) -> ScanContext {
    let mut settings = Settings::defaults(None);
    let mut net = NetPolicy {
        offline: false,
        proxy_unix: None,
    };
    f(&mut settings, &mut net);
    let pack = RulePack::load(&LoadOptions {
        skip_builtin: true,
        ..LoadOptions::default()
    })
    .unwrap_or_else(|e| panic!("{e}"));
    let artifacts = ArtifactStore::default();
    artifacts.add(bellu_scan_core::Artifact::Packages(packages));
    ScanContext {
        walk: Default::default(),
        progress: None,
        settings: Arc::new(settings),
        rules: Arc::new(pack),
        selected_rules: Arc::new(BTreeSet::new()),
        cache: None,
        artifacts: Arc::new(artifacts),
        net,
        target_root: PathBuf::from("."),
    }
}

fn with_bskg(s: &mut Settings, _: &mut NetPolicy) {
    s.vuln.bskg_url = Some("https://bskg.test/v1".to_owned());
    s.vuln.bskg_key = Some(Secret::new("sk-test-0123456789"));
}

fn run(engine: &VulnEngine, ctx: &ScanContext) -> (BufferSink, EngineOutcome) {
    let mut sink = BufferSink::default();
    let out = engine.finish(ctx, &mut sink).unwrap();
    (sink, out)
}

fn lodash_advisory(id: &str, aliases: &[&str], extra: Value) -> Value {
    let mut v = json!({
        "id": id,
        "aliases": aliases,
        "summary": "Prototype pollution",
        "affected": [{"package": {"ecosystem": "npm", "name": "lodash"},
            "ranges": [{"type": "SEMVER", "events": [
                {"introduced": "0"}, {"fixed": "4.17.19"},
                {"introduced": "4.18.0"}, {"fixed": "4.18.5"}]}]}],
    });
    for (k, x) in extra.as_object().unwrap() {
        v[k] = x.clone();
    }
    v
}

fn bskg_reply(req: &HttpRequest, records: &[Value]) -> Result<HttpResponse, TransportError> {
    let body: Value = serde_json::from_slice(&req.body).unwrap();
    let results: Vec<Value> = body["queries"]
        .as_array()
        .unwrap()
        .iter()
        .map(|q| {
            let p = q["purl"].as_str().unwrap();
            let advs: Vec<Value> = if p.contains("lodash") {
                records.to_vec()
            } else {
                vec![]
            };
            json!({"purl": p, "status": "ok", "advisories": advs, "next_page_token": null})
        })
        .collect();
    ok(&json!({"schema": 1, "generated_at": "2025-01-01T00:00:00Z", "results": results}))
}

#[test]
fn bskg_groups_aliases_and_emits_one_finding_per_file() {
    let a = lodash_advisory(
        "GHSA-aaaa-bbbb-cccc",
        &["CVE-2024-1"],
        json!({"severity": [{"type": "CVSS_V3", "score": "CVSS:3.1/AV:N/AC:L/PR:L/UI:N/S:U/C:H/I:N/A:N"}],
               "bskg": {"kev": true, "epss": {"score": 0.5, "percentile": 0.9}}}),
    );
    let b = lodash_advisory(
        "PYSEC-2024-9",
        &["CVE-2024-1"],
        json!({"severity": [{"type": "CVSS_V3", "score": "CVSS:3.0/AV:N/AC:L/PR:N/UI:N/S:U/C:L/I:N/A:N"}]}),
    );
    let fake = Fake::new(move |r| bskg_reply(r, &[a.clone(), b.clone()]));
    let ctx = context(
        vec![
            pkg("npm", "lodash", "4.17.10", "a/package-lock.json"),
            pkg("npm", "lodash", "4.17.10", "b/package-lock.json"),
            pkg("npm", "left-pad", "1.0.0", "a/package-lock.json"),
            pkg("generic", "blob", "1", "bin/x"),
        ],
        with_bskg,
    );
    let (sink, out) = run(&VulnEngine::with_transport(fake), &ctx);
    assert_eq!(out.state, EngineState::Ran);
    assert_eq!(out.data_source.as_deref(), Some("bskg"));
    assert_eq!(out.unresolved_purls, Some(1), "the generic package");
    assert_eq!(sink.findings.len(), 2, "one per file, one group");
    let mut files = Vec::new();
    for raw in &sink.findings {
        let f = &raw.finding;
        files.push(f.file().as_str().to_owned());
        // 6.5 (CVSS 3.1 PR:L) vs 5.3 -> group max 6.5 medium, KEV raises to high.
        assert_eq!(f.severity(), Severity::High);
        assert_eq!(raw.cvss, None, "the bump must not be undone by the core");
        let Details::Vulnerability(d) = f.details() else {
            panic!("kind")
        };
        assert_eq!(d.advisory_id, "CVE-2024-1");
        assert_eq!(d.aliases, ["GHSA-aaaa-bbbb-cccc", "PYSEC-2024-9"]);
        assert_eq!(d.fixed_version, "4.17.19");
        assert_eq!(d.cvss, Some(6.5));
        assert_eq!((d.kev, d.epss), (Some(true), Some(0.5)));
        assert_eq!(d.source, AdvisorySource::Bskg);
        assert!(f.tags().contains("CVE-2024-1"));
    }
    files.sort();
    assert_eq!(files, ["a/package-lock.json", "b/package-lock.json"]);
    assert!(
        sink.warnings
            .iter()
            .any(|w| w.code == "vuln_unsupported_ecosystem")
    );
}

#[test]
fn version_outside_ranges_and_without_fix() {
    let a = lodash_advisory("GHSA-1", &[], json!({}));
    let fake = Fake::new(move |r| bskg_reply(r, std::slice::from_ref(&a)));
    // 4.17.19 is the fixed bound (exclusive); 4.18.2 is inside the second range.
    let ctx = context(
        vec![
            pkg("npm", "lodash", "4.17.19", "a/package-lock.json"),
            pkg("npm", "lodash", "4.18.2", "b/package-lock.json"),
        ],
        with_bskg,
    );
    let (sink, _) = run(&VulnEngine::with_transport(fake), &ctx);
    assert_eq!(sink.findings.len(), 1);
    let f = &sink.findings[0].finding;
    assert_eq!(f.file().as_str(), "b/package-lock.json");
    let Details::Vulnerability(d) = f.details() else {
        panic!("kind")
    };
    assert_eq!(d.fixed_version, "4.18.5");
    // No score, no label, no KEV data: medium, KEV and EPSS absent (Req 15.8, 15.9).
    assert_eq!(f.severity(), Severity::Medium);
    assert_eq!((d.cvss, d.kev, d.epss), (None, None, None));
}

#[test]
fn osv_fallback_records_source_and_absent_kev() {
    let adv = lodash_advisory(
        "GHSA-9",
        &[],
        json!({"database_specific": {"severity": "HIGH"}}),
    );
    let fake = Fake::new(move |r| {
        if r.url.ends_with("/v1/querybatch") {
            let body: Value = serde_json::from_slice(&r.body).unwrap();
            let n = body["queries"].as_array().unwrap().len();
            let results: Vec<Value> = (0..n)
                .map(|_| json!({"vulns": [{"id": "GHSA-9"}]}))
                .collect();
            ok(&json!({"results": results}))
        } else if r.url.ends_with("/v1/vulns/GHSA-9") {
            ok(&adv)
        } else {
            Ok(HttpResponse {
                status: 404,
                body: b"{}".to_vec(),
            })
        }
    });
    let ctx = context(
        vec![pkg("npm", "lodash", "4.0.0", "package-lock.json")],
        |_, _| {},
    );
    let (sink, out) = run(&VulnEngine::with_transport(fake), &ctx);
    assert_eq!(out.data_source.as_deref(), Some("osv"));
    let f = &sink.findings[0].finding;
    assert_eq!(f.severity(), Severity::High);
    let Details::Vulnerability(d) = f.details() else {
        panic!("kind")
    };
    assert_eq!((d.source, d.kev, d.epss), (AdvisorySource::Osv, None, None));
}

#[test]
fn both_sources_failing_marks_the_engine_failed_with_both_reasons() {
    let fake = Fake::new(|r| {
        if r.url.contains("bskg.test") {
            Err(TransportError::Timeout)
        } else {
            Ok(HttpResponse {
                status: 503,
                body: b"{}".to_vec(),
            })
        }
    });
    let ctx = context(
        vec![
            pkg("npm", "lodash", "4.0.0", "package-lock.json"),
            pkg("npm", "left-pad", "1.0.0", "package-lock.json"),
        ],
        with_bskg,
    );
    let (sink, out) = run(&VulnEngine::with_transport(fake), &ctx);
    assert_eq!(out.state, EngineState::Failed);
    let reason = out.reason.unwrap();
    assert!(
        reason.starts_with("bskg: ") && reason.contains("; osv: "),
        "{reason}"
    );
    assert!(
        reason.contains("timeout") && reason.contains("http 503"),
        "{reason}"
    );
    assert_eq!(out.unresolved_purls, Some(2));
    assert!(sink.findings.is_empty());
    assert!(
        sink.warnings
            .iter()
            .any(|w| w.code == "vuln_unresolved_purls")
    );
    assert!(!reason.contains("sk-test"), "the key never appears");
}

#[test]
fn offline_makes_no_request_and_reports_unresolved() {
    let fake = Fake::new(|_| panic!("no request expected"));
    let ctx = context(
        vec![pkg("npm", "lodash", "4.0.0", "package-lock.json")],
        |s, n| {
            s.offline = true;
            n.offline = true;
        },
    );
    let (sink, out) = run(&VulnEngine::with_transport(fake.clone()), &ctx);
    assert!(fake.seen.lock().unwrap().is_empty());
    assert!(sink.findings.is_empty());
    assert_eq!(out.unresolved_purls, Some(1));
    // Offline is not a source failure: the status stays `ran` (Req 14.17).
    assert_eq!(out.state, EngineState::Ran);
}

#[test]
fn unparseable_version_is_a_warning_and_the_package_is_skipped() {
    let adv = json!({"id": "GHSA-py", "affected": [{"package": {"ecosystem": "PyPI", "name": "requests"},
        "ranges": [{"type": "ECOSYSTEM", "events": [{"introduced": "0"}, {"fixed": "3.0"}]}]}]});
    let fake = Fake::new(move |r| {
        let body: Value = serde_json::from_slice(&r.body).unwrap();
        let results: Vec<Value> = body["queries"]
            .as_array()
            .unwrap()
            .iter()
            .map(|q| json!({"purl": q["purl"], "status": "ok", "advisories": [adv.clone()], "next_page_token": null}))
            .collect();
        ok(&json!({"schema": 1, "generated_at": "2025-01-01T00:00:00Z", "results": results}))
    });
    let ctx = context(
        vec![
            pkg("pypi", "requests", "not.a.version!", "requirements.txt"),
            pkg("pypi", "requests", "2.0.0", "other/requirements.txt"),
        ],
        with_bskg,
    );
    let (sink, _) = run(&VulnEngine::with_transport(fake), &ctx);
    assert_eq!(sink.findings.len(), 1);
    assert_eq!(
        sink.findings[0].finding.file().as_str(),
        "other/requirements.txt"
    );
    let w = sink
        .warnings
        .iter()
        .find(|w| w.code == "vuln_unparseable_version")
        .expect("warning");
    assert!(w.message.contains("requests") && w.message.contains("not.a.version!"));
}

#[test]
fn malicious_package_ids_are_critical() {
    let mal = json!({"id": "MAL-2024-1", "affected": [{"package": {"ecosystem": "npm", "name": "lodash"},
        "versions": ["4.0.0"]}]});
    let fake = Fake::new(move |r| bskg_reply(r, std::slice::from_ref(&mal)));
    let ctx = context(
        vec![pkg("npm", "lodash", "4.0.0", "package-lock.json")],
        with_bskg,
    );
    let (sink, _) = run(&VulnEngine::with_transport(fake), &ctx);
    let f = &sink.findings[0].finding;
    assert_eq!(f.severity(), Severity::Critical);
    assert!(f.tags().contains("malicious-package"));
}

#[test]
fn bskg_cpe_matches_are_reported_and_v4_vectors_are_scored() {
    let a = lodash_advisory(
        "GHSA-cpe1-cpe1-cpe1",
        &[],
        json!({"severity": [{"type": "CVSS_V4", "score": "CVSS:4.0/AV:N/AC:L/AT:N/PR:N/UI:N/VC:H/VI:H/VA:H/SC:N/SI:N/SA:N"}],
               "bskg": {"cpe_matches": ["cpe:2.3:a:lodash:lodash:4.0.0:*:*:*:*:node.js:*:*"],
                        "epss": {"score": 0.25}}}),
    );
    let fake = Fake::new(move |r| bskg_reply(r, std::slice::from_ref(&a)));
    let ctx = context(
        vec![pkg("npm", "lodash", "4.0.0", "package-lock.json")],
        with_bskg,
    );
    let (sink, _) = run(&VulnEngine::with_transport(fake), &ctx);
    let f = &sink.findings[0].finding;
    assert!(
        f.description()
            .contains("BSKG matched by CPE: cpe:2.3:a:lodash:lodash:4.0.0:*:*:*:*:node.js:*:*.")
    );
    let Details::Vulnerability(d) = f.details() else {
        panic!("kind")
    };
    assert_eq!((d.cvss, d.epss), (Some(9.3), Some(0.25)));
    assert_eq!(f.severity(), Severity::Critical);
}

#[test]
fn no_osv_fallback_setting_never_contacts_osv() {
    let fake = Fake::new(|r| {
        if r.url.contains("bskg.test") {
            Err(TransportError::Timeout)
        } else {
            panic!("OSV contacted: {}", r.url)
        }
    });
    let ctx = context(
        vec![pkg("npm", "lodash", "4.0.0", "package-lock.json")],
        |s, n| {
            with_bskg(s, n);
            s.vuln.osv_fallback = false;
        },
    );
    let (sink, out) = run(&VulnEngine::with_transport(fake.clone()), &ctx);
    assert!(sink.findings.is_empty());
    assert_eq!(out.unresolved_purls, Some(1));
    assert!(
        fake.seen
            .lock()
            .unwrap()
            .iter()
            .all(|u| u.contains("bskg.test"))
    );
    assert!(
        sink.warnings
            .iter()
            .any(|w| w.code == "vuln_unresolved_purls")
    );
}

fn status_run(bskg: Value) -> BufferSink {
    let a = lodash_advisory("GHSA-9", &[], json!({"bskg": bskg}));
    let fake = Fake::new(move |r| bskg_reply(r, std::slice::from_ref(&a)));
    let ctx = context(
        vec![pkg("npm", "lodash", "9.9.9", "package-lock.json")],
        with_bskg,
    );
    run(&VulnEngine::with_transport(fake), &ctx).0
}

#[test]
fn deprecated_and_end_of_life_flags_give_low_findings() {
    let sink = status_run(json!({"deprecated": true, "end_of_life": true}));
    let mut seen: Vec<(String, String, Severity)> = sink
        .findings
        .iter()
        .map(|r| {
            let f = &r.finding;
            let tag = f.tags().iter().next().cloned().unwrap_or_default();
            (f.rule_id().to_owned(), tag, f.severity())
        })
        .collect();
    seen.sort();
    assert_eq!(
        seen,
        [
            ("vuln.deprecated".into(), "deprecated".into(), Severity::Low),
            (
                "vuln.end-of-life".into(),
                "end-of-life".into(),
                Severity::Low
            ),
        ]
    );
}

#[test]
fn absent_or_false_flags_give_no_finding() {
    assert!(status_run(json!({})).findings.is_empty());
    assert!(
        status_run(json!({"deprecated": false, "end_of_life": false}))
            .findings
            .is_empty()
    );
}

fn os_pkg(ty: &str, name: &str, version: &str, qualifiers: &str, file: &str) -> Package {
    let mut p = pkg(ty, name, version, file);
    p.purl = format!("pkg:{ty}/{name}@{version}{qualifiers}");
    p
}

/// Advisory data by release, as OSV files it: one record per release.
fn os_reply(req: &HttpRequest) -> Result<HttpResponse, TransportError> {
    let body: Value = serde_json::from_slice(&req.body).unwrap();
    let rec = |eco: &str, name: &str, fixed: &str| {
        json!({"id": format!("DSA-{eco}"), "affected": [{"package": {"ecosystem": eco, "name": name},
            "ranges": [{"type": "ECOSYSTEM", "events": [{"introduced": "0"}, {"fixed": fixed}]}]}]})
    };
    let results: Vec<Value> = body["queries"]
        .as_array()
        .unwrap()
        .iter()
        .map(|q| {
            let p = q["purl"].as_str().unwrap();
            let advs = if p.contains("/openssl@") {
                vec![
                    rec("Debian:11", "openssl", "9-1"),
                    rec("Debian:12", "openssl", "3.0.11-1~deb12u2"),
                ]
            } else if p.contains("/busybox@") {
                vec![rec("Alpine:v3.19", "busybox", "1.36.1-r16")]
            } else {
                vec![]
            };
            json!({"purl": p, "status": "ok", "advisories": advs, "next_page_token": null})
        })
        .collect();
    ok(&json!({"schema": 1, "generated_at": "2025-01-01T00:00:00Z", "results": results}))
}

#[test]
fn os_packages_match_only_advisories_of_their_release() {
    let fake = Fake::new(os_reply);
    let ctx = context(
        vec![
            // Binary package libssl3 of source openssl; the query uses the source name
            // and carries no qualifier.
            os_pkg(
                "deb",
                "libssl3",
                "3.0.11-1~deb12u1",
                "?arch=amd64&distro=debian-12&upstream=openssl",
                "var/lib/dpkg/status",
            ),
            os_pkg(
                "deb",
                "openssl",
                "3.0.11-1~deb12u2",
                "?distro=debian-12",
                "other/status",
            ),
            os_pkg(
                "apk",
                "busybox",
                "1.36.1-r15",
                "?distro=alpine-3.19.1",
                "lib/apk/db/installed",
            ),
            os_pkg(
                "apk",
                "busybox",
                "1.36.1-r15",
                "?distro=alpine-3.18.4",
                "old/installed",
            ),
            // No distro: not matched, one warning.
            os_pkg("deb", "openssl", "1.0", "", "norelease/status"),
            // A distribution without a comparer is unresolved.
            os_pkg("rpm", "bash", "5.2-1", "?distro=fedora-39", "rpmdb"),
        ],
        with_bskg,
    );
    let fake2 = fake.clone();
    let (sink, out) = run(&VulnEngine::with_transport(fake), &ctx);
    let mut got: Vec<(String, String, String)> = sink
        .findings
        .iter()
        .map(|r| {
            let f = &r.finding;
            let Details::Vulnerability(d) = f.details() else {
                panic!("kind")
            };
            (
                f.file().as_str().to_owned(),
                d.advisory_id.clone(),
                d.fixed_version.clone(),
            )
        })
        .collect();
    got.sort();
    assert_eq!(
        got,
        [
            (
                "lib/apk/db/installed".to_owned(),
                "DSA-Alpine:v3.19".to_owned(),
                "1.36.1-r16".to_owned()
            ),
            (
                "var/lib/dpkg/status".to_owned(),
                "DSA-Debian:12".to_owned(),
                "3.0.11-1~deb12u2".to_owned()
            ),
        ]
    );
    assert!(
        sink.warnings
            .iter()
            .any(|w| w.code == "vuln_os_release_unknown" && w.message.contains('1')),
    );
    assert!(
        sink.warnings
            .iter()
            .any(|w| w.code == "vuln_unsupported_ecosystem" && w.message.contains("fedora"))
    );
    assert_eq!(out.unresolved_purls, Some(2));
    let seen = fake2.seen.lock().unwrap().join(" ");
    assert!(!seen.contains("distro") && !seen.contains("upstream") && !seen.contains("libssl3"));
}
