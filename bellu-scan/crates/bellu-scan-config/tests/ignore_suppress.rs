//! Ignore_File parse/print, vulnerability expiry and Inline_Suppressions
//! (Requirement 5.5–5.12). Edge-case fixtures from the reference check in
//! `~/scanner-ref/notes/config.md` (task 3.2).

use std::collections::BTreeMap;
use std::path::Path;

use bellu_scan_config::*;
use bellu_scan_finding::{
    AdvisorySource, CodeDetails, Details, Engine, Finding, FingerprintSource, LineRange,
    NewFinding, RelPath, Severity, SuppressionSource, VulnerabilityDetails,
};

const P: &str = "/repo/.bellu-scan-ignore";

fn parse(text: &str) -> Result<Vec<IgnoreEntry>, IgnoreFileError> {
    parse_ignore_entries(text, Path::new(P))
}

fn err(text: &str) -> IgnoreFileError {
    parse(text).expect_err("expected an ignore file error")
}

fn date(s: &str) -> IgnoreDate {
    IgnoreDate::parse(s).unwrap()
}

const SID: &str = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef";

// ---------------------------------------------------------------- parsing

#[test]
fn design_grammar_parses() {
    let text = format!(
        "# comment\n\npath:vendor/**\n*.min.js\nid:{SID}\nvuln:CVE-2024-1 expires=2026-03-01 reason=no fix yet\nvuln:GHSA-abcd reason=not reachable\n"
    );
    let e = parse(&text).unwrap();
    assert_eq!(e.len(), 5);
    assert!(matches!(&e[0], IgnoreEntry::Path(g) if g.as_str() == "vendor/**"));
    assert!(matches!(&e[1], IgnoreEntry::Path(g) if g.as_str() == "*.min.js"));
    assert!(matches!(&e[2], IgnoreEntry::StableId(s) if s.as_str() == SID));
    let IgnoreEntry::Vuln(v) = &e[3] else {
        panic!()
    };
    assert_eq!(
        (v.id(), v.expires(), v.reason()),
        ("CVE-2024-1", Some(date("2026-03-01")), "no fix yet")
    );
    let IgnoreEntry::Vuln(v) = &e[4] else {
        panic!()
    };
    assert_eq!((v.expires(), v.reason()), (None, "not reachable"));
}

#[test]
fn crlf_trailing_spaces_bom_and_hash_in_reason() {
    let text = "\u{feff}# c\r\npath:a/*.rs   \r\n  vuln:CVE-1 reason=see #123 = tracked  \r\n\r\n";
    let e = parse(text).unwrap();
    assert!(matches!(&e[0], IgnoreEntry::Path(g) if g.as_str() == "a/*.rs"));
    let IgnoreEntry::Vuln(v) = &e[1] else {
        panic!()
    };
    assert_eq!(v.reason(), "see #123 = tracked");
}

