use std::fs;
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicUsize, Ordering};

use super::*;

/// The repository rule pack, `bellu-scan/rules/`.
fn rules_dir() -> PathBuf {
    Path::new(env!("CARGO_MANIFEST_DIR")).join("../../rules")
}

/// A fresh empty folder under the system temp dir, removed on drop.
struct Dir(PathBuf);

impl Dir {
    fn new() -> Dir {
        static N: AtomicUsize = AtomicUsize::new(0);
        let p = std::env::temp_dir().join(format!(
            "bellu-scan-rule-tests-{}-{}",
            std::process::id(),
            N.fetch_add(1, Ordering::Relaxed)
        ));
        fs::create_dir_all(&p).unwrap();
        Dir(p)
    }
    fn write(&self, name: &str, text: &str) {
        let p = self.0.join(name);
        fs::create_dir_all(p.parent().unwrap()).unwrap();
        fs::write(p, text).unwrap();
    }
}

impl Drop for Dir {
    fn drop(&mut self) {
        let _ = fs::remove_dir_all(&self.0);
    }
}

/// A secrets rule `secrets.t.tok` for token `tk_` + 12 lower-case letters.
fn secrets_rule(extra: &str, examples: &str) -> String {
    format!(
        "id: secrets.t.tok\ntitle: Test token\nseverity: high\nauthor: t\n\
         source: bellu-code-team\nkeywords: [tk_]\nregex: '(tk_[a-z]{{12}})'\n\
         secret_group: 1\n{extra}{examples}"
    )
}

const EX: &str =
    "examples:\n  positive:\n    - 'v = tk_abcdefghijkl'\n  negative:\n    - 'v = tk_short'\n";

fn run(dir: &Dir) -> Report {
    test_dir(&dir.0).unwrap()
}

#[test]
fn repository_rule_pack_passes() {
    let report = test_dir(&rules_dir()).unwrap();
    assert_eq!(report.exit_code(), EXIT_OK, "{}", report.render(true));
    let t = report.totals();
    assert!(t.passed >= 5, "secrets examples ran: {t:?}");
    assert_eq!(t.skipped, 0, "no example is skipped: {t:?}");
    assert!(t.passed >= 1000, "Rego fixtures ran: {t:?}");
    assert!(t.passed >= 8, "SAST pattern examples ran: {t:?}");
}

#[test]
fn passing_secrets_rule_exits_zero() {
    let d = Dir::new();
    d.write("tok.yml", &secrets_rule("", EX));
    let r = run(&d);
    assert_eq!(r.exit_code(), EXIT_OK, "{}", r.render(true));
    assert_eq!(r.totals().passed, 2);
}

#[test]
fn positive_example_that_does_not_match_fails_and_names_rule_and_example() {
    let d = Dir::new();
    d.write(
        "tok.yml",
        &secrets_rule(
            "",
            "examples:\n  positive:\n    - 'v = nothing here'\n  negative:\n    - 'x'\n",
        ),
    );
    let r = run(&d);
    assert_eq!(r.exit_code(), EXIT_FAILED);
    let text = r.render(false);
    assert!(text.contains("secrets.t.tok"), "{text}");
    assert!(text.contains("positive example 1"), "{text}");
    assert!(text.contains("v = nothing here"), "{text}");
}

#[test]
fn negative_example_that_matches_fails() {
    let d = Dir::new();
    d.write(
        "tok.yml",
        &secrets_rule(
            "",
            "examples:\n  positive:\n    - 'tk_abcdefghijkl'\n  negative:\n    - 'tk_mnopqrstuvwx'\n",
        ),
    );
    let r = run(&d);
    assert_eq!(r.exit_code(), EXIT_FAILED);
    assert!(r.render(false).contains("negative example 1"));
}

#[test]
fn rule_without_positive_example_is_invalid_not_a_load_error() {
    let d = Dir::new();
    d.write(
        "tok.yml",
        &secrets_rule("", "examples:\n  negative:\n    - 'x'\n"),
    );
    let r = run(&d);
    assert_eq!(r.exit_code(), EXIT_FAILED);
    assert_eq!(r.totals().invalid, 1);
    assert!(r.render(false).contains("no positive example"));
}

