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