#[test]
fn missing_reason_and_bad_dates_point_at_the_line() {
    let cases = [
        ("# x\nvuln:CVE-1\n", 2, IgnoreErrorKind::MissingReason),
        (
            "vuln:CVE-1 expires=2026-01-01\n",
            1,
            IgnoreErrorKind::MissingReason,
        ),
        (
            "\n\nvuln:CVE-1 reason=   \n",
            3,
            IgnoreErrorKind::MissingReason,
        ),
        (
            "vuln:CVE-1 expires=2026-02-30 reason=x",
            1,
            IgnoreErrorKind::InvalidDate,
        ),
        (
            "a\r\nvuln:CVE-1 expires=01/02/2026 reason=x\r\n",
            2,
            IgnoreErrorKind::InvalidDate,
        ),
        (
            "vuln:CVE-1 expires= reason=x",
            1,
            IgnoreErrorKind::InvalidDate,
        ),
        (
            "vuln:CVE-1 exp:2026-01-01 reason=x",
            1,
            IgnoreErrorKind::InvalidEntry,
        ),
        (
            "vuln:CVE-1 reason=x\nvuln: reason=x",
            2,
            IgnoreErrorKind::InvalidEntry,
        ),
        (
            "vuln:CVE-1 expires=2026-01-01 expires=2026-01-02 reason=x",
            1,
            IgnoreErrorKind::InvalidEntry,
        ),
        ("id:ABC", 1, IgnoreErrorKind::InvalidStableId),
        ("id:0123", 1, IgnoreErrorKind::InvalidStableId),
        ("ok/**\npath:a/[b\n", 2, IgnoreErrorKind::InvalidGlob),
        ("!keep.txt", 1, IgnoreErrorKind::InvalidGlob),
        ("path:", 1, IgnoreErrorKind::InvalidGlob),
        ("path:/", 1, IgnoreErrorKind::InvalidGlob),
        ("vulns:CVE-1 reason=x", 1, IgnoreErrorKind::InvalidEntry),
    ];
    for (text, line, kind) in cases {
        let e = err(text);
        assert_eq!((e.line, e.kind), (Some(line), kind), "{text:?}: {e}");
        assert_eq!(e.path, Path::new(P));
        assert!(e.to_string().starts_with(&format!("{P}:{line}: ")), "{e}");
    }
}

#[test]
fn windows_separators_in_globs_are_rejected_but_escapes_work() {
    let e = err("src\\gen\\*.rs");
    assert_eq!(e.kind, IgnoreErrorKind::InvalidGlob);
    assert!(e.message.contains("use `/`"), "{}", e.message);
    let ok = IgnoreFile::parse("path:docs/a\\*b.md\n", Path::new(P)).unwrap();
    assert!(ok.matches_path("docs/a*b.md"));
    assert!(!ok.matches_path("docs/axb.md"));
}

#[test]
fn print_then_parse_round_trips_and_normalizes_bare_globs() {
    let text = format!(
        "*.log\npath:  /root.txt \npath:#hash dir/\npath:id:x\nid:{SID}\nvuln:GHSA-x reason=a=b # c\nvuln:CVE-1 expires=2025-12-31 reason=r\n*.log\n"
    );
    let entries = parse(&text).unwrap();
    let printed = print_ignore_entries(&entries);
    assert!(
        printed.starts_with("path:*.log\npath:/root.txt\npath:#hash dir/\npath:id:x\n"),
        "{printed}"
    );
    assert_eq!(parse(&printed).unwrap(), entries);
    assert_eq!(entries.len(), 8, "duplicates kept");
    assert_eq!(print_ignore_entries(&parse(&printed).unwrap()), printed);
}

#[test]
fn constructors_reject_values_that_cannot_round_trip() {
    assert!(VulnIgnore::new("CVE 1", None, "r").is_err());
    assert!(VulnIgnore::new("a=b", None, "r").is_err());
    assert!(VulnIgnore::new("CVE-1", None, "a\nb").is_err());
    assert_eq!(
        VulnIgnore::new("CVE-1", None, " ").unwrap_err().kind,
        IgnoreErrorKind::MissingReason
    );
    assert_eq!(
        VulnIgnore::new("CVE-1", None, "  r ").unwrap().reason(),
        "r"
    );
    assert!(PathGlob::new("a\nb").is_err());
    assert!(StableIdEntry::new(SID.to_uppercase()).is_err());
}

#[test]
fn load_from_target_root() {
    let dir = std::env::temp_dir().join(format!("bellu-scan-ignore-test-{}", std::process::id()));
    std::fs::create_dir_all(&dir).unwrap();
    assert_eq!(load_ignore_file(&dir).unwrap(), None);
    std::fs::write(
        dir.join(IGNORE_FILE_NAME),
        "vuln:CVE-1 reason=x\nvuln:CVE-2\n",
    )
    .unwrap();
    let e = load_ignore_file(&dir).unwrap_err();
    assert_eq!(
        (e.line, e.path.clone()),
        (Some(2), dir.join(IGNORE_FILE_NAME))
    );
    std::fs::write(dir.join(IGNORE_FILE_NAME), "vendor/\n").unwrap();
    assert_eq!(load_ignore_file(&dir).unwrap().unwrap().entries().len(), 1);
    std::fs::remove_dir_all(&dir).unwrap();
}