#[test]
fn keyword_prefilter_is_case_insensitive_and_required() {
    let d = Dir::new();
    // Regex alone would match `ab_abcdefghijkl`; the keyword gates it.
    let text = secrets_rule("", EX)
        .replace("keywords: [tk_]", "keywords: [KEY]")
        .replace("(tk_[a-z]{12})", "([a-z]{2}_[a-z]{12})")
        .replace("v = tk_abcdefghijkl", "my key: ab_abcdefghijkl")
        .replace("v = tk_short", "ab_abcdefghijkl");
    d.write("tok.yml", &text);
    let r = run(&d);
    assert_eq!(r.exit_code(), EXIT_OK, "{}", r.render(true));
}

#[test]
fn entropy_below_threshold_discards_the_match() {
    let d = Dir::new();
    d.write(
        "tok.yml",
        &secrets_rule(
            "entropy: 3.0\n",
            "examples:\n  positive:\n    - 'tk_abcdefghijkl'\n  negative:\n    - 'tk_abababababab'\n",
        ),
    );
    let r = run(&d);
    assert_eq!(r.exit_code(), EXIT_OK, "{}", r.render(true));
}

#[test]
fn repeated_character_value_is_discarded() {
    let d = Dir::new();
    d.write(
        "tok.yml",
        &secrets_rule(
            "",
            "examples:\n  positive:\n    - 'tk_abcdefghijkl'\n  negative:\n    - 'tk_aaaaaaaaaaaa'\n",
        )
        .replace("(tk_[a-z]{12})", "tk_([a-z]{12})"),
    );
    let r = run(&d);
    assert_eq!(r.exit_code(), EXIT_OK, "{}", r.render(true));
}

#[test]
fn stopword_and_regex_allowlists_discard_matches() {
    let d = Dir::new();
    d.write(
        "tok.yml",
        &secrets_rule(
            "allowlist:\n  stopwords: [DEMO]\n  regexes: ['^tk_zz']\n",
            "examples:\n  positive:\n    - 'tk_abcdefghijkl'\n  negative:\n    - 'tk_demoabcdefgh'\n    - 'tk_zzabcdefghij'\n",
        ),
    );
    let r = run(&d);
    assert_eq!(r.exit_code(), EXIT_OK, "{}", r.render(true));
}

#[test]
fn match_without_secret_group_uses_the_whole_match() {
    let d = Dir::new();
    d.write(
        "tok.yml",
        &secrets_rule("", EX).replace("secret_group: 1\n", ""),
    );
    let r = run(&d);
    assert_eq!(r.exit_code(), EXIT_OK, "{}", r.render(true));
}

const SAST: &str = "id: code.py.t\nlanguages: [python]\nmessage: m\nseverity: high\n\
    author: t\nsource: bellu-code-team\npattern:\n  call: { callee: 'os.system' }\n";

#[test]
fn sast_pattern_examples_run_and_missing_positive_is_invalid() {
    let d = Dir::new();
    d.write(
        "a.yml",
        &format!("{SAST}examples:\n  positive: ['os.system(x)']\n  negative: ['os.getcwd()']\n"),
    );
    let r = run(&d);
    assert_eq!(r.exit_code(), EXIT_OK, "{}", r.render(true));
    let t = r.totals();
    assert_eq!((t.skipped, t.passed, t.failed), (0, 2, 0));
    // A positive that does not match and a negative that does both fail.
    let d = Dir::new();
    d.write(
        "a.yml",
        &format!("{SAST}examples:\n  positive: ['os.getcwd()']\n  negative: ['os.system(x)']\n"),
    );
    let r = run(&d);
    assert_eq!(r.exit_code(), EXIT_FAILED);
    assert_eq!(r.totals().failed, 2);
    // A taint rule runs: the source reaches the sink in the positive example only.
    let d = Dir::new();
    d.write(
        "t.yml",
        "id: code.py.tt\nlanguages: [python]\nmessage: m\nseverity: high\nauthor: t\nsource: bellu-code-team\ntaint:\n  sources: [ { call: 'input' } ]\n  sinks: [ { call: 'eval', arg: 0 } ]\nexamples:\n  positive: ['eval(input())']\n  negative: ['eval(1)']\n",
    );
    let r = run(&d);
    assert_eq!(r.exit_code(), EXIT_OK, "{}", r.render(true));
    let tot = r.totals();
    assert_eq!((tot.skipped, tot.passed, tot.failed), (0, 2, 0));
    // A taint example that does not reach the sink fails.
    let d = Dir::new();
    d.write(
        "t.yml",
        "id: code.py.tt\nlanguages: [python]\nmessage: m\nseverity: high\nauthor: t\nsource: bellu-code-team\ntaint:\n  sources: [ { call: 'input' } ]\n  sinks: [ { call: 'eval', arg: 0 } ]\nexamples:\n  positive: ['eval(1)']\n  negative: ['eval(input())']\n",
    );
    let r = run(&d);
    assert_eq!(r.exit_code(), EXIT_FAILED);
    assert_eq!(r.totals().failed, 2);

    let d = Dir::new();
    d.write(
        "a.yml",
        &format!("{SAST}examples:\n  negative: ['os.getcwd()']\n"),
    );
    let r = run(&d);
    assert_eq!(r.exit_code(), EXIT_FAILED);
    assert_eq!(r.totals().invalid, 1);
}

