use super::prefill::{crc32, stored_zip};
use super::*;

fn labels() -> Vec<Label> {
    parse_expected(
        r#"{"labels":[
          {"class":"a","file":"x.py","line":3},
          {"class":"b","file":"y.tf","line":6,"alt_lines":[11]},
          {"class":"p","name":"left-pad","version":"1.3.0"}]}"#,
        "proj",
    )
    .unwrap()
}

#[test]
fn labels_are_project_prefixed_and_accept_alt_lines() {
    let l = labels();
    assert_eq!(l[0].accepts, vec![Key::loc("proj/x.py", 3)]);
    assert_eq!(
        l[1].accepts,
        vec![Key::loc("proj/y.tf", 6), Key::loc("proj/y.tf", 11)]
    );
    assert_eq!(l[2].accepts, vec![Key::pkg("left-pad", "1.3.0")]);
}

#[test]
fn malformed_label_is_rejected() {
    let e = parse_expected(r#"{"labels":[{"class":"a","file":"x"}]}"#, "p").unwrap_err();
    assert!(e.contains("file+line"));
}

#[test]
fn score_counts_recall_and_precision_on_distinct_keys() {
    let found: BTreeSet<Key> = [
        Key::loc("proj/x.py", 3),
        Key::loc("proj/y.tf", 11),
        Key::loc("proj/y.tf", 99),
    ]
    .into();
    let s = score(&labels(), &found);
    assert_eq!((s.matched, s.labels), (2, 3));
    assert_eq!((s.true_found, s.found), (2, 3));
    assert_eq!(s.recall, 0.6667);
    assert_eq!(s.precision, 0.6667);
    assert_eq!(s.extra, vec![Key::loc("proj/y.tf", 99)]);
}

#[test]
fn empty_denominators_score_one() {
    let s = score(&[], &BTreeSet::new());
    assert_eq!((s.recall, s.precision), (1.0, 1.0));
}

#[test]
fn only_in_lists_labels_found_by_one_side() {
    let l = labels();
    let a = score(&l, &[Key::loc("proj/x.py", 3)].into());
    let b = score(&l, &[Key::pkg("left-pad", "1.3.0")].into());
    assert_eq!(only_in(&l, &a, &b)[0].class, "a");
    assert_eq!(only_in(&l, &b, &a)[0].class, "p");
}

#[test]
fn check_fails_below_threshold_beyond_tolerance() {
    let s = Score {
        recall: 0.92,
        precision: 1.0,
        ..Score::default()
    };
    let t = Threshold {
        min_recall: 0.93,
        min_precision: 1.0,
    };
    assert!(check_threshold("e", &s, &t, 2.0).is_empty());
    let msgs = check_threshold("e", &s, &t, 0.0);
    assert_eq!(msgs.len(), 1);
    assert!(msgs[0].contains("recall"));
}

#[test]
fn parses_ours_gitleaks_syft_trivy_semgrep() {
    let ours =
        r#"{"findings":[{"file":"a.py","start_line":2}],"packages":[{"name":"n","version":"1"}]}"#;
    assert_eq!(
        parse_ours(ours, "secrets").unwrap(),
        [Key::loc("a.py", 2)].into()
    );
    assert_eq!(
        parse_ours(ours, "sbom").unwrap(),
        [Key::pkg("n", "1")].into()
    );
    let gl = r#"[{"File":"./a.py","StartLine":4}]"#;
    assert_eq!(parse_gitleaks(gl).unwrap(), [Key::loc("a.py", 4)].into());
    let sy = r#"{"artifacts":[{"name":"n","version":"1"},{"name":"nov"}]}"#;
    assert_eq!(parse_syft(sy).unwrap(), [Key::pkg("n", "1")].into());
    let tr = r#"{"Results":[{"Target":"Dockerfile","Misconfigurations":[
      {"CauseMetadata":{"StartLine":5}},{"CauseMetadata":{}}]}]}"#;
    let (k, u) = parse_trivy_config(tr).unwrap();
    assert_eq!((k, u), ([Key::loc("Dockerfile", 5)].into(), 1));
    let sg = r#"{"results":[{"path":"a.js","start":{"line":7}}]}"#;
    assert_eq!(parse_semgrep(sg).unwrap(), [Key::loc("a.js", 7)].into());
}

