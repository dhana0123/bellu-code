//! Engine tests: fixtures under `testdata/secrets/` and small custom rules
//! for the filter edge cases listed in the Study_Note `secrets.md`.
use std::collections::BTreeSet;
use std::fs;
use std::path::{Path, PathBuf};
use std::sync::Arc;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::time::Duration;

use bellu_scan_config::Settings;
use bellu_scan_core::{
    ArtifactStore, Budget, BufferSink, Engine, NetPolicy, RawFinding, ScanContext,
};
use bellu_scan_finding::{Details, RelPath};
use bellu_scan_rules::{LoadOptions, RulePack};
use bellu_scan_secrets::{
    SecretsEngine, WARN_DATA_CLASSIFICATION_TRUNCATED, WARN_PRIVATE_KEY_UNTERMINATED,
    WARN_REGEX_TIMEOUT,
};
use bellu_scan_walker::{FileInput, FileMeta};

fn testdata(name: &str) -> PathBuf {
    Path::new(env!("CARGO_MANIFEST_DIR"))
        .join("../../testdata/secrets")
        .join(name)
}

fn context(pack: RulePack, budget: Option<Duration>) -> ScanContext {
    let mut settings = Settings::defaults(None);
    if let Some(b) = budget {
        settings.limits.regex_budget = b;
    }
    let selected: BTreeSet<String> = pack.rules().iter().map(|r| r.meta.id.clone()).collect();
    ScanContext {
        walk: Default::default(),
        progress: None,
        settings: Arc::new(settings),
        rules: Arc::new(pack),
        selected_rules: Arc::new(selected),
        cache: None,
        artifacts: Arc::new(ArtifactStore::default()),
        net: NetPolicy {
            offline: true,
            proxy_unix: None,
        },
        target_root: PathBuf::from("."),
    }
}

fn file(path: &str, text: &str) -> FileInput {
    FileInput {
        meta: FileMeta {
            path: RelPath::parse(path).unwrap(),
            size: text.len() as u64,
            binary: false,
            minified: false,
            vendored: false,
            generated: false,
        },
        abs_path: PathBuf::from(path),
        content: Arc::from(text.as_bytes()),
    }
}

fn scan(ctx: &ScanContext, f: &FileInput) -> BufferSink {
    let engine = SecretsEngine::new();
    engine.prepare(ctx).unwrap();
    let mut sink = BufferSink::default();
    engine
        .scan_file(ctx, f, &Budget::new(Duration::from_secs(60)), &mut sink)
        .unwrap();
    sink
}

fn builtin_scan(name: &str) -> (BufferSink, String) {
    let text = fs::read_to_string(testdata(name)).unwrap();
    let ctx = context(RulePack::builtin().unwrap(), None);
    (scan(&ctx, &file(name, &text)), text)
}

struct TempRules(PathBuf);

impl TempRules {
    fn new(rules: &[(&str, String)]) -> TempRules {
        static N: AtomicUsize = AtomicUsize::new(0);
        let dir = std::env::temp_dir().join(format!(
            "bellu-scan-secrets-test-{}-{}",
            std::process::id(),
            N.fetch_add(1, Ordering::Relaxed)
        ));
        fs::create_dir_all(&dir).unwrap();
        for (name, text) in rules {
            fs::write(dir.join(name), text).unwrap();
        }
        TempRules(dir)
    }

    fn pack(&self) -> RulePack {
        RulePack::load(&LoadOptions {
            skip_builtin: true,
            user_dir: Some(self.0.clone()),
            ..LoadOptions::default()
        })
        .unwrap_or_else(|e| panic!("{e}"))
    }
}

impl Drop for TempRules {
    fn drop(&mut self) {
        let _ = fs::remove_dir_all(&self.0);
    }
}

fn rule(extra: &str, regex: &str, keywords: &str) -> String {
    format!(
        "id: secrets.t.tok\ntitle: Test token\nseverity: high\nauthor: t\nsource: bellu-code-team\n\
         keywords: [{keywords}]\nregex: '{regex}'\nsecret_group: 1\n{extra}\
         examples:\n  positive: ['tk_abcdefghijkl']\n  negative: ['nothing']\n"
    )
}

fn custom(extra: &str) -> (TempRules, ScanContext) {
    let t = TempRules::new(&[("t.yml", rule(extra, r"(tk_[A-Za-z0-9\u00f1]{8,16})", "tk_"))]);
    let ctx = context(t.pack(), None);
    (t, ctx)
}