const REGO: &str = "# METADATA\n# custom:\n#   id: iac.docker.t\n#   severity: high\n\
    #   description: d\n#   resolution: r\n#   author: t\n#   source: bellu-code-team\n\
    #   inputs: [dockerfile]\npackage bellu.iac.docker.t\nimport rego.v1\n\
    deny contains msg if {\n\tsome st in input.stages\n\tsome c in st.commands\n\
    \tc.cmd == \"ADD\"\n\tmsg := \"add\"\n}\n";
const FAIL_DF: &str = "FROM alpine:3.19\nADD a /b\n";
const PASS_DF: &str = "FROM alpine:3.19\nCOPY a /b\n";
#[test]
fn rego_fixtures_run_and_both_are_required() {
    let d = Dir::new();
    d.write("docker/t.rego", REGO);
    d.write("docker/t.fail.dockerfile", FAIL_DF);
    d.write("docker/t.pass.dockerfile", PASS_DF);
    let r = run(&d);
    assert_eq!(r.exit_code(), EXIT_OK, "{}", r.render(true));
    let t = r.totals();
    assert_eq!((t.passed, t.skipped, t.failed), (2, 0, 0));
    // Swapped fixtures fail both ways.
    let d = Dir::new();
    d.write("docker/t.rego", REGO);
    d.write("docker/t.fail.dockerfile", PASS_DF);
    d.write("docker/t.pass.dockerfile", FAIL_DF);
    let r = run(&d);
    assert_eq!(r.exit_code(), EXIT_FAILED);
    assert_eq!(r.totals().failed, 2, "{}", r.render(true));
    let d = Dir::new();
    d.write("docker/t.rego", REGO);
    d.write("docker/t.fail.dockerfile", FAIL_DF);
    let r = run(&d);
    assert_eq!(r.exit_code(), EXIT_FAILED);
    assert!(r.render(false).contains("no passing fixture"));
    let d = Dir::new();
    d.write("docker/t.rego", REGO);
    let r = run(&d);
    assert_eq!(r.totals().invalid, 2);
}
#[test]
fn missing_directory_is_a_load_error_naming_the_path() {
    let e = test_dir(Path::new("/nonexistent/bellu-rules")).unwrap_err();
    assert!(e.to_string().contains("/nonexistent/bellu-rules"), "{e}");
}

#[test]
fn invalid_regex_is_a_load_error() {
    let d = Dir::new();
    d.write(
        "tok.yml",
        &secrets_rule("", EX).replace("[a-z]{12}", "[a-z{12}"),
    );
    let e = test_dir(&d.0).unwrap_err();
    assert!(e.to_string().contains("invalid regex"), "{e}");
}

#[test]
fn long_example_is_shortened_in_output() {
    let long = "x".repeat(500);
    assert!(shorten(&long).chars().count() < 130);
    assert_eq!(shorten("a\nb"), "a\\nb");
}

mod props {
    use super::*;
    use proptest::prelude::*;

