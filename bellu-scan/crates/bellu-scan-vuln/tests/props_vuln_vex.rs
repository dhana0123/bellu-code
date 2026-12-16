//! Property tests for the EPSS range (Property 57) and VEX suppression and
//! justification (Properties 65 and 66). Offline: documents are built in
//! memory and Findings are applied through `apply_vex`.
use bellu_scan_core::{TAG_VEX_UNDER_INVESTIGATION, apply_vex};
use bellu_scan_finding::{
    AdvisorySource, Details, Engine, Finding, FingerprintSource, LineRange, NewFinding, RelPath,
    Relationship, SbomDetails, Severity, SuppressionSource, VulnerabilityDetails,
};
use bellu_scan_vuln::record::{BskgData, Epss};
use bellu_scan_vuln::vex::Product;
use bellu_scan_vuln::{Record, VexDocument, assess, group_records};
use proptest::prelude::*;
use serde_json::{Value, json};

// ------------------------------------------------------------ Property 57

/// An EPSS number: in range, out of range or not finite.
fn epss_number() -> impl Strategy<Value = f64> {
    prop_oneof![
        6 => (0u32..=1000).prop_map(|t| f64::from(t) / 1000.0),
        1 => Just(0.0),
        1 => Just(1.0),
        1 => prop::sample::select(vec![
            -0.001, 1.001, 1.5, -1.0, 100.0, f64::NAN, f64::INFINITY, f64::NEG_INFINITY,
        ]),
    ]
}

fn valid_epss(x: Option<f64>) -> bool {
    x.is_none_or(|x| x.is_finite() && (0.0..=1.0).contains(&x))
}

proptest! {
    #![proptest_config(ProptestConfig::with_cases(300))]

    // Feature: bellu-scan, Property 57: EPSS range
    /// **Validates: Requirements 14.22, 15.8, 15.16**
    #[test]
    fn prop57_epss_range(
        epss in prop::collection::vec(
            prop::option::of(prop::option::of((
                prop::option::of(epss_number()),
                prop::option::of(epss_number()),
            ))),
            1..6,
        ),
        pool in prop::collection::vec(prop::collection::btree_set(0usize..4, 0..3), 6),
    ) {
        // Validation: any score or percentile outside 0.0 to 1.0, or not
        // finite, rejects the record.
        let records: Vec<Record> = epss
            .iter()
            .enumerate()
            .map(|(i, e)| {
                let mut r = Record::default();
                r.osv.id = format!("ID-{i}");
                r.osv.aliases = pool[i].iter().map(|a| format!("CVE-{a}")).collect();
                r.bskg = e.map(|e| BskgData {
                    epss: e.map(|(score, percentile)| Epss { score, percentile }),
                    ..BskgData::default()
                });
                r
            })
            .collect();
        for (r, e) in records.iter().zip(&epss) {
            let ok = e
                .flatten()
                .is_none_or(|(score, pct)| valid_epss(score) && valid_epss(pct));
            prop_assert_eq!(r.validate().is_ok(), ok, "{:?}", e);
        }

        // Accepted records: the Finding's epss is the highest score of the
        // alias group, within 0.0 to 1.0, and absent when no member has one.
        let accepted: Vec<&Record> = records.iter().filter(|r| r.validate().is_ok()).collect();
        let groups = group_records(&accepted);
        let total: usize = groups.iter().map(|g| g.members.len()).sum();
        prop_assert_eq!(total, accepted.len());
        for g in &groups {
            let want = g
                .members
                .iter()
                .filter_map(|m| m.bskg.as_ref()?.epss.as_ref()?.score)
                .fold(None, |best: Option<f64>, s| Some(best.map_or(s, |b| b.max(s))));
            let got = assess(&g.members).epss;
            prop_assert_eq!(got, want);
            if let Some(e) = got {
                prop_assert!((0.0..=1.0).contains(&e));
            }
        }
    }
}

// ------------------------------------------------------- Properties 65, 66

const PRODUCTS: [(&str, &str, &str); 5] = [
    ("npm", "a", "1"),
    ("npm", "a", "2"),
    ("npm", "@s/b", "1"),
    ("pypi", "c", "1"),
    ("cargo", "d", "1"),
];
const IDS: [&str; 4] = [
    "CVE-2024-0001",
    "CVE-2024-0002",
    "GHSA-aaaa-0001",
    "GHSA-aaaa-0002",
];
const MAX_REASON: usize = 1024;

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
enum Status {
    NotAffected,
    Affected,
    Fixed,
    UnderInvestigation,
}