// ---------------------------------------------------------------- path matching

#[test]
fn path_globs_use_the_walker_dialect() {
    let ig = IgnoreFile::parse(
        "*.min.js\n/top.txt\nfixtures/\nsrc/*.rs\nvendor\n",
        Path::new(P),
    )
    .unwrap();
    assert!(ig.matches_path("a/b/x.min.js"));
    assert!(ig.matches_path("top.txt"));
    assert!(!ig.matches_path("a/top.txt"));
    assert!(ig.matches_path("t/fixtures/a.json"));
    assert!(ig.matches_path("src/a.rs"));
    assert!(!ig.matches_path("src/x/a.rs"));
    assert!(
        ig.matches_path("lib/vendor/x/y.js"),
        "directory match covers files below, as the walker prunes it"
    );
    assert!(!ig.matches_path("vendored.js"));
}

// ---------------------------------------------------------------- inline comments

#[test]
fn inline_comment_syntaxes() {
    let text = [
        "x = 1 // bellu-scan:ignore js.eval trusted input",
        "y = 2  # bellu-scan:ignore py.exec",
        "SELECT 1; -- bellu-scan:ignore sql.raw ok",
        "int a; /* bellu-scan:ignore c.unsafe legacy */ int b;",
        "<!-- bellu-scan:ignore html.xss-->",
        "key = v ; bellu-scan:ignore ini.weak",
        "/// bellu-scan:ignore rs.doc",
        "// bellu-scan:ignore a.one first // bellu-scan:ignore a.two second",
        "s = \"bellu-scan:ignore not.comment\"",
        "// bellu-scan:ignored nope",
        "// bellu-scan:ignore",
        "// bellu-scan:ignore last.line at eof",
    ]
    .join("\r\n");
    let m = scan_inline_suppressions(&text);
    let at = |l: u32| -> Vec<(String, String)> {
        m.get(&l)
            .map(|v| {
                v.iter()
                    .map(|s| (s.rule_id.clone(), s.reason.clone()))
                    .collect()
            })
            .unwrap_or_default()
    };
    let one = |r: &str, why: &str| vec![(r.to_owned(), why.to_owned())];
    assert_eq!(at(1), one("js.eval", "trusted input"));
    assert_eq!(at(2), one("py.exec", ""));
    assert_eq!(at(3), one("sql.raw", "ok"));
    assert_eq!(at(4), one("c.unsafe", "legacy"));
    assert_eq!(at(5), one("html.xss", ""));
    assert_eq!(at(6), one("ini.weak", ""));
    assert_eq!(at(7), one("rs.doc", ""));
    assert_eq!(
        at(8),
        [one("a.one", "first"), one("a.two", "second")].concat()
    );
    assert!(at(9).is_empty() && at(10).is_empty() && at(11).is_empty());
    assert_eq!(at(12), one("last.line", "at eof"));
    assert_eq!(m.len(), 9);
}

// ---------------------------------------------------------------- apply_suppressions

fn code(rule: &str, file: &str, line: u32, snippet: &str) -> Finding {
    Finding::new(NewFinding {
        rule_id: rule.into(),
        title: "t".into(),
        description: "d".into(),
        severity: Severity::High,
        file: RelPath::parse(file).unwrap(),
        lines: LineRange::line(line).unwrap(),
        evidence: snippet.into(),
        fingerprint: FingerprintSource::Snippet(snippet),
        tags: vec![],
        engines: vec![Engine::Code],
        resolution: None,
        details: Details::Code(CodeDetails {
            language: "js".into(),
            cwe: "CWE-95".into(),
            trace: vec![],
            context: None,
            fix: None,
        }),
    })
    .unwrap()
}