fn count(sink: &BufferSink) -> usize {
    sink.findings.len()
}

#[test]
fn provider_rule_wins_over_generic_on_the_same_value() {
    let (sink, _) = builtin_scan("overlap.env");
    let ids: Vec<&str> = sink.findings.iter().map(|f| f.finding.rule_id()).collect();
    assert!(ids.contains(&"secrets.github.pat-classic"), "{ids:?}");
    assert!(
        !ids.contains(&"secrets.generic.api-key") || ids.len() == 2,
        "{ids:?}"
    );
    // The first value yields one finding; the second line a generic one.
    let on_line_2: Vec<_> = sink
        .findings
        .iter()
        .filter(|f| f.finding.start_line() == 2)
        .collect();
    assert_eq!(on_line_2.len(), 1);
    assert_eq!(on_line_2[0].finding.rule_id(), "secrets.github.pat-classic");
    let generic: Vec<_> = sink
        .findings
        .iter()
        .filter(|f| f.finding.start_line() == 4)
        .collect();
    assert_eq!(generic.len(), 1);
    assert_eq!(generic[0].finding.rule_id(), "secrets.generic.api-key");
}

#[test]
fn findings_hold_no_raw_secret_and_ids_ignore_the_line() {
    let (sink, text) = builtin_scan("overlap.env");
    let secret = text
        .lines()
        .nth(1)
        .and_then(|l| l.split('"').nth(1))
        .unwrap()
        .to_owned();
    let f = &sink.findings[0].finding;
    let json = serde_json::to_string(f).unwrap();
    assert!(!json.contains(&secret), "{json}");
    match f.details() {
        Details::Secret(d) => assert_eq!(d.redacted, format!("{}****", &secret[..4])),
        other => panic!("{other:?}"),
    }
    // Same value on another line and in a longer file: same Stable_ID.
    let ctx = context(RulePack::builtin().unwrap(), None);
    let moved = scan(
        &ctx,
        &file("overlap.env", &format!("\n\n\nX=\"{secret}\"\n")),
    );
    assert_eq!(moved.findings.len(), 1);
    assert_eq!(moved.findings[0].finding.stable_id(), f.stable_id());
    assert_eq!(moved.findings[0].finding.start_line(), 4);
}

#[test]
fn private_key_blocks_report_one_finding_per_block_with_spans() {
    let (sink, text) = builtin_scan("private-keys.md");
    let keys: Vec<&RawFinding> = sink
        .findings
        .iter()
        .filter(|f| f.finding.rule_id() == "secrets.generic.private-key")
        .collect();
    let lines: Vec<&str> = text.lines().collect();
    let line_of = |needle: &str| lines.iter().position(|l| l.contains(needle)).unwrap() as u32 + 1;
    assert_eq!(
        keys.len(),
        2,
        "{:?}",
        keys.iter().map(|k| k.finding.lines()).collect::<Vec<_>>()
    );
    let rsa = &keys[0].finding;
    assert_eq!(rsa.start_line(), line_of("BEGIN RSA PRIVATE KEY"));
    assert_eq!(rsa.end_line(), line_of("END RSA PRIVATE KEY"));
    let ssh = &keys[1].finding;
    assert_eq!(ssh.start_line(), line_of("BEGIN OPENSSH PRIVATE KEY"));
    assert_eq!(ssh.end_line(), line_of("END OPENSSH PRIVATE KEY"));
    assert_eq!(sink.warnings.len(), 1, "{:?}", sink.warnings);
    assert_eq!(sink.warnings[0].code, WARN_PRIVATE_KEY_UNTERMINATED);
    assert!(
        sink.warnings[0]
            .message
            .contains(&line_of("BEGIN EC PRIVATE KEY").to_string())
    );
    // Evidence is the header line; the key body never appears.
    assert_eq!(rsa.evidence(), "-----BEGIN RSA PRIVATE KEY-----");
}

#[test]
fn generic_name_false_positives_yield_nothing() {
    let (sink, _) = builtin_scan("generic-false-positives.py");
    // `admin:admin` on line 8 is a default credential pair: the weak
    // credential rules (Req 31.4) report it. Only generic hits are false
    // positives here.
    let got: Vec<_> = sink
        .findings
        .iter()
        .map(|f| (f.finding.rule_id(), f.finding.start_line()))
        .filter(|(r, _)| !r.starts_with("secrets.weak-credential."))
        .collect();
    assert!(got.is_empty(), "{got:?}");
}