#[derive(Clone, Debug)]
struct Stmt {
    ids: Vec<usize>,
    lower_ids: bool,
    product: usize,
    versionless: bool,
    qualifiers: bool,
    status: Status,
    /// Which spelling of the status the format uses.
    variant: bool,
    justification: Option<String>,
    detail: Option<String>,
}

fn free_text() -> impl Strategy<Value = String> {
    prop_oneof![
        4 => "[a-z_ \\n\\x1b\\t]{0,20}",
        1 => (400usize..700).prop_map(|n| "é".repeat(n)),
    ]
}

fn stmt() -> impl Strategy<Value = Stmt> {
    (
        prop::collection::vec(0usize..IDS.len(), 1..4),
        any::<bool>(),
        0usize..PRODUCTS.len(),
        any::<bool>(),
        any::<bool>(),
        prop::sample::select(vec![
            Status::NotAffected,
            Status::Affected,
            Status::Fixed,
            Status::UnderInvestigation,
        ]),
        any::<bool>(),
        prop::option::of(free_text()),
        prop::option::of(free_text()),
    )
        .prop_map(
            |(ids, lower_ids, product, versionless, qualifiers, status, variant, j, d)| Stmt {
                ids,
                lower_ids,
                product,
                versionless,
                qualifiers,
                status,
                variant,
                justification: j,
                detail: d,
            },
        )
}

fn purl_of(product: usize, versionless: bool, qualifiers: bool) -> String {
    let (ty, name, ver) = PRODUCTS[product];
    let mut s = format!("pkg:{ty}/{name}");
    if !versionless {
        s.push_str(&format!("@{ver}"));
    }
    if qualifiers {
        s.push_str("?arch=x#sub/path");
    }
    s
}

fn id_text(s: &Stmt, i: usize) -> String {
    let id = IDS[i];
    if s.lower_ids {
        id.to_ascii_lowercase()
    } else {
        id.to_owned()
    }
}

fn openvex_status(s: &Stmt) -> &'static str {
    match s.status {
        Status::NotAffected => "not_affected",
        Status::Affected => "affected",
        Status::Fixed => "fixed",
        Status::UnderInvestigation => "under_investigation",
    }
}

fn cyclonedx_state(s: &Stmt) -> &'static str {
    match (s.status, s.variant) {
        (Status::NotAffected, false) => "not_affected",
        (Status::NotAffected, true) => "false_positive",
        (Status::Fixed, false) => "resolved",
        (Status::Fixed, true) => "resolved_with_pedigree",
        (Status::UnderInvestigation, _) => "in_triage",
        (Status::Affected, _) => "exploitable",
    }
}

fn openvex(stmts: &[Stmt]) -> Value {
    let list: Vec<Value> = stmts
        .iter()
        .map(|s| {
            let purl = purl_of(s.product, s.versionless, s.qualifiers);
            let product = if s.variant {
                json!({"@id": purl})
            } else {
                json!({"identifiers": {"purl": purl}})
            };
            let mut v = json!({
                "vulnerability": {
                    "name": id_text(s, s.ids[0]),
                    "aliases": s.ids[1..].iter().map(|i| id_text(s, *i)).collect::<Vec<_>>(),
                },
                "products": [product],
                "status": openvex_status(s),
            });
            if let Some(j) = &s.justification {
                v["justification"] = json!(j);
            }
            if let Some(d) = &s.detail {
                v["impact_statement"] = json!(d);
            }
            v
        })
        .collect();
    json!({
        "@context": "https://openvex.dev/ns/v0.2.0",
        "@id": "https://example.com/vex/1",
        "author": "a",
        "timestamp": "2024-01-01T00:00:00Z",
        "version": 1,
        "statements": list,
    })
}