#[test]
fn invalid_json_is_an_error() {
    assert!(parse_gitleaks("not json").is_err());
}
#[test]
fn vuln_keys_match_on_overlapping_ids_and_ignore_a_leading_v() {
    let label = parse_expected(
        r#"{"labels":[{"class":"vuln","name":"golang.org/x/text","version":"v0.3.7","ids":["GHSA-1","CVE-1"]}]}"#,
        "p",
    )
    .unwrap();
    let cve_only = Key::vuln("golang.org/x/text", "0.3.7", &["CVE-1"]);
    let other = Key::vuln("golang.org/x/text", "0.3.7", &["CVE-2"]);
    let s = score(&label, &[cve_only, other.clone()].into());
    assert_eq!((s.matched, s.true_found, s.found), (1, 1, 2));
    assert_eq!(s.extra, vec![other]);
}
#[test]
fn parses_vuln_reports_of_ours_grype_and_osv_scanner() {
    let ours = r#"{"findings":[{"details":{"advisory_id":"GHSA-1","aliases":["CVE-1"],
      "purl":"pkg:golang/golang.org/x/text@v0.3.7","installed_version":"v0.3.7"}},
      {"details":{"advisory_id":"X","purl":"pkg:npm/%40s/n@1","installed_version":"1","aliases":[]}}]}"#;
    let k = parse_ours(ours, "vuln").unwrap();
    assert!(k.contains(&Key::vuln(
        "golang.org/x/text",
        "v0.3.7",
        &["CVE-1", "GHSA-1"]
    )));
    assert!(k.contains(&Key::vuln("@s/n", "1", &["X"])));
    let grype = r#"{"matches":[{"vulnerability":{"id":"GHSA-1"},
      "relatedVulnerabilities":[{"id":"CVE-1"}],"artifact":{"name":"n","version":"1"}}]}"#;
    assert_eq!(
        parse_grype(grype).unwrap(),
        [Key::vuln("n", "1", &["CVE-1", "GHSA-1"])].into()
    );
    let osv = r#"{"results":[{"packages":[{"package":{"name":"n","version":"1"},
      "vulnerabilities":[{"id":"GHSA-1","aliases":["CVE-1"]},{"id":"CVE-1","aliases":["GHSA-1"]}],
      "groups":[{"ids":["GHSA-1","CVE-1"]}]}]}]}"#;
    assert_eq!(
        parse_osv_scanner(osv).unwrap(),
        [Key::vuln("n", "1", &["CVE-1", "GHSA-1"])].into()
    );
}
#[test]
fn single_tool_lists_only_findings_no_other_tool_matches() {
    let by_tool = vec![
        (
            "a".to_owned(),
            [
                Key::vuln("n", "1", &["GHSA-1"]),
                Key::vuln("n", "1", &["GHSA-2"]),
            ]
            .into(),
        ),
        (
            "b".to_owned(),
            [Key::vuln("n", "1", &["GHSA-1", "CVE-1"])].into(),
        ),
    ];
    let one = single_tool(&by_tool);
    assert_eq!(one.len(), 1);
    assert_eq!(one[0].0, "a");
    assert_eq!(one[0].1.to_string(), "n@1 GHSA-2");
}
#[test]
fn agreement_is_common_over_union_and_normalization_removes_spelling_noise() {
    let a: BTreeSet<Key> = [Key::pkg("Flask", "2.3.2"), Key::pkg("x", "1")].into();
    let b: BTreeSet<Key> = [Key::pkg("flask", "2.3.2"), Key::pkg("y", "1")].into();
    let exact = agreement(&a, &b);
    assert_eq!((exact.common, exact.percent), (0, 0.0));
    let na = a.iter().map(normalize_pkg).collect();
    let nb = b.iter().map(normalize_pkg).collect();
    let norm = agreement(&na, &nb);
    assert_eq!((norm.common, norm.percent), (1, 33.3));
    assert_eq!(norm.only_a, vec!["x@1"]);
    assert_eq!(agreement(&BTreeSet::new(), &BTreeSet::new()).percent, 100.0);
}
#[test]
fn parses_trivy_packages() {
    let t = r#"{"Results":[{"Packages":[{"Name":"n","Version":"1"},{"Name":"nov"}]}]}"#;
    assert_eq!(
        parse_trivy_packages(t).unwrap(),
        [Key::pkg("n", "1")].into()
    );
}
#[test]
fn stored_zip_has_the_checksum_and_directory_of_its_entries() {
    assert_eq!(crc32(b"123456789"), 0xCBF4_3926);
    let z = stored_zip(&[
        ("a.json".into(), b"{}".to_vec()),
        ("b.json".into(), b"[]".to_vec()),
    ]);
    assert_eq!(&z[..4], b"PK\x03\x04");
    let end = z.len() - 22;
    assert_eq!(&z[end..end + 4], b"PK\x05\x06");
    assert_eq!(u16::from_le_bytes([z[end + 10], z[end + 11]]), 2);
}
#[test]
fn the_vuln_corpus_labels_and_advisories_agree() {
    let root = std::path::Path::new(env!("CARGO_MANIFEST_DIR")).join("../../bench");
    let entries = prefill::load_entries(&root.join("advisories")).unwrap();
    for project in ["basic", "patched"] {
        let text =
            std::fs::read_to_string(root.join(format!("fixtures/vuln/{project}/expected.json")))
                .unwrap();
        for l in parse_expected(&text, project).unwrap() {
            let Key::Vuln { name, version, ids } = &l.accepts[0] else {
                panic!("not a vuln label: {}", l.describe());
            };
            let has = entries.iter().any(|(purl, adv)| {
                purl.contains(name.as_str())
                    && purl.ends_with(&format!("@{version}"))
                    && adv
                        .iter()
                        .any(|a| ids.iter().any(|i| a["id"].as_str() == Some(i)))
            });
            assert!(has, "no advisory for {}", l.describe());
        }
    }
}