#[test]
fn entropy_equal_to_threshold_is_kept_and_below_is_dropped() {
    // The value `abcdefgh` has exactly 3.0 bits per byte.
    let at = |threshold: &str| {
        let t = TempRules::new(&[(
            "t.yml",
            rule(&format!("entropy: {threshold}\n"), r"tk_([a-z]{8})", "tk_"),
        )]);
        let ctx = context(t.pack(), None);
        count(&scan(&ctx, &file("a.txt", "v = tk_abcdefgh")))
    };
    assert_eq!(at("3.0"), 1);
    assert_eq!(at("3.01"), 0);
}

#[test]
fn stopword_in_the_middle_of_a_value_discards_it() {
    let (_t, ctx) = custom("allowlist:\n  stopwords: [demo]\n");
    assert_eq!(count(&scan(&ctx, &file("a.txt", "v = tk_abDEMOcdefgh"))), 0);
    assert_eq!(count(&scan(&ctx, &file("a.txt", "v = tk_abcdefghij"))), 1);
}

#[test]
fn allowlist_regex_is_matched_against_the_value() {
    let (_t, ctx) = custom("allowlist:\n  regexes: ['^tk_abc']\n");
    assert_eq!(count(&scan(&ctx, &file("a.txt", "v = tk_abcdefghij"))), 0);
    // A substring of the value is not a whole-value hit anchored at the start.
    assert_eq!(count(&scan(&ctx, &file("a.txt", "v = tk_zabcdefghi"))), 1);
}

#[test]
fn path_allowlist_applies_with_either_separator() {
    let (_t, ctx) = custom("allowlist:\n  paths: ['**/fixtures/**']\n");
    assert_eq!(
        count(&scan(
            &ctx,
            &file("src/fixtures/a.txt", "v = tk_abcdefghij")
        )),
        0
    );
    assert_eq!(
        count(&scan(&ctx, &file("src/a.txt", "v = tk_abcdefghij"))),
        1
    );
    let rules = TempRules::new(&[(
        "t.yml",
        rule(
            "allowlist:\n  paths: ['**/fixtures/**']\n",
            r"(tk_[a-z]{8,16})",
            "tk_",
        ),
    )]);
    let compiled = bellu_scan_secrets::CompiledRule::new(match &rules.pack().rules()[0].rule {
        bellu_scan_rules::Rule::Secrets(r) => r,
        _ => unreachable!(),
    })
    .unwrap();
    assert!(compiled.path_allowed("src\\fixtures\\a.txt"));
}

#[test]
fn keyword_prefilter_gates_the_regex_case_insensitively() {
    let t = TempRules::new(&[("t.yml", rule("", r"([a-z]{2}_[a-z]{12})", "KEY"))]);
    let ctx = context(t.pack(), None);
    assert_eq!(count(&scan(&ctx, &file("a.txt", "ab_abcdefghijkl"))), 0);
    assert_eq!(
        count(&scan(&ctx, &file("a.txt", "my key: ab_abcdefghijkl"))),
        1
    );
}

#[test]
fn placeholders_are_never_reported() {
    let (_t, ctx) = custom("");
    assert_eq!(count(&scan(&ctx, &file("a.txt", "v = tk_EXAMPLEXX"))), 1); // not a whole placeholder
    let t = TempRules::new(&[("t.yml", rule("", r"tk_([A-Za-z_]{7,16})", "tk_"))]);
    let ctx = context(t.pack(), None);
    assert_eq!(count(&scan(&ctx, &file("a.txt", "v = tk_EXAMPLE"))), 0);
    assert_eq!(count(&scan(&ctx, &file("a.txt", "v = tk_ChangeMe"))), 0);
    assert_eq!(count(&scan(&ctx, &file("a.txt", "v = tk_zzzzzzzzz"))), 0);
}