fn vuln(advisory: &str, aliases: &[&str]) -> Finding {
    let purl = "pkg:npm/lodash@4.17.20";
    Finding::new(NewFinding {
        rule_id: advisory.into(),
        title: "t".into(),
        description: "d".into(),
        severity: Severity::High,
        file: RelPath::parse("package-lock.json").unwrap(),
        lines: LineRange::whole_file(),
        evidence: String::new(),
        fingerprint: FingerprintSource::Package {
            purl,
            advisory_group: Some(advisory),
        },
        tags: vec![],
        engines: vec![Engine::Vuln],
        resolution: None,
        details: Details::Vulnerability(VulnerabilityDetails {
            advisory_id: advisory.into(),
            aliases: aliases.iter().map(|s| (*s).to_owned()).collect(),
            purl: purl.into(),
            installed_version: "4.17.20".into(),
            fixed_version: "4.17.21".into(),
            cvss: None,
            cvss_vector: None,
            kev: None,
            epss: None,
            source: AdvisorySource::Osv,
            ignore_expired: None,
            reachable: None,
        }),
    })
    .unwrap()
}

fn index(file: &str, text: &str) -> InlineIndex {
    BTreeMap::from([(file.to_owned(), scan_inline_suppressions(text))])
}

#[test]
fn inline_suppresses_same_and_next_line_with_exact_rule_id() {
    let text = "a\n// bellu-scan:ignore a.b reviewed\nb\nc\n";
    let inline = index("app.js", text);
    let today = date("2026-01-01");
    let findings = vec![
        code("a.b", "app.js", 2, "s1"),  // same line
        code("a.b", "app.js", 3, "s2"),  // next line
        code("a.b", "app.js", 4, "s3"),  // two lines below: kept
        code("a.b", "app.js", 1, "s4"),  // line above: kept
        code("a.bc", "app.js", 3, "s5"), // prefix collision: kept
        code("a", "app.js", 3, "s6"),    // prefix of the id: kept
        code("a.b", "other.js", 3, "s7"),
    ];
    let out = apply_suppressions(findings, None, &inline, today);
    let lines: Vec<u32> = out
        .suppressed
        .iter()
        .map(|s| s.finding.start_line())
        .collect();
    assert_eq!(lines, [2, 3]);
    for s in &out.suppressed {
        assert_eq!(s.suppression.source, SuppressionSource::Inline);
        assert_eq!(s.suppression.reason, "reviewed");
    }
    assert_eq!(out.kept.len(), 5);
}

#[test]
fn unmatched_suppressions_produce_nothing() {
    let inline = index("app.js", "// bellu-scan:ignore nothing.here\n");
    let ig = IgnoreFile::parse(
        &format!("nomatch/**\nid:{SID}\nvuln:CVE-9 reason=x\n"),
        Path::new(P),
    )
    .unwrap();
    let f = code("r", "app.js", 1, "x");
    let out = apply_suppressions(vec![f.clone()], Some(&ig), &inline, date("2026-01-01"));
    assert_eq!(out.kept, vec![f]);
    assert!(out.suppressed.is_empty());
}

#[test]
fn ignore_file_paths_and_stable_ids() {
    let a = code("r", "vendor/x.js", 1, "a");
    let b = code("r", "src/y.js", 1, "b");
    let c = code("r", "src/z.js", 1, "c");
    let text = format!("vendor/\nid:{}\nid:{}\n", b.stable_id(), b.stable_id());
    let ig = IgnoreFile::parse(&text, Path::new(P)).unwrap();
    let out = apply_suppressions(
        vec![a, b, c.clone()],
        Some(&ig),
        &InlineIndex::new(),
        date("2026-01-01"),
    );
    assert_eq!(out.kept, vec![c]);
    assert_eq!(
        out.suppressed.len(),
        2,
        "duplicate id entry suppresses once"
    );
    for s in &out.suppressed {
        assert_eq!(
            (s.suppression.source, s.suppression.reason.as_str()),
            (SuppressionSource::IgnoreFile, "")
        );
    }
}