    /// An example line and whether the rule's regex `(tk_[a-z]{12})` finds
    /// a reportable value in it.
    fn example() -> impl Strategy<Value = (String, bool)> {
        prop_oneof![
            // Two distinct letters first, so the value is never one repeated
            // character (a placeholder that the matcher drops).
            ("[a-m]", "[n-z]", "[a-z]{10}")
                .prop_map(|(a, b, rest)| (format!("v = tk_{a}{b}{rest}"), true)),
            "[A-Z ]{0,20}".prop_map(|s| (format!("v = {s}"), false)),
            "[a-z]{1,11}".prop_map(|s| (format!("v = tk_{s}"), false)),
        ]
    }

    fn yaml_list(items: &[(String, bool)]) -> String {
        items
            .iter()
            .map(|(t, _)| format!("    - '{t}'\n"))
            .collect()
    }

    proptest! {
        #![proptest_config(ProptestConfig::with_cases(64))]

        // Feature: bellu-scan, Property 29: Rule example harness
        /// **Validates: Requirements 10.4, 10.5, 10.6, 22.1, 22.2, 26.2, 26.3, 26.4**
        ///
        /// For a generated secrets rule, `rules test` succeeds iff every
        /// positive example matches, no negative example matches and at least
        /// one positive example exists. The repository Rule_Pack (secrets,
        /// SAST and Rego) is checked by `repository_rule_pack_passes`.
        #[test]
        fn rule_example_harness(
            positive in prop::collection::vec(example(), 0..4),
            negative in prop::collection::vec(example(), 0..4),
        ) {
            let mut examples = String::from("examples:\n");
            if !positive.is_empty() {
                examples.push_str("  positive:\n");
                examples.push_str(&yaml_list(&positive));
            }
            if !negative.is_empty() {
                examples.push_str("  negative:\n");
                examples.push_str(&yaml_list(&negative));
            }
            let d = Dir::new();
            d.write("tok.yml", &secrets_rule("", &examples));
            let report = run(&d);
            let ok = !positive.is_empty()
                && positive.iter().all(|(_, m)| *m)
                && negative.iter().all(|(_, m)| !*m);
            let want = if ok { EXIT_OK } else { EXIT_FAILED };
            prop_assert_eq!(report.exit_code(), want, "{}", report.render(true));
            let t = report.totals();
            prop_assert_eq!(t.passed + t.failed, positive.len() + negative.len());
            prop_assert_eq!(t.invalid, usize::from(positive.is_empty()));
        }
    }
}

#[test]
fn fix_examples_are_checked_and_a_rule_with_fix_needs_one() {
    let fixed = "fix: \"os.popen($C)\"\n";
    let ex = |from: &str, to: &str| {
        format!(
            "examples:\n  positive: ['os.system(x)']\n  negative: ['os.getcwd()']\n  fixed:\n    - {{from: {from:?}, to: {to:?}}}\n"
        )
    };
    // The fix gives the expected text.
    let d = Dir::new();
    d.write(
        "a.yml",
        &format!("{SAST_BIND}{fixed}{}", ex("os.system(x)", "os.popen(x)")),
    );
    let r = run(&d);
    assert_eq!(r.exit_code(), EXIT_OK, "{}", r.render(true));
    assert_eq!(r.totals().passed, 3);
    // A different expected text fails and names the fix example.
    let d = Dir::new();
    d.write(
        "a.yml",
        &format!("{SAST_BIND}{fixed}{}", ex("os.system(x)", "os.popen(y)")),
    );
    let r = run(&d);
    assert_eq!(r.exit_code(), EXIT_FAILED);
    assert!(
        r.render(true).contains("fix example 1"),
        "{}",
        r.render(true)
    );
    // A rule with `fix` and no fix example is invalid.
    let d = Dir::new();
    d.write("a.yml", &format!("{SAST_BIND}{fixed}examples:\n  positive: ['os.system(x)']\n  negative: ['os.getcwd()']\n"));
    let r = run(&d);
    assert_eq!(r.exit_code(), EXIT_FAILED);
    // Fix examples without a `fix` on the rule are invalid.
    let d = Dir::new();
    d.write(
        "a.yml",
        &format!("{SAST_BIND}{}", ex("os.system(x)", "os.popen(x)")),
    );
    assert_eq!(run(&d).exit_code(), EXIT_FAILED);
}
const SAST_BIND: &str = "id: code.py.fx\nlanguages: [python]\nmessage: m\nseverity: high\nauthor: t\nsource: bellu-code-team\npattern:\n  call: { callee: 'os.system', args: { positional: ['$C'] } }\n";