#[test]
fn rule_over_its_regex_budget_stops_with_a_warning() {
    let t = TempRules::new(&[("t.yml", rule("", r"(tk_[a-z]{8,16})", "tk_"))]);
    let ctx = context(t.pack(), Some(Duration::ZERO));
    let sink = scan(&ctx, &file("a.txt", "v = tk_abcdefghij\nw = tk_klmnopqrst"));
    assert_eq!(count(&sink), 0);
    assert_eq!(sink.warnings.len(), 1);
    assert_eq!(sink.warnings[0].code, WARN_REGEX_TIMEOUT);
    assert_eq!(sink.warnings[0].rule_id.as_deref(), Some("secrets.t.tok"));
    assert_eq!(sink.warnings[0].file.as_ref().unwrap().as_str(), "a.txt");
}

#[test]
fn equal_length_overlap_goes_to_the_lowest_rule_id() {
    let a = rule("", r"(tk_[a-z]{8,16})", "tk_").replace("secrets.t.tok", "secrets.t.b");
    let b = rule("", r"(tk_[a-z]{8,16})", "tk_").replace("secrets.t.tok", "secrets.t.a");
    let t = TempRules::new(&[("a.yml", a), ("b.yml", b)]);
    let ctx = context(t.pack(), None);
    let sink = scan(&ctx, &file("a.txt", "v = tk_abcdefghij"));
    assert_eq!(count(&sink), 1);
    assert_eq!(sink.findings[0].finding.rule_id(), "secrets.t.a");
}

#[test]
fn longer_match_wins_an_overlap() {
    let short = rule("", r"(tk_[a-z]{8,16})", "tk_").replace("secrets.t.tok", "secrets.t.a");
    let long = rule("", r"v = (tk_[a-z]{8,16})", "tk_").replace("secrets.t.tok", "secrets.t.z");
    let t = TempRules::new(&[("a.yml", short), ("z.yml", long)]);
    let ctx = context(t.pack(), None);
    let sink = scan(&ctx, &file("a.txt", "v = tk_abcdefghij"));
    assert_eq!(count(&sink), 1);
    assert_eq!(sink.findings[0].finding.rule_id(), "secrets.t.z");
}

#[test]
fn non_utf8_content_is_scanned_lossily() {
    let (_t, ctx) = custom("");
    let mut f = file("a.txt", "");
    let mut bytes = b"\xff\xfe junk\nv = tk_abcdefghij\n".to_vec();
    bytes.push(0xfe);
    f.content = Arc::from(bytes);
    let sink = scan(&ctx, &f);
    assert_eq!(count(&sink), 1);
    assert_eq!(sink.findings[0].finding.start_line(), 2);
}

#[test]
fn every_builtin_rule_in_the_pack_compiles_into_the_engine() {
    let ctx = context(RulePack::builtin().unwrap(), None);
    SecretsEngine::new().prepare(&ctx).unwrap();
}

/// Prints `path:line:rule` for every finding under `$BELLU_REFCHECK_DIR`
/// with the built-in rules. Used for the Reference check against gitleaks
/// (Req 43); run with `--ignored --nocapture`.
#[test]
#[ignore = "manual reference check helper"]
fn dump_findings_for_reference_check() {
    let Ok(dir) = std::env::var("BELLU_REFCHECK_DIR") else {
        return;
    };
    let ctx = context(RulePack::builtin().unwrap(), None);
    let mut paths: Vec<_> = fs::read_dir(&dir)
        .unwrap()
        .filter_map(|e| e.ok().map(|e| e.path()))
        .filter(|p| p.is_file())
        .collect();
    paths.sort();
    for p in paths {
        let name = p.file_name().unwrap().to_string_lossy().into_owned();
        let text = String::from_utf8_lossy(&fs::read(&p).unwrap()).into_owned();
        for f in scan(&ctx, &file(&name, &text)).findings {
            println!("{name}:{}:{}", f.finding.start_line(), f.finding.rule_id());
        }
    }
}

fn found(sink: &BufferSink) -> Vec<(String, u32)> {
    let mut v: Vec<_> = sink
        .findings
        .iter()
        .map(|f| (f.finding.rule_id().to_owned(), f.finding.start_line()))
        .collect();
    v.sort();
    v
}

#[test]
fn weak_credentials_are_found_and_placeholders_are_not() {
    let (sink, _) = builtin_scan("weak-credentials.env");
    let got = found(&sink);
    let want = [
        ("secrets.weak-credential.default-pair", 4),
        ("secrets.weak-credential.default-password", 3),
        ("secrets.weak-credential.empty-password", 2),
    ];
    let want: Vec<_> = want.iter().map(|(r, l)| ((*r).to_owned(), *l)).collect();
    assert_eq!(got, want);
    for f in &sink.findings {
        let json = serde_json::to_string(&f.finding).unwrap();
        assert!(json.contains("weak-credential"), "{json}");
        assert!(matches!(f.finding.details(), Details::Secret(_)));
    }
}