fn cyclonedx(stmts: &[Stmt]) -> Value {
    let components: Vec<Value> = stmts
        .iter()
        .enumerate()
        .map(|(i, s)| {
            json!({
                "bom-ref": format!("r{i}"),
                "type": "library",
                "name": "x",
                "purl": purl_of(s.product, s.versionless, s.qualifiers),
            })
        })
        .collect();
    let vulns: Vec<Value> = stmts
        .iter()
        .enumerate()
        .map(|(i, s)| {
            let mut analysis = json!({"state": cyclonedx_state(s)});
            if let Some(j) = &s.justification {
                analysis["justification"] = json!(j);
            }
            if let Some(d) = &s.detail {
                analysis["detail"] = json!(d);
            }
            json!({
                "id": id_text(s, s.ids[0]),
                "references": s.ids[1..]
                    .iter()
                    .map(|a| json!({"id": id_text(s, *a), "source": {"name": "x"}}))
                    .collect::<Vec<_>>(),
                "analysis": analysis,
                "affects": [{"ref": format!("r{i}")}],
            })
        })
        .collect();
    json!({
        "bomFormat": "CycloneDX",
        "specVersion": "1.5",
        "components": components,
        "vulnerabilities": vulns,
    })
}

#[derive(Clone, Debug)]
struct Fnd {
    product: usize,
    id: usize,
    aliases: Vec<usize>,
}

fn fnd() -> impl Strategy<Value = Fnd> {
    (
        0usize..PRODUCTS.len(),
        0usize..IDS.len(),
        prop::collection::vec(0usize..IDS.len(), 0..3),
    )
        .prop_map(|(product, id, aliases)| Fnd {
            product,
            id,
            aliases,
        })
}

fn purl_of_finding(f: &Fnd) -> String {
    purl_of(f.product, false, false)
}