#[test]
fn inline_wins_over_ignore_file() {
    let f = code("r", "vendor/x.js", 2, "a");
    let ig = IgnoreFile::parse("vendor/\n", Path::new(P)).unwrap();
    let out = apply_suppressions(
        vec![f],
        Some(&ig),
        &index("vendor/x.js", "# bellu-scan:ignore r why\n"),
        date("2026-01-01"),
    );
    assert_eq!(
        out.suppressed[0].suppression.source,
        SuppressionSource::Inline
    );
}

#[test]
fn vuln_expiry_boundaries() {
    let ig = IgnoreFile::parse(
        "vuln:CVE-2021-23337 expires=2026-01-15 reason=waiting on upstream\n",
        Path::new(P),
    )
    .unwrap();
    let run = |today: &str| {
        apply_suppressions(
            vec![vuln("GHSA-35jh-r3h4-6jhm", &["CVE-2021-23337"])],
            Some(&ig),
            &InlineIndex::new(),
            date(today),
        )
    };

    for today in ["2025-06-01", "2026-01-14", "2026-01-15"] {
        let out = run(today);
        assert_eq!(
            out.suppressed.len(),
            1,
            "{today}: active through the expiry date itself"
        );
        assert_eq!(out.suppressed[0].suppression.reason, "waiting on upstream");
        assert_eq!(
            out.suppressed[0].suppression.source,
            SuppressionSource::IgnoreFile
        );
    }
    let out = run("2026-01-16");
    assert!(out.suppressed.is_empty());
    let f = &out.kept[0];
    assert!(f.tags().contains(TAG_IGNORE_EXPIRED));
    let Details::Vulnerability(d) = f.details() else {
        panic!()
    };
    assert_eq!(d.ignore_expired, Some(true));
    let fresh = vuln("GHSA-35jh-r3h4-6jhm", &["CVE-2021-23337"]);
    assert_eq!(
        f.stable_id(),
        fresh.stable_id(),
        "tagging keeps the Stable_ID"
    );
}

#[test]
fn vuln_without_expiry_never_expires_and_matches_any_alias() {
    let ig = IgnoreFile::parse(
        "vuln:ghsa-35JH-r3h4-6jhm reason=not reachable\n",
        Path::new(P),
    )
    .unwrap();
    let out = apply_suppressions(
        vec![vuln("GHSA-35jh-r3h4-6jhm", &[])],
        Some(&ig),
        &InlineIndex::new(),
        date("9999-12-31"),
    );
    assert_eq!(out.suppressed.len(), 1);
    let ig = IgnoreFile::parse("vuln:CVE-2021-23337 reason=r\n", Path::new(P)).unwrap();
    let out = apply_suppressions(
        vec![vuln("GHSA-x", &["CVE-2021-23337"])],
        Some(&ig),
        &InlineIndex::new(),
        date("2030-01-01"),
    );
    assert_eq!(out.suppressed.len(), 1, "alias match");
    let out = apply_suppressions(
        vec![code("CVE-2021-23337", "a.js", 1, "x")],
        Some(&ig),
        &InlineIndex::new(),
        date("2030-01-01"),
    );
    assert_eq!(
        out.kept.len(),
        1,
        "vuln: entries apply only to vulnerability findings"
    );
}

#[test]
fn duplicate_vuln_entries_any_active_one_suppresses() {
    let text =
        "vuln:CVE-1 expires=2020-01-01 reason=old\nvuln:CVE-1 expires=2030-01-01 reason=renewed\n";
    let ig = IgnoreFile::parse(text, Path::new(P)).unwrap();
    let out = apply_suppressions(
        vec![vuln("CVE-1", &[])],
        Some(&ig),
        &InlineIndex::new(),
        date("2026-01-01"),
    );
    assert_eq!(out.suppressed[0].suppression.reason, "renewed");
}