#[test]
fn data_classification_records_category_and_line_only() {
    let (sink, text) = builtin_scan("personal-data.txt");
    let got: Vec<_> = found(&sink)
        .into_iter()
        .map(|(r, l)| {
            (
                r.trim_start_matches("secrets.data-classification.")
                    .to_owned(),
                l,
            )
        })
        .collect();
    let want = [
        // Line 1 holds an email: email detection is off, so nothing there.
        ("card-number", 4),
        ("iban", 5),
        ("national-id", 3),
        ("phone", 2),
    ];
    let want: Vec<_> = want.iter().map(|(r, l)| ((*r).to_owned(), *l)).collect();
    assert_eq!(got, want);
    let values = [
        "jane.doe@corp.io",
        "7946 0958",
        "123-45-6789",
        "4111 1111 1111 1111",
        "3704 0044",
    ];
    for v in values {
        assert!(text.contains(v));
    }
    for f in &sink.findings {
        assert!(matches!(
            f.finding.details(),
            Details::DataClassification(_)
        ));
        let json = serde_json::to_string(&f.finding).unwrap();
        for v in values {
            assert!(!json.contains(v), "{v} leaked into {json}");
        }
        assert!(f.finding.evidence().ends_with(" detected"));
    }
}

#[test]
fn non_data_file_skips_data_classification_but_keeps_secrets() {
    let ctx = context(RulePack::builtin().unwrap(), None);
    let text = "{\n  \"author\": \"bob@corp.io\",\n  \"tel\": \"+44 20 7946 0958\",\n  \"key\": \"AKIAUJGBIHHF64QKOJDG\"\n}\n";
    let sink = scan(&ctx, &file("package.json", text));
    let ids: Vec<&str> = sink.findings.iter().map(|f| f.finding.rule_id()).collect();
    assert!(ids.contains(&"secrets.aws.access-key-id"), "{ids:?}");
    assert!(
        !ids.iter()
            .any(|i| i.starts_with("secrets.data-classification.")),
        "{ids:?}"
    );
    // The same text in a data file still yields the phone finding.
    let sink = scan(&ctx, &file("notes.json", text));
    let ids: Vec<&str> = sink.findings.iter().map(|f| f.finding.rule_id()).collect();
    assert!(
        ids.contains(&"secrets.data-classification.phone"),
        "{ids:?}"
    );
    // Email detection is off: the author address gives no finding.
    assert!(
        !ids.contains(&"secrets.data-classification.email"),
        "{ids:?}"
    );
}

#[test]
fn data_file_keeps_the_per_category_cap_and_the_minified_vendored_skip() {
    let (_t, ctx) = custom("");
    let text: String = (0..150).map(|i| format!("call +44 20 7946 {i:04}\n")).collect();
    let sink = scan(&ctx, &file("contacts.csv", &text));
    let phones = sink
        .findings
        .iter()
        .filter(|f| f.finding.rule_id() == "secrets.data-classification.phone")
        .count();
    assert_eq!(phones, 100);
    let cut: Vec<_> = sink
        .warnings
        .iter()
        .filter(|w| w.code == WARN_DATA_CLASSIFICATION_TRUNCATED)
        .collect();
    assert_eq!(cut.len(), 1, "{:?}", sink.warnings);
    assert_eq!(cut[0].file.as_ref().map(|p| p.as_str()), Some("contacts.csv"));
    for flag in ["minified", "vendored"] {
        let mut f = file("contacts.csv", &text);
        match flag {
            "minified" => f.meta.minified = true,
            _ => f.meta.vendored = true,
        }
        let sink = scan(&ctx, &f);
        assert_eq!(count(&sink), 0, "{flag}");
        assert!(sink.warnings.is_empty(), "{flag}: {:?}", sink.warnings);
    }
}
#[test]
fn data_classification_runs_with_no_secret_rules_loaded() {
    let (_t, ctx) = custom("");
    let sink = scan(&ctx, &file("notes.txt", "call +44 20 7946 0958\n"));
    assert_eq!(count(&sink), 1);
}