fn vuln(f: &Fnd) -> Finding {
    let purl = purl_of_finding(f);
    let id = IDS[f.id];
    Finding::new(NewFinding {
        rule_id: "vuln.advisory".into(),
        title: format!("{id} in {purl}"),
        description: "d".into(),
        severity: Severity::High,
        file: RelPath::parse("package-lock.json").unwrap(),
        lines: LineRange::whole_file(),
        evidence: purl.clone(),
        fingerprint: FingerprintSource::Package {
            purl: &purl,
            advisory_group: Some(id),
        },
        tags: vec![],
        engines: vec![Engine::Vuln],
        resolution: None,
        details: Details::Vulnerability(VulnerabilityDetails {
            advisory_id: id.into(),
            aliases: f.aliases.iter().map(|a| IDS[*a].to_owned()).collect(),
            purl: purl.clone(),
            installed_version: PRODUCTS[f.product].2.into(),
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

/// A non-vulnerability Finding that names the same purl.
fn package_finding(f: &Fnd) -> Finding {
    let purl = purl_of_finding(f);
    let file = RelPath::parse("package-lock.json").unwrap();
    Finding::new(NewFinding {
        rule_id: "license.not-allowed".into(),
        title: format!("license of {purl}"),
        description: "d".into(),
        severity: Severity::Medium,
        file: file.clone(),
        lines: LineRange::whole_file(),
        evidence: purl.clone(),
        fingerprint: FingerprintSource::Package {
            purl: &purl,
            advisory_group: Some("license.not-allowed"),
        },
        tags: vec!["license".into()],
        engines: vec![Engine::Sbom],
        resolution: None,
        details: Details::Sbom(SbomDetails {
            name: "n".into(),
            version: "1".into(),
            ecosystem: "npm".into(),
            purl: purl.clone(),
            cpe: None,
            relationship: Relationship::Unknown,
            source_file: file,
            licenses: vec![],
        }),
    })
    .unwrap()
}

/// What the property says about one Finding.
#[derive(Clone, Debug, PartialEq, Eq)]
enum Expect {
    Keep,
    Investigate,
    Suppress(String),
}

fn clean(s: &str) -> String {
    let mut out = s
        .chars()
        .filter(|c| !c.is_control())
        .collect::<String>()
        .trim()
        .to_owned();
    cut(&mut out);
    out
}

fn cut(s: &mut String) {
    if s.len() > MAX_REASON {
        let mut end = MAX_REASON;
        while !s.is_char_boundary(end) {
            end -= 1;
        }
        s.truncate(end);
    }
}

/// Property 66: justification, then `: ` and the impact or detail text, else
/// the status text; control characters removed; at most 1024 bytes.
fn expected_reason(s: &Stmt, cyclonedx_doc: bool) -> String {
    let parts: Vec<String> = [&s.justification, &s.detail]
        .into_iter()
        .flatten()
        .map(|t| clean(t))
        .filter(|t| !t.is_empty())
        .collect();
    let mut reason = if parts.is_empty() {
        if cyclonedx_doc {
            cyclonedx_state(s).to_owned()
        } else {
            openvex_status(s).to_owned()
        }
    } else {
        parts.join(": ")
    };
    cut(&mut reason);
    reason
}

fn covers(s: &Stmt, f: &Fnd) -> bool {
    let ids: Vec<&str> = std::iter::once(f.id)
        .chain(f.aliases.iter().copied())
        .map(|i| IDS[i])
        .collect();
    s.ids.iter().any(|i| ids.contains(&IDS[*i]))
        && PRODUCTS[s.product].0 == PRODUCTS[f.product].0
        && PRODUCTS[s.product].1 == PRODUCTS[f.product].1
        && (s.versionless || PRODUCTS[s.product].2 == PRODUCTS[f.product].2)
}

fn expect(stmts: &[Stmt], f: &Fnd, cyclonedx_doc: bool) -> Expect {
    let hits: Vec<&Stmt> = stmts.iter().filter(|s| covers(s, f)).collect();
    if let Some(s) = hits
        .iter()
        .find(|s| matches!(s.status, Status::NotAffected | Status::Fixed))
    {
        return Expect::Suppress(expected_reason(s, cyclonedx_doc));
    }
    if hits.iter().any(|s| s.status == Status::UnderInvestigation) {
        Expect::Investigate
    } else {
        Expect::Keep
    }
}

fn check_apply(
    doc: &VexDocument,
    stmts: &[Stmt],
    findings: &[Fnd],
    other: &Fnd,
    cyclonedx_doc: bool,
) -> Result<(), TestCaseError> {
    let mut input: Vec<Finding> = findings.iter().map(vuln).collect();
    input.push(package_finding(other));
    let mut expected: Vec<Expect> = findings
        .iter()
        .map(|f| expect(stmts, f, cyclonedx_doc))
        .collect();
    expected.push(Expect::Keep);
    let ids_in: Vec<String> = input.iter().map(|f| f.stable_id().to_owned()).collect();

    let (kept, suppressed) = apply_vex(doc, input);

    // Together exactly the input Findings.
    let mut all: Vec<String> = kept
        .iter()
        .map(|f| f.stable_id().to_owned())
        .chain(suppressed.iter().map(|s| s.finding.stable_id().to_owned()))
        .collect();
    let mut want_all = ids_in.clone();
    all.sort();
    want_all.sort();
    prop_assert_eq!(all, want_all);

    let want_kept: Vec<(&String, bool)> = ids_in
        .iter()
        .zip(&expected)
        .filter_map(|(id, e)| match e {
            Expect::Keep => Some((id, false)),
            Expect::Investigate => Some((id, true)),
            Expect::Suppress(_) => None,
        })
        .collect();
    prop_assert_eq!(kept.len(), want_kept.len());
    for (f, (id, tagged)) in kept.iter().zip(&want_kept) {
        prop_assert_eq!(f.stable_id(), id.as_str());
        prop_assert_eq!(f.tags().contains(TAG_VEX_UNDER_INVESTIGATION), *tagged);
    }
    let want_suppressed: Vec<(&String, &String)> = ids_in
        .iter()
        .zip(&expected)
        .filter_map(|(id, e)| match e {
            Expect::Suppress(r) => Some((id, r)),
            _ => None,
        })
        .collect();
    prop_assert_eq!(suppressed.len(), want_suppressed.len());
    for (s, (id, reason)) in suppressed.iter().zip(&want_suppressed) {
        prop_assert_eq!(s.finding.stable_id(), id.as_str());
        prop_assert_eq!(s.suppression.source, SuppressionSource::Vex);
        prop_assert_eq!(&s.suppression.reason, *reason);
        prop_assert!(s.suppression.reason.len() <= MAX_REASON);
        prop_assert!(!s.suppression.reason.chars().any(char::is_control));
    }
    // The non-vulnerability Finding is never changed.
    prop_assert!(kept.iter().any(|f| f.stable_id() == ids_in.last().unwrap()
        && !f.tags().contains(TAG_VEX_UNDER_INVESTIGATION)));
    Ok(())
}

proptest! {
    #![proptest_config(ProptestConfig::with_cases(200))]

    // Feature: bellu-scan, Property 65: VEX suppression
    /// **Validates: Requirements 16.2, 16.4**
    #[test]
    fn prop65_vex_suppression(
        stmts in prop::collection::vec(stmt(), 0..7),
        findings in prop::collection::vec(fnd(), 1..8),
        other in fnd(),
        use_cyclonedx in any::<bool>(),
        bad_at in 0usize..7,
    ) {
        let build = |s: &[Stmt]| if use_cyclonedx { cyclonedx(s) } else { openvex(s) };
        let doc = VexDocument::parse(&build(&stmts).to_string()).unwrap();
        check_apply(&doc, &stmts, &findings, &other, use_cyclonedx)?;

        // Statement order never decides whether a Finding is suppressed.
        let mut reversed = stmts.clone();
        reversed.reverse();
        let doc_rev = VexDocument::parse(&build(&reversed).to_string()).unwrap();
        check_apply(&doc_rev, &reversed, &findings, &other, use_cyclonedx)?;
        let kinds = |s: &[Stmt]| -> Vec<(bool, bool)> {
            findings
                .iter()
                .map(|f| {
                    let e = expect(s, f, use_cyclonedx);
                    (matches!(e, Expect::Suppress(_)), e == Expect::Investigate)
                })
                .collect()
        };
        prop_assert_eq!(kinds(&stmts), kinds(&reversed));

        // Product matching: type, namespace and name equal, version absent or equal.
        for s in &stmts {
            for f in &findings {
                let product = Product::parse(&purl_of(s.product, s.versionless, s.qualifiers)).unwrap();
                let package = Product::parse(&purl_of_finding(f)).unwrap();
                let want = PRODUCTS[s.product].0 == PRODUCTS[f.product].0
                    && PRODUCTS[s.product].1 == PRODUCTS[f.product].1
                    && (s.versionless || PRODUCTS[s.product].2 == PRODUCTS[f.product].2);
                prop_assert_eq!(product.matches(&package), want);
            }
        }

        // An unknown status or state makes the document invalid.
        if !stmts.is_empty() {
            let mut v = build(&stmts);
            let at = bad_at % stmts.len();
            if use_cyclonedx {
                v["vulnerabilities"][at]["analysis"]["state"] = json!("bogus");
            } else {
                v["statements"][at]["status"] = json!("bogus");
            }
            let err = VexDocument::parse(&v.to_string()).unwrap_err();
            prop_assert!(err.contains("bogus"), "{}", err);
        }
    }

    // Feature: bellu-scan, Property 66: VEX justification
    /// **Validates: Requirements 16.3**
    #[test]
    fn prop66_vex_justification(
        mut stmts in prop::collection::vec(stmt(), 1..6),
        use_cyclonedx in any::<bool>(),
    ) {
        // All statements cover the same Finding; the first suppressing one
        // in document order gives the reason.
        for s in &mut stmts {
            s.ids = vec![0];
            s.product = 0;
            s.versionless = true;
        }
        let f = Fnd { product: 0, id: 0, aliases: vec![] };
        let doc = if use_cyclonedx { cyclonedx(&stmts) } else { openvex(&stmts) };
        let doc = VexDocument::parse(&doc.to_string()).unwrap();
        let (kept, suppressed) = apply_vex(&doc, vec![vuln(&f)]);
        let first = stmts
            .iter()
            .find(|s| matches!(s.status, Status::NotAffected | Status::Fixed));
        match first {
            None => {
                prop_assert!(suppressed.is_empty());
                prop_assert_eq!(kept.len(), 1);
            }
            Some(s) => {
                prop_assert!(kept.is_empty());
                prop_assert_eq!(suppressed.len(), 1);
                let reason = &suppressed[0].suppression.reason;
                prop_assert_eq!(reason, &expected_reason(s, use_cyclonedx));
                prop_assert!(reason.len() <= MAX_REASON);
                prop_assert!(!reason.chars().any(char::is_control));
                // Justification, then `: ` and the impact statement or detail.
                if let (Some(j), Some(d)) = (&s.justification, &s.detail) {
                    let (j, d) = (clean(j), clean(d));
                    if !j.is_empty() && !d.is_empty() && j.len() + 2 + d.len() <= MAX_REASON {
                        prop_assert_eq!(reason, &format!("{j}: {d}"));
                    }
                }
            }
        }
    }
}