#[test]
fn decoded_values_map_to_original_lines_with_tags() {
    let (sink, _) = builtin_scan("nested-encodings.txt");
    let mut got: Vec<(u32, Vec<String>)> = sink
        .findings
        .iter()
        .filter(|f| f.finding.rule_id() == "secrets.github.pat-classic")
        .map(|f| {
            let tags = f
                .finding
                .tags()
                .iter()
                .filter(|t| t.starts_with("decoded:"))
                .cloned()
                .collect();
            (f.finding.start_line(), tags)
        })
        .collect();
    got.sort();
    let lines: Vec<u32> = got.iter().map(|(l, _)| *l).collect();
    // Lines 3 (non-printable bytes) and 9 (four levels) give nothing.
    assert_eq!(lines, [2, 4, 5, 6, 7, 8], "{got:?}");
    assert_eq!(got[0].1, ["decoded:base64"]);
    assert_eq!(got[2].1, ["decoded:percent"]);
    assert_eq!(got[3].1, ["decoded:unicode"]);
    assert_eq!(got[5].1, ["decoded:base64"]);
    for f in &sink.findings {
        let json = serde_json::to_string(&f.finding).unwrap();
        assert!(!json.contains("R4nd0mT0ken"), "{json}");
    }
}

#[test]
fn a_value_found_in_the_file_is_not_reported_again_when_decoded() {
    let (_t, ctx) = custom("");
    let sink = scan(&ctx, &file("a.txt", "q=tk_abcdefghijkl%3D1 and more"));
    assert_eq!(count(&sink), 1);
    assert!(
        sink.findings[0]
            .finding
            .tags()
            .iter()
            .all(|t| !t.starts_with("decoded:"))
    );
}

fn two_rules(requires: &str) -> (TempRules, ScanContext) {
    let id = "id: secrets.t.id\ntitle: Test id\nseverity: low\nauthor: t\nsource: bellu-code-team\n\
              keywords: [ident]\nregex: '(ident_[0-9]{6})'\nsecret_group: 1\n\
              examples:\n  positive: ['ident_123456']\n  negative: ['nothing']\n";
    let sec = format!(
        "id: secrets.t.pair\ntitle: Test pair\nseverity: high\nauthor: t\nsource: bellu-code-team\n\
         keywords: [pairsec]\nregex: '(pairsec_[a-z]{{12}})'\nsecret_group: 1\n{requires}\
         examples:\n  positive: ['pairsec_abcdefghijkl']\n  negative: ['nothing']\n"
    );
    let t = TempRules::new(&[("a.yml", id.to_owned()), ("b.yml", sec)]);
    let ctx = context(t.pack(), None);
    (t, ctx)
}

fn ids(sink: &BufferSink) -> Vec<String> {
    sink.findings
        .iter()
        .map(|f| f.finding.rule_id().to_owned())
        .collect()
}

#[test]
fn composite_rule_needs_its_companion_match() {
    let (_t, ctx) = two_rules("requires:\n  - rule: secrets.t.id\n    within_lines: 2\n");
    let near = "ident_123456\n\npairsec_abcdefghijkl\n";
    assert_eq!(
        ids(&scan(&ctx, &file("a.txt", near))),
        ["secrets.t.id", "secrets.t.pair"]
    );
    let far = "ident_123456\n\n\n\npairsec_abcdefghijkl\n";
    assert_eq!(ids(&scan(&ctx, &file("a.txt", far))), ["secrets.t.id"]);
    assert_eq!(
        ids(&scan(&ctx, &file("a.txt", "pairsec_abcdefghijkl\n"))),
        Vec::<String>::new()
    );
    let (_t, ctx) = two_rules("requires:\n  - rule: secrets.t.id\n");
    assert_eq!(count(&scan(&ctx, &file("a.txt", far))), 2);
}

#[test]
fn composite_rule_naming_an_unknown_rule_fails_at_prepare() {
    let (_t, ctx) = two_rules("requires:\n  - rule: secrets.t.missing\n");
    let engine = SecretsEngine::new();
    assert!(engine.prepare(&ctx).is_err());
}

#[test]
fn path_only_rule_reports_the_file_without_content() {
    let r = "id: secrets.t.keyfile\ntitle: Key file\nseverity: high\nauthor: t\nsource: bellu-code-team\n\
             file_paths: ['**/id_rsa', '**/*.pem']\nallowlist:\n  paths: ['**/testdata/**']\n\
             examples:\n  positive: ['home/id_rsa']\n  negative: ['home/id_rsa.txt']\n";
    let t = TempRules::new(&[("k.yml", r.to_owned())]);
    let ctx = context(t.pack(), None);
    let sink = scan(&ctx, &file("deploy/id_rsa", "nothing secret-looking"));
    assert_eq!(ids(&sink), ["secrets.t.keyfile"]);
    assert_eq!(sink.findings[0].finding.start_line(), 1);
    assert_eq!(count(&scan(&ctx, &file("id_rsa", "x"))), 1);
    assert_eq!(count(&scan(&ctx, &file("a/testdata/id_rsa", "x"))), 0);
    assert_eq!(count(&scan(&ctx, &file("a/readme.md", "x"))), 0);
}

#[test]
fn weak_credentials_stay_quiet_on_template_placeholders_in_yaml() {
    let (sink, _) = builtin_scan("weak-credentials-config.yml");
    assert_eq!(found(&sink), Vec::<(String, u32)>::new());
}
fn weak_hits(path: &str, text: &str, rule: &str) -> usize {
    let ctx = context(RulePack::builtin().unwrap(), None);
    scan(&ctx, &file(path, text))
        .findings
        .iter()
        .filter(|f| f.finding.rule_id() == rule)
        .count()
}
const PW: &str = "secrets.weak-credential.default-password";
const PAIR: &str = "secrets.weak-credential.default-pair";
#[test]
fn default_password_identifiers_and_labels_are_dropped() {
    // UI label.
    assert_eq!(weak_hits("en.ts", "  \"dialog.server.add.password\": \"Password\",\n", PW), 0);
    // Unquoted identifiers in source code.
    assert_eq!(weak_hits("a.ts", "    env: { BELLUCODE_PASSWORD: password },\n", PW), 0);
    assert_eq!(weak_hits("a.ts", "    BELLUCODE_PASSWORD: PASSWORD,\n", PW), 0);
    assert_eq!(weak_hits("c.go", "\treturn &Child{URL: u, Password: password}, nil\n", PW), 0);
    assert_eq!(
        weak_hits("a.go", "func New(password string) A { return &auth{password: password} }\n", PW),
        0
    );
}
#[test]
fn default_password_literals_are_still_found() {
    assert_eq!(weak_hits("app.ini", "password = \"admin\"\n", PW), 1);
    assert_eq!(weak_hits("app.py", "password = \"admin\"\n", PW), 1);
    assert_eq!(weak_hits(".env", "DB_PASSWORD=admin\n", PW), 1, "unquoted in an env file");
    assert_eq!(weak_hits("run.sh", "PASSWORD=root\n", PW), 1, "unquoted in shell");
    assert_eq!(weak_hits("a.yml", "password: password\n", PW), 1, "lowercase default");
    assert_eq!(
        weak_hits("db.ts", "const dsn = \"host=db;password=admin\";\n", PW),
        1,
        "inside a string literal in code"
    );
}
#[test]
fn default_pair_non_credentials_are_dropped() {
    assert_eq!(weak_hits("theme.css", ":root:root[data-theme=\"x\"] {\n", PAIR), 0);
    assert_eq!(weak_hits("a.scss", "a :root:root { }\n", PAIR), 0);
    assert_eq!(weak_hits("init.sh", "  chown root:root \"$tmp\"\n", PAIR), 0);
    assert_eq!(weak_hits("init.sh", "sudo /bin/chown -R root:root /srv\n", PAIR), 0);
    assert_eq!(weak_hits("Dockerfile", "COPY --chown=root:root a /a\n", PAIR), 0);
    assert_eq!(
        weak_hits("gcp.py", "Eq(\"member\", PUBLIC, \"user:admin@example.com\")\n", PAIR),
        0
    );
    assert_eq!(weak_hits("secrets.mdx", "A pair such as admin:admin was found.\n", PAIR), 0);
}
#[test]
fn default_pair_credentials_are_still_found() {
    assert_eq!(weak_hits("config.yml", "auth: admin:admin\n", PAIR), 1);
    assert_eq!(weak_hits("run.sh", "curl -u root:password http://localhost:8080\n", PAIR), 1);
    // Same text as the stylesheet case, but not in a stylesheet.
    assert_eq!(weak_hits("notes.txt", "login root:root\n", PAIR), 1);
}
