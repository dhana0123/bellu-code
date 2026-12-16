use super::*;
use std::fs;

fn exec_env(env: &Env, args: &[&str]) -> (i32, String, String) {
    let args: Vec<String> = args.iter().map(|s| (*s).to_owned()).collect();
    let (mut out, mut err) = (Vec::new(), Vec::new());
    let code = run(&args, env, &mut out, &mut err);
    (
        code,
        String::from_utf8(out).unwrap(),
        String::from_utf8(err).unwrap(),
    )
}

fn exec(args: &[&str]) -> (i32, String, String) {
    exec_env(&Env::empty(), args)
}

/// A scratch directory under the system temp dir, removed on drop.
struct Scratch(PathBuf);

impl Scratch {
    fn new(name: &str) -> Self {
        let dir =
            std::env::temp_dir().join(format!("bellu-scan-cli-{name}-{}", std::process::id()));
        let _ = fs::remove_dir_all(&dir);
        fs::create_dir_all(&dir).unwrap();
        Scratch(dir)
    }
    fn path(&self, rel: &str) -> String {
        self.0.join(rel).to_string_lossy().into_owned()
    }
}

impl Drop for Scratch {
    fn drop(&mut self) {
        let _ = fs::remove_dir_all(&self.0);
    }
}

fn project_with_key(name: &str) -> Scratch {
    let s = Scratch::new(name);
    fs::create_dir_all(s.0.join("src")).unwrap();
    fs::write(s.0.join("src/app.env"), "key = AKIAUJGBIHHF64QKOJDG\n").unwrap();
    s
}

#[test]
fn version_flag_prints_tool_and_rule_pack_version() {
    let (code, out, _) = exec(&["--version"]);
    assert_eq!((code, out), (0, format!("{}\n", version_line())));
    assert!(version_line().contains("rule pack"));
}

#[test]
fn no_arguments_is_a_usage_error() {
    let (code, _, err) = exec(&[]);
    assert_eq!(code, 2);
    assert!(err.contains("missing <target>"), "{err}");
}

#[test]
fn rules_test_passes_on_the_repository_rules() {
    let dir = concat!(env!("CARGO_MANIFEST_DIR"), "/../../rules");
    let (code, out, err) = exec(&["rules", "test", dir]);
    assert_eq!(code, 0, "{out}{err}");
    assert!(out.contains("0 failed"), "{out}");
}

#[test]
fn rules_test_on_missing_directory_exits_2_and_prints_the_path() {
    let (code, _, err) = exec(&["rules", "test", "/nonexistent/bellu-rules"]);
    assert_eq!(code, 2);
    assert!(err.contains("/nonexistent/bellu-rules"), "{err}");
}

#[test]
fn rules_test_without_directory_is_a_usage_error() {
    let (code, _, err) = exec(&["rules", "test"]);
    assert_eq!(code, 2);
    assert!(err.contains("Usage"), "{err}");
}

#[test]
fn invalid_values_exit_2_and_list_the_valid_ones() {
    for (args, want) in [
        (&["--engines", "secrets,nope", "."][..], "secrets, sbom"),
        (&["--engines", "secrets,,sbom", "."], "empty engine name"),
        (&["--format", "xml", "."], "cyclonedx"),
        (&["--severity", "urgent", "."], "critical, high"),
        (&["--fail-on", "urgent", "."], "--fail-on"),
        (&["--threads", "0", "."], "--threads"),
    ] {
        let (code, out, err) = exec(args);
        assert_eq!(code, 2, "{args:?}");
        assert!(out.is_empty(), "{args:?}: {out}");
        assert!(err.contains(want), "{args:?}: {err}");
    }
}

#[test]
fn missing_target_exits_2_and_names_the_path() {
    let (code, out, err) = exec(&["--no-cache", "/nonexistent/bellu-target"]);
    assert_eq!(code, 2);
    assert!(out.is_empty());
    assert!(err.contains("/nonexistent/bellu-target"), "{err}");
}

#[test]
fn unknown_rule_id_exits_2() {
    let p = project_with_key("unknown-rule");
    let (code, _, err) = exec(&["--no-cache", "--rules", "no.such.rule", &p.path("")]);
    assert_eq!(code, 2);
    assert!(err.contains("no.such.rule"), "{err}");
}

#[test]
fn scan_json_reports_the_finding_and_runs_the_iac_engine() {
    let p = project_with_key("json");
    let (code, out, err) = exec(&["--no-cache", "--format", "json", &p.path("")]);
    assert_eq!(code, 0, "{err}");
    let v: serde_json::Value = serde_json::from_str(&out).unwrap();
    let findings = v["findings"].as_array().unwrap();
    assert!(
        findings
            .iter()
            .any(|f| f["rule_id"] == "secrets.aws.access-key-id"),
        "{out}"
    );
    assert!(!out.contains("AKIAUJGBIHHF64QKOJDG"), "raw secret leaked");
    let engines = v["engines"].as_array().unwrap();
    assert!(
        engines
            .iter()
            .any(|e| e["name"] == "iac" && e["status"] == "ran"),
        "{out}"
    );
}
#[test]
fn code_checks_can_be_selected_and_unknown_ids_are_still_rejected() {
    let p = project_with_key("checks");
    for id in [
        "crypto.x509.weak-signature",
        "ai.inventory",
        "license.denied",
        "license.not-allowed",
        "license.text",
    ] {
        let (code, _, err) = exec(&["--no-cache", "--exclude-rules", id, &p.path("")]);
        assert_eq!(code, 0, "{id}: {err}");
        let (code, _, err) = exec(&["--no-cache", "--rules", id, &p.path("")]);
        assert_eq!(code, 0, "{id}: {err}");
    }
    let (code, _, err) = exec(&["--no-cache", "--exclude-rules", "ai.no-such", &p.path("")]);
    assert_eq!(code, 2);
    assert!(err.contains("ai.no-such"), "{err}");
}

#[test]
fn scan_subcommand_and_default_form_agree() {
    let p = project_with_key("scan-sub");
    let a = exec(&[
        "--no-cache",
        "--format",
        "json",
        "--engines",
        "secrets",
        &p.path(""),
    ]);
    let b = exec(&[
        "scan",
        "--no-cache",
        "--format",
        "json",
        "--engines",
        "secrets",
        &p.path(""),
    ]);
    assert_eq!(a, b);
}

#[test]
fn fail_on_gives_exit_1_after_output_and_is_inclusive() {
    let p = project_with_key("fail-on");
    let (code, out, _) = exec(&[
        "--no-cache",
        "--engines",
        "secrets",
        "--fail-on",
        "high",
        &p.path(""),
    ]);
    assert_eq!(code, 1);
    assert!(out.contains("secrets.aws.access-key-id"), "{out}");
    let (code, _, _) = exec(&[
        "--no-cache",
        "--engines",
        "secrets",
        "--fail-on",
        "critical",
        &p.path(""),
    ]);
    assert_eq!(code, 0);
    let (code, _, _) = exec(&["--no-cache", "--engines", "secrets", &p.path("")]);
    assert_eq!(code, 0);
}

#[test]
fn severity_filter_hides_lower_findings() {
    let p = project_with_key("severity");
    let (code, out, _) = exec(&[
        "--no-cache",
        "--engines",
        "secrets",
        "--severity",
        "critical",
        &p.path(""),
    ]);
    assert_eq!(code, 0);
    assert_eq!(out, "No findings\n");
}

#[test]
fn output_file_replaces_content_and_stdout_stays_empty() {
    let p = project_with_key("output");
    let dest = Scratch::new("output-dest");
    let file = dest.path("report.json");
    fs::write(&file, "old content").unwrap();
    let (code, out, err) = exec(&[
        "--no-cache",
        "--engines",
        "secrets",
        "--format",
        "json",
        "--output",
        &file,
        &p.path(""),
    ]);
    assert_eq!(code, 0, "{err}");
    assert!(out.is_empty(), "{out}");
    let text = fs::read_to_string(&file).unwrap();
    assert!(text.starts_with('{') && !text.contains("old content"));
}

#[test]
fn unwritable_output_exits_2_and_names_the_file() {
    let p = project_with_key("output-bad");
    let (code, out, err) = exec(&[
        "--no-cache",
        "--engines",
        "secrets",
        "--output",
        "/nonexistent/dir/report.json",
        &p.path(""),
    ]);
    assert_eq!(code, 2);
    assert!(out.is_empty());
    assert!(err.contains("/nonexistent/dir/report.json"), "{err}");
}

#[test]
fn color_only_on_a_terminal_without_no_color() {
    let p = project_with_key("color");
    let args = ["--no-cache", "--engines", "secrets"];
    let target = p.path("");
    let run_with = |tty: bool, no_color: Option<&str>| {
        let mut env = Env::empty();
        env.stdout_is_terminal = tty;
        env.no_color = no_color.map(OsString::from);
        let mut a: Vec<&str> = args.to_vec();
        a.push(&target);
        exec_env(&env, &a).1
    };
    assert!(run_with(true, None).contains('\u{1b}'));
    assert!(!run_with(false, None).contains('\u{1b}'));
    assert!(!run_with(true, Some("1")).contains('\u{1b}'));
}

#[test]
fn invalid_offline_variable_exits_2() {
    let p = project_with_key("env");
    let mut env = Env::empty();
    env.vars.push(("BELLU_SCAN_OFFLINE".into(), "maybe".into()));
    let (code, _, err) = exec_env(&env, &["--no-cache", &p.path("")]);
    assert_eq!(code, 2);
    assert!(err.contains("BELLU_SCAN_OFFLINE"), "{err}");
}

#[test]
fn invalid_cross_file_budget_flag_and_variable_exit_2() {
    let p = project_with_key("cfb");
    let (code, _, err) = exec(&["--no-cache", "--cross-file-budget", "5", &p.path("")]);
    assert_eq!(code, 2);
    assert!(err.contains("limits.cross_file_budget"), "{err}");
    let mut env = Env::empty();
    env.vars
        .push(("BELLU_SCAN_CROSS_FILE_BUDGET".into(), "0s".into()));
    let (code, _, err) = exec_env(&env, &["--no-cache", &p.path("")]);
    assert_eq!(code, 2);
    assert!(err.contains("limits.cross_file_budget"), "{err}");
    let (code, _, err) = exec(&["--no-cache", "--cross-file-budget", "90s", &p.path("")]);
    assert!(code == 0 || code == 1, "{code} {err}");
}
#[test]
fn invalid_cross_file_engine_flag_and_variable_exit_2() {
    let p = project_with_key("cfe");
    let (code, _, err) = exec(&["--no-cache", "--cross-file-engine", "fast", &p.path("")]);
    assert_eq!(code, 2);
    assert!(err.contains("limits.cross_file_engine"), "{err}");
    assert!(err.contains("summaries or reference"), "{err}");
    let mut env = Env::empty();
    env.vars
        .push(("BELLU_SCAN_CROSS_FILE_ENGINE".into(), "fast".into()));
    let (code, _, err) = exec_env(&env, &["--no-cache", &p.path("")]);
    assert_eq!(code, 2);
    assert!(err.contains("limits.cross_file_engine"), "{err}");
    let (code, _, err) = exec(&[
        "--no-cache",
        "--cross-file-engine",
        "reference",
        &p.path(""),
    ]);
    assert!(code == 0 || code == 1, "{code} {err}");
}
#[test]
fn meta_subcommands_print_json() {
    for (which, key) in [
        ("cli", "subcommands"),
        ("rules", "rules"),
        ("schema", "$schema"),
    ] {
        let (code, out, err) = exec(&["meta", which]);
        assert_eq!(code, 0, "{err}");
        let v: serde_json::Value =
            serde_json::from_str(&out).unwrap_or_else(|e| panic!("{which}: {e}"));
        assert!(v.get(key).is_some(), "{which}: {out}");
    }
    let (_, out, _) = exec(&["meta", "cli"]);
    for flag in [
        "engines",
        "format",
        "output",
        "fail-on",
        "exclude-rules",
        "offline",
    ] {
        assert!(out.contains(&format!("\"long\": \"{flag}\"")), "{flag}");
    }
}

mod props {
    use super::*;
    use proptest::prelude::*;
    use std::sync::atomic::{AtomicUsize, Ordering};

    fn scratch(tag: &str) -> Scratch {
        static N: AtomicUsize = AtomicUsize::new(0);
        Scratch::new(&format!("{tag}-{}", N.fetch_add(1, Ordering::Relaxed)))
    }

    const RULE: &str = "id: secrets.prop.bk\ntitle: Prop token\nseverity: high\nauthor: t\n\
        source: bellu-code-team\nkeywords: [bk_]\nregex: '(bk_[A-Za-z0-9]{6,40})'\n\
        examples:\n  positive: ['bk_a1b2c3d4']\n  negative: ['bk_x']\n";

    /// Every file under `dir`, read as bytes.
    fn files_under(dir: &Path) -> Vec<(PathBuf, Vec<u8>)> {
        let mut out = Vec::new();
        let Ok(entries) = fs::read_dir(dir) else {
            return out;
        };
        for e in entries.flatten() {
            let p = e.path();
            if p.is_dir() {
                out.extend(files_under(&p));
            } else if let Ok(b) = fs::read(&p) {
                out.push((p, b));
            }
        }
        out
    }

    fn contains(hay: &[u8], needle: &str) -> bool {
        hay.windows(needle.len()).any(|w| w == needle.as_bytes())
    }

    proptest! {
        // Each case runs four full scans.
        #![proptest_config(ProptestConfig::with_cases(8))]

        // Feature: bellu-scan, Property 16: No secret leakage
        /// **Validates: Requirements 4.10, 9.2, 9.3, 14.3**
        ///
        /// A planted secret value (at least 9 characters) matched by a rule
        /// appears in no output format, not on stderr, not in the `--output`
        /// file, not in the cache directory and not in the `stable_id`; the
        /// same holds for the BSKG key, and for the Baseline_File that
        /// `--write-baseline` writes.
        #[test]
        fn no_secret_leakage(
            secret in "bk_[A-Za-z0-9]{6,30}",
            key in "sk-[A-Za-z0-9]{12,24}",
        ) {
            let project = scratch("leak-target");
            fs::create_dir_all(project.0.join("src")).unwrap();
            fs::write(project.0.join("src/app.env"), format!("TOKEN={secret}\n")).unwrap();
            let rules = scratch("leak-rules");
            fs::write(rules.0.join("bk.yml"), RULE).unwrap();
            let home = scratch("leak-home");
            let out_dir = scratch("leak-out");
            let mut env = Env::empty();
            env.home = Some(home.0.clone());
            env.vars.push(("BELLU_SCAN_BSKG_KEY".into(), key.clone()));
            env.vars.push(("BELLU_SCAN_BSKG_URL".into(), "https://bskg.invalid/v1".into()));
            let rules_dir = rules.path("");
            let target = project.path("");
            let mut texts: Vec<(String, Vec<u8>)> = Vec::new();
            for format in ["json", "sarif", "table", "cyclonedx"] {
                let output = out_dir.path(&format!("report.{format}"));
                for to_file in [false, true] {
                    let mut args = vec![
                        "--engines", "secrets,sbom,vuln", "--offline", "--format", format,
                        "--rules-dir", &rules_dir,
                    ];
                    if to_file {
                        args.extend(["--output", output.as_str()]);
                    }
                    args.push(&target);
                    let (code, out, err) = exec_env(&env, &args);
                    prop_assert_eq!(code, 0, "{}", err);
                    texts.push((format!("{format} stdout"), out.into_bytes()));
                    texts.push((format!("{format} stderr"), err.into_bytes()));
                }
                texts.push((output.clone(), fs::read(&output).unwrap()));
            }
            // The Baseline_File lists the finding and not the value.
            let baseline = out_dir.path("baseline.json");
            let (code, out, err) = exec_env(
                &env,
                &[
                    "--engines", "secrets,sbom,vuln", "--offline", "--rules-dir",
                    &rules_dir, "--write-baseline", &baseline, &target,
                ],
            );
            prop_assert_eq!(code, 0, "{}", err);
            texts.push(("baseline stdout".to_owned(), out.into_bytes()));
            texts.push(("baseline stderr".to_owned(), err.into_bytes()));
            let baseline_bytes = fs::read(&baseline).unwrap();
            prop_assert!(!baseline_bytes.is_empty(), "the Baseline_File was written");
            let parsed = bellu_scan_finding::Baseline::parse(
                std::str::from_utf8(&baseline_bytes).unwrap(),
            );
            prop_assert_eq!(parsed.map(|b| b.len()).ok(), Some(1), "one finding listed");
            texts.push((baseline.clone(), baseline_bytes));
            // The rule fired: the JSON report holds the finding.
            let json: serde_json::Value =
                serde_json::from_slice(&fs::read(out_dir.path("report.json")).unwrap()).unwrap();
            let finding = json["findings"]
                .as_array()
                .unwrap()
                .iter()
                .find(|f| f["rule_id"] == "secrets.prop.bk")
                .cloned();
            prop_assert!(finding.is_some(), "rule did not fire: {}", json);
            let stable_id = finding.unwrap()["stable_id"].as_str().unwrap().to_owned();
            prop_assert!(!stable_id.contains(&secret));
            let cache = files_under(&home.0);
            prop_assert!(!cache.is_empty(), "the cache was written");
            for (p, b) in cache {
                texts.push((p.display().to_string(), b));
            }
            for (name, bytes) in &texts {
                prop_assert!(!contains(bytes, &secret), "secret in {}", name);
                prop_assert!(!contains(bytes, &key), "BSKG key in {}", name);
            }
        }

        // Feature: bellu-scan, Property 31: Rule validation errors
        /// **Validates: Requirements 8.9, 10.3, 10.8, 26.5, 37.5**
        ///
        /// An invalid file in `--rules-dir` stops the run before any Engine
        /// (no report on stdout), exits 2 and names the rule ID or the file.
        #[test]
        fn invalid_rule_dir_exits_2_naming_rule_or_file(
            kind in 0usize..4,
            name in "[a-z][a-z0-9]{0,8}",
        ) {
            let text = RULE.replace("secrets.prop.bk", &format!("secrets.prop.{name}"));
            let text = match kind {
                0 => text.replace("keywords: [bk_]", "keywords: [bk_"),
                1 => text.replace("{6,40})", "{6,40}"),
                2 => text.replace("author: t\n", ""),
                _ => text.replace("severity: high", "severity: urgent"),
            };
            let rules = scratch("bad-rules");
            let file = rules.0.join(format!("{name}.yml"));
            fs::write(&file, text).unwrap();
            let project = project_with_key(&format!("bad-rules-target-{name}-{kind}"));
            let (code, out, err) = exec(&[
                "--no-cache", "--format", "json", "--rules-dir", &rules.path(""), &project.path(""),
            ]);
            prop_assert_eq!(code, 2, "{}", err);
            prop_assert!(out.is_empty(), "{}", out);
            let id = format!("secrets.prop.{name}");
            prop_assert!(
                err.contains(&id) || err.contains(&file.display().to_string()),
                "{}", err
            );
        }
    }

    proptest! {
        // Each case runs up to four scans of a one-file project.
        #![proptest_config(ProptestConfig::with_cases(6))]

        // Feature: bellu-scan, Property 85: Template error exits
        /// **Validates: Requirements 4.15, 4.16**
        ///
        /// A `--template` file that is missing, does not parse, or fails to
        /// render exits 2, writes nothing to stdout or to `--output`, and
        /// names the file on stderr. A valid template renders the same text
        /// on every run and keeps the exit code of the Findings (1).
        #[test]
        fn template_errors_exit_2_and_valid_templates_are_deterministic(
            before in "[a-zA-Z0-9 ,.:;-]{0,12}",
            syntax in prop::sample::select(vec!["{% if %}", "{{ ", "{% for x in %}", "{% endfor %}", "{# open"]),
            render in prop::sample::select(vec![
                "{{ nope_variable }}",
                "{{ report.nope_attribute }}",
                "{{ findings | no_such_filter }}",
                "{% include 'other' %}",
            ]),
        ) {
            let project = scratch("tpl-target");
            fs::create_dir_all(project.0.join("src")).unwrap();
            fs::write(project.0.join("src/app.env"), "key = AKIAUJGBIHHF64QKOJDG\n").unwrap();
            let dir = scratch("tpl-files");
            let target = project.path("");
            let dest = dir.path("out.txt");
            for (name, text) in [
                ("syntax.tpl", format!("{before}{syntax}")),
                ("render.tpl", format!("{before}{render}")),
            ] {
                let tpl = dir.path(name);
                fs::write(&tpl, text).unwrap();
                let (code, out, err) = exec(&scan_args(&["--template", &tpl, "-o", &dest], &target));
                prop_assert_eq!(code, 2, "{}", err);
                prop_assert_eq!(out.as_str(), "");
                prop_assert!(err.contains(&tpl), "{}", err);
                prop_assert!(!Path::new(&dest).exists());
            }
            let missing = dir.path("missing.tpl");
            let (code, out, err) = exec(&scan_args(&["--template", &missing], &target));
            prop_assert_eq!((code, out.as_str()), (2, ""));
            prop_assert!(err.contains(&missing), "{}", err);

            let ok = dir.path("ok.tpl");
            fs::write(
                &ok,
                format!("{before}{{% for f in findings %}}{{{{ f.rule_id }}}}\n{{% endfor %}}n={{{{ findings | length }}}}"),
            )
            .unwrap();
            let (code, first, err) = exec(&scan_args(&["--template", &ok], &target));
            prop_assert_eq!(code, 1, "{}", err);
            prop_assert!(first.contains("n=1"), "{}", first);
            let (code, second, _) = exec(&scan_args(&["--template", &ok], &target));
            prop_assert_eq!(code, 1);
            prop_assert_eq!(first, second);
        }
    }
}

const BASE_ARGS: [&str; 4] = ["--no-cache", "--engines", "secrets", "--fail-on"];

fn scan_args<'a>(extra: &[&'a str], target: &'a str) -> Vec<&'a str> {
    let mut v = BASE_ARGS.to_vec();
    v.push("high");
    v.extend_from_slice(extra);
    v.push(target);
    v
}

#[test]
fn write_baseline_then_baseline_omits_findings_and_exit_code() {
    let p = project_with_key("baseline");
    let dest = Scratch::new("baseline-dest");
    let file = dest.path("baseline.json");
    let (code, _, err) = exec(&scan_args(&["--write-baseline", &file], &p.path("")));
    assert_eq!(code, 1, "{err}");
    let text = fs::read_to_string(&file).unwrap();
    let baseline = bellu_scan_finding::Baseline::parse(&text).unwrap();
    assert_eq!(baseline.len(), 1);
    assert!(!text.contains("AKIAUJGBIHHF64QKOJDG"));
    let (code, out, err) = exec(&scan_args(
        &["--baseline", &file, "--format", "json"],
        &p.path(""),
    ));
    assert_eq!(code, 0, "{err}");
    let report: serde_json::Value = serde_json::from_str(&out).unwrap();
    assert_eq!(report["findings"].as_array().unwrap().len(), 0);
    let codes: Vec<&str> = report["warnings"]
        .as_array()
        .unwrap()
        .iter()
        .map(|w| w["code"].as_str().unwrap())
        .collect();
    assert!(codes.contains(&"baseline_suppressed"), "{codes:?}");
}

#[test]
fn write_baseline_replaces_existing_content() {
    let p = project_with_key("baseline-replace");
    let dest = Scratch::new("baseline-replace-dest");
    let file = dest.path("b.json");
    fs::write(&file, "old").unwrap();
    let (code, _, err) = exec(&scan_args(&["--write-baseline", &file], &p.path("")));
    assert_eq!(code, 1, "{err}");
    assert!(fs::read_to_string(&file).unwrap().contains("stable_ids"));
}

#[test]
fn bad_baseline_exits_2_naming_the_file_and_runs_no_engine() {
    let p = project_with_key("baseline-bad");
    let dest = Scratch::new("baseline-bad-dest");
    let missing = dest.path("missing.json");
    let (code, out, err) = exec(&scan_args(&["--baseline", &missing], &p.path("")));
    assert_eq!((code, out.as_str()), (2, ""));
    assert!(err.contains(&missing), "{err}");
    let invalid = dest.path("invalid.json");
    fs::write(&invalid, r#"{"version":1,"stable_ids":["nope"]}"#).unwrap();
    let (code, out, err) = exec(&scan_args(&["--baseline", &invalid], &p.path("")));
    assert_eq!((code, out.as_str()), (2, ""));
    assert!(err.contains(&invalid), "{err}");
}

#[test]
fn unwritable_write_baseline_exits_2_naming_the_file() {
    let p = project_with_key("baseline-unwritable");
    let bad = "/nonexistent-bellu-dir/b.json";
    let (code, _, err) = exec(&scan_args(&["--write-baseline", bad], &p.path("")));
    assert_eq!(code, 2);
    assert!(err.contains(bad), "{err}");
}

#[test]
fn bad_vex_file_exits_2_naming_the_path_and_runs_no_engine() {
    let p = project_with_key("vex-bad");
    let missing = p.path("missing-vex.json");
    let (code, out, err) = exec(&scan_args(&["--vex", &missing], &p.path("")));
    assert_eq!((code, out.as_str()), (2, ""));
    assert!(err.contains(&missing), "{err}");
    let invalid = p.path("vex.json");
    fs::write(&invalid, r#"{"statements":[]}"#).unwrap();
    let (code, out, err) = exec(&scan_args(&["--vex", &invalid], &p.path("")));
    assert_eq!((code, out.as_str()), (2, ""));
    assert!(
        err.contains(&invalid) && err.contains("not an OpenVEX or CycloneDX"),
        "{err}"
    );
}

#[test]
fn valid_vex_file_does_not_change_non_vulnerability_findings() {
    let p = project_with_key("vex-ok");
    let vex = p.path("vex.json");
    fs::write(
        &vex,
        r#"{"@context":"https://openvex.dev/ns/v0.2.0","statements":[]}"#,
    )
    .unwrap();
    let (code, _, err) = exec(&scan_args(&["--vex", &vex], &p.path("")));
    assert_eq!(code, 1, "{err}");
}

#[test]
fn stream_writes_one_json_object_per_line_and_no_report() {
    let p = project_with_key("stream");
    let (code, out, err) = exec(&scan_args(&["--stream"], &p.path("")));
    assert_eq!(code, 1, "{err}");
    let lines: Vec<&str> = out.lines().collect();
    assert_eq!(lines.len(), 1, "{out}");
    let f: serde_json::Value = serde_json::from_str(lines[0]).unwrap();
    assert_eq!(f["rule_id"], "secrets.aws.access-key-id");
    assert!(!out.contains("AKIAUJGBIHHF64QKOJDG"));
}

#[test]
fn stream_with_output_writes_the_report_to_the_file() {
    let p = project_with_key("stream-output");
    let dest = Scratch::new("stream-output-dest");
    let file = dest.path("r.json");
    let (code, out, _) = exec(&scan_args(
        &["--stream", "--format", "json", "--output", &file],
        &p.path(""),
    ));
    assert_eq!(code, 1);
    assert_eq!(out.lines().count(), 1);
    let report: serde_json::Value =
        serde_json::from_str(&fs::read_to_string(&file).unwrap()).unwrap();
    assert_eq!(report["findings"].as_array().unwrap().len(), 1);
}
const SBOM_DOC: &str = r#"{"bomFormat":"CycloneDX","specVersion":"1.6","components":[
{"name":"left-pad","version":"1.3.0","purl":"pkg:npm/left-pad@1.3.0"}]}"#;
#[test]
fn sbom_import_without_target_scans_the_document_only() {
    let s = Scratch::new("sbom-only");
    fs::write(s.0.join("bom.json"), SBOM_DOC).unwrap();
    let bom = s.path("bom.json");
    let (code, out, err) = exec(&[
        "--sbom",
        &bom,
        "--offline",
        "--no-cache",
        "--format",
        "json",
    ]);
    assert_eq!(code, 0, "{out}{err}");
    assert!(out.contains("pkg:npm/left-pad@1.3.0"), "{out}");
    assert!(out.contains("sbom.package"), "{out}");
}
#[test]
fn sbom_import_replaces_lockfiles_unless_merged() {
    let s = Scratch::new("sbom-merge");
    fs::write(s.0.join("bom.json"), SBOM_DOC).unwrap();
    fs::write(s.0.join("requirements.txt"), "locked==1.0\n").unwrap();
    let (bom, dir) = (s.path("bom.json"), s.path(""));
    let base = [
        "--sbom",
        &bom,
        "--engines",
        "sbom",
        "--offline",
        "--no-cache",
        "--format",
        "json",
    ];
    let (code, out, err) = exec(&[&base[..], &[dir.as_str()]].concat());
    assert_eq!(code, 0, "{out}{err}");
    assert!(out.contains("left-pad") && !out.contains("locked"), "{out}");
    let (code, out, err) = exec(&[&base[..], &["--sbom-merge", dir.as_str()]].concat());
    assert_eq!(code, 0, "{out}{err}");
    assert!(out.contains("left-pad") && out.contains("locked"), "{out}");
}
#[test]
fn bad_sbom_exits_2_naming_the_file_and_runs_no_engine() {
    let s = Scratch::new("sbom-bad");
    fs::write(s.0.join("bad.json"), "{\"hello\": 1}").unwrap();
    for path in [s.path("bad.json"), s.path("missing.json")] {
        let (code, out, err) = exec(&["--sbom", &path, "--offline"]);
        assert_eq!(code, 2, "{out}{err}");
        assert!(err.contains(&path), "{err}");
        assert!(out.is_empty(), "{out}");
    }
}
#[test]
fn sbom_merge_needs_sbom() {
    let (code, _, err) = exec(&["--sbom-merge", "."]);
    assert_eq!(code, 2);
    assert!(err.contains("--sbom"), "{err}");
}

fn git_in(dir: &std::path::Path, args: &[&str]) {
    let st = std::process::Command::new("git")
        .current_dir(dir)
        .env("GIT_CONFIG_GLOBAL", "/dev/null")
        .env("GIT_CONFIG_NOSYSTEM", "1")
        .args(["-c", "user.name=T", "-c", "user.email=t@example.com"])
        .args([
            "-c",
            "commit.gpgsign=false",
            "-c",
            "init.defaultBranch=main",
        ])
        .args(args)
        .status()
        .unwrap();
    assert!(st.success(), "git {args:?}");
}

#[test]
fn git_history_outside_a_repository_exits_2_and_runs_no_engine() {
    let p = project_with_key("history-norepo");
    let (code, out, err) = exec(&scan_args(&["--git-history"], &p.path("")));
    assert_eq!(code, 2, "{out}{err}");
    assert!(err.contains("git repository"), "{err}");
    assert!(out.is_empty(), "{out}");
}

#[test]
fn git_history_reports_a_removed_secret_with_its_commit() {
    let p = project_with_key("history-removed");
    git_in(&p.0, &["init", "-q"]);
    git_in(&p.0, &["add", "-A"]);
    git_in(&p.0, &["commit", "-q", "-m", "add"]);
    fs::write(p.0.join("src/app.env"), "key = none\n").unwrap();
    git_in(&p.0, &["commit", "-q", "-am", "remove"]);
    let dir = p.path("");
    let args = scan_args(&["--git-history", "--format", "json"], &dir);
    let (code, out, err) = exec(&args);
    assert_eq!(code, 1, "{out}{err}");
    let report: serde_json::Value = serde_json::from_str(&out).unwrap();
    let found = report["findings"].as_array().unwrap();
    assert_eq!(found.len(), 1, "{out}");
    let d = &found[0]["details"];
    assert_eq!(found[0]["file"], "src/app.env");
    assert_eq!(d["commit"].as_str().map(str::len), Some(40));
    assert_eq!(d["author"], "T");
    assert!(!out.contains("AKIAUJGBIHHF64QKOJDG"));
}
#[test]
fn verify_secrets_offline_marks_unknown_and_omits_the_field_without_the_flag() {
    let p = project_with_key("verify-offline");
    let dir = p.path("");
    let args = scan_args(&["--verify-secrets", "--offline", "--format", "json"], &dir);
    let (code, out, err) = exec(&args);
    assert_eq!(code, 1, "{out}{err}");
    let report: serde_json::Value = serde_json::from_str(&out).unwrap();
    let found = report["findings"].as_array().unwrap();
    assert!(!found.is_empty(), "{out}");
    for f in found.iter().filter(|f| f["kind"] == "secret") {
        assert_eq!(f["details"]["verification"], "unknown", "{f}");
    }
    assert!(out.contains("verification_offline"), "{out}");
    let (_, out, _) = exec(&scan_args(&["--offline", "--format", "json"], &dir));
    assert!(!out.contains("\"verification\""), "{out}");
}
fn diff_repo(name: &str) -> Scratch {
    let p = Scratch::new(name);
    fs::write(p.0.join("old.env"), "key = AKIAUJGBIHHF64QKOJDG\n").unwrap();
    git_in(&p.0, &["init", "-q"]);
    git_in(&p.0, &["add", "-A"]);
    git_in(&p.0, &["commit", "-q", "-m", "base"]);
    p
}
#[test]
fn diff_scans_only_changed_files_and_staged_reads_the_index() {
    let p = diff_repo("diff-cli");
    let dir = p.path("");
    // The committed key is unchanged: --diff HEAD does not report it.
    let (code, out, err) = exec(&scan_args(&["--diff", "HEAD"], &dir));
    assert_eq!(code, 0, "{out}{err}");
    fs::write(p.0.join("new.env"), "key = AKIAUJGBIHHF64QKOJDG\n").unwrap();
    let args = scan_args(&["--diff", "HEAD", "--format", "json"], &dir);
    let (code, out, err) = exec(&args);
    assert_eq!(code, 1, "{out}{err}");
    let report: serde_json::Value = serde_json::from_str(&out).unwrap();
    let files: Vec<&str> = report["findings"]
        .as_array()
        .unwrap()
        .iter()
        .map(|f| f["file"].as_str().unwrap())
        .collect();
    assert_eq!(files, ["new.env"]);
    // Not staged yet: --staged finds nothing.
    let (code, out, err) = exec(&scan_args(&["--staged"], &dir));
    assert_eq!(code, 0, "{out}{err}");
    git_in(&p.0, &["add", "new.env"]);
    let (code, out, err) = exec(&scan_args(&["--staged"], &dir));
    assert_eq!(code, 1, "{out}{err}");
}
#[test]
fn diff_and_staged_usage_errors_exit_2() {
    let p = diff_repo("diff-cli-errors");
    let dir = p.path("");
    let (code, _, err) = exec(&scan_args(&["--diff", "HEAD", "--staged"], &dir));
    assert_eq!(code, 2);
    assert!(err.contains("--diff") && err.contains("--staged"), "{err}");
    let (code, out, err) = exec(&scan_args(&["--diff", "no-such-ref"], &dir));
    assert_eq!(code, 2, "{out}{err}");
    assert!(err.contains("no-such-ref"), "{err}");
    let (code, _, err) = exec(&scan_args(&["--diff=--output=/tmp/x"], &dir));
    assert_eq!(code, 2);
    assert!(err.contains("must not start with `-`"), "{err}");
    let plain = project_with_key("diff-cli-norepo");
    for flags in [&["--staged"][..], &["--diff", "HEAD"][..]] {
        let (code, out, err) = exec(&scan_args(flags, &plain.path("")));
        assert_eq!(code, 2, "{out}{err}");
        assert!(err.contains("git repository"), "{err}");
        assert!(out.is_empty(), "{out}");
    }
}
#[test]
fn incremental_with_no_cache_exits_2() {
    let p = project_with_key("incremental-nocache");
    let (code, _, err) = exec(&scan_args(&["--incremental"], &p.path("")));
    assert_eq!(code, 2);
    assert!(err.contains("--incremental"), "{err}");
}

/// The `entry` of one hook in `.pre-commit-hooks.yaml`, split into words.
fn hook_entry(id: &str) -> Vec<String> {
    let text = fs::read_to_string(concat!(
        env!("CARGO_MANIFEST_DIR"),
        "/../../.pre-commit-hooks.yaml"
    ))
    .unwrap();
    let mut in_hook = false;
    for line in text.lines() {
        if let Some(rest) = line.strip_prefix("- id:") {
            in_hook = rest.trim() == id;
        } else if in_hook && let Some(entry) = line.trim().strip_prefix("entry:") {
            return entry.split_whitespace().map(str::to_owned).collect();
        }
    }
    panic!("hook `{id}` has no entry");
}

#[test]
fn pre_commit_hook_entries_block_a_staged_secret_and_pass_a_clean_commit() {
    for (id, engines) in [
        ("bellu-scan", "secrets,code"),
        ("bellu-scan-secrets", "secrets"),
    ] {
        let entry = hook_entry(id);
        assert_eq!(entry[0], "bellu-scan");
        let want = ["--staged", "--engines", engines, "--fail-on", "high"];
        assert_eq!(entry[1..], want, "{id}");
        let p = Scratch::new(&format!("hook-{id}"));
        fs::write(p.0.join("clean.txt"), "hello\n").unwrap();
        git_in(&p.0, &["init", "-q"]);
        git_in(&p.0, &["add", "-A"]);
        git_in(&p.0, &["commit", "-q", "-m", "base"]);
        // The hook runs in the repository root with the flags of the entry and no target.
        let dir = p.path("");
        let run_hook = |extra: &[&str]| {
            let mut a: Vec<&str> = entry[1..].iter().map(String::as_str).collect();
            a.push("--no-cache");
            a.extend_from_slice(extra);
            a.push(&dir);
            exec(&a)
        };
        git_in(&p.0, &["add", "-A"]);
        let (code, out, err) = run_hook(&[]);
        assert_eq!(code, 0, "{id}: {out}{err}");
        fs::write(p.0.join("leak.env"), "key = AKIAUJGBIHHF64QKOJDG\n").unwrap();
        git_in(&p.0, &["add", "leak.env"]);
        let (code, out, err) = run_hook(&[]);
        assert_eq!(code, 1, "{id}: {out}{err}");
        assert!(out.contains("leak.env"), "{out}");
    }
}
const PRIVILEGED_POD: &str = "apiVersion: v1\nkind: Pod\nmetadata:\n  name: p\nspec:\n  containers:\n    - name: a\n      image: x:1\n      securityContext:\n        privileged: true\n";
fn project_with_pod(name: &str) -> Scratch {
    let s = Scratch::new(name);
    fs::write(s.0.join("pod.yaml"), PRIVILEGED_POD).unwrap();
    s
}
const IAC_ARGS: [&str; 4] = ["--no-cache", "--engines", "iac", "--format"];
#[test]
fn compliance_prints_pass_and_fail_per_control_after_the_output() {
    let p = project_with_pod("compliance-table");
    let target = p.path("");
    let mut args = IAC_ARGS.to_vec();
    args.extend(["json", "--compliance", "cis", &target]);
    let (_, out, err) = exec(&args);
    let (report, table) = out.split_once("\nCompliance: CIS\n").expect(&out);
    assert!(report.contains("\"CIS:K8S-5.2.1\""), "{err}");
    let row = table
        .lines()
        .find(|l| l.starts_with("K8S-5.2.1"))
        .expect(table);
    let cols: Vec<&str> = row.split_whitespace().collect();
    assert_eq!(cols, ["K8S-5.2.1", "0", "1"], "{table}");
    assert!(table.starts_with("CONTROL"), "{table}");
}
#[test]
fn compliance_table_goes_to_the_output_file_after_the_report() {
    let p = project_with_pod("compliance-file");
    let dest = Scratch::new("compliance-file-dest");
    let file = dest.path("out.json");
    let target = p.path("");
    let mut args = IAC_ARGS.to_vec();
    args.extend([
        "json",
        "--compliance",
        "pci-dss",
        "--output",
        &file,
        &target,
    ]);
    let (_, out, _) = exec(&args);
    assert!(out.is_empty(), "{out}");
    let text = fs::read_to_string(&file).unwrap();
    assert!(text.trim_start().starts_with('{'), "{text}");
    assert!(text.contains("\nCompliance: PCI-DSS\n"), "{text}");
}
#[test]
fn unknown_compliance_framework_exits_2_runs_no_engine_and_lists_values() {
    let p = project_with_pod("compliance-bad");
    let target = p.path("");
    let mut args = IAC_ARGS.to_vec();
    args.extend(["json", "--compliance", "hipaa", &target]);
    let (code, out, err) = exec(&args);
    assert_eq!(code, 2, "{err}");
    assert!(out.is_empty(), "{out}");
    assert!(err.contains("hipaa"), "{err}");
    assert!(err.contains("cis, nist-800-53, pci-dss, soc2"), "{err}");
}

#[test]
fn template_renders_findings_and_keeps_the_exit_code() {
    let p = project_with_key("template-ok");
    let t = Scratch::new("template-ok-dest");
    let tpl = t.path("t.tpl");
    fs::write(
        &tpl,
        "{% for f in findings %}{{ f.severity }} {{ f.rule_id }} {{ f.file }}\n{% endfor %}n={{ findings | length }}\n",
    )
    .unwrap();
    let (code, out, err) = exec(&scan_args(&["--template", &tpl], &p.path("")));
    assert_eq!(code, 1, "{err}");
    assert!(out.contains("src/app.env"), "{out}");
    assert!(out.contains("n=1"), "{out}");
    // `--output` takes the rendered text.
    let dest = t.path("out.txt");
    let (code, out, _) = exec(&scan_args(&["--template", &tpl, "-o", &dest], &p.path("")));
    assert_eq!((code, out.as_str()), (1, ""));
    assert!(fs::read_to_string(&dest).unwrap().contains("n=1"));
}

#[test]
fn bad_template_exits_2_naming_the_file_and_the_error() {
    let p = project_with_key("template-bad");
    let t = Scratch::new("template-bad-dest");
    // Missing file and syntax error fail before any Engine runs.
    let missing = t.path("missing.tpl");
    let (code, out, err) = exec(&scan_args(&["--template", &missing], &p.path("")));
    assert_eq!((code, out.as_str()), (2, ""));
    assert!(err.contains(&missing), "{err}");
    let syntax = t.path("syntax.tpl");
    fs::write(&syntax, "{% for x in %}").unwrap();
    let (code, out, err) = exec(&scan_args(&["--template", &syntax], &p.path("")));
    assert_eq!((code, out.as_str()), (2, ""));
    assert!(err.contains(&syntax) && err.contains("line 1"), "{err}");
    // A render-time failure writes nothing, also exits 2.
    let undef = t.path("undef.tpl");
    fs::write(&undef, "ok {{ no_such_variable }}").unwrap();
    let dest = t.path("out.txt");
    let (code, out, err) = exec(&scan_args(
        &["--template", &undef, "-o", &dest],
        &p.path(""),
    ));
    assert_eq!((code, out.as_str()), (2, ""));
    assert!(
        err.contains(&undef) && err.contains("no_such_variable"),
        "{err}"
    );
    assert!(!std::path::Path::new(&dest).exists());
}

#[test]
fn template_with_explicit_format_is_a_usage_error() {
    let p = project_with_key("template-format");
    let t = Scratch::new("template-format-dest");
    let tpl = t.path("t.tpl");
    fs::write(&tpl, "x").unwrap();
    let (code, out, _) = exec(&scan_args(
        &["--template", &tpl, "--format", "json"],
        &p.path(""),
    ));
    assert_eq!((code, out.as_str()), (2, ""));
}
#[test]
fn fix_suggestions_follow_the_table_or_go_to_stderr_for_other_formats() {
    let p = project_with_key("fix-suggestions");
    let (code, out, err) = exec(&scan_args(&["--fix-suggestions"], &p.path("")));
    assert_eq!(code, 1, "{err}");
    assert!(
        out.ends_with("Fix suggestions: no vulnerable packages.\n"),
        "{out}"
    );
    let (_, out, err) = exec(&scan_args(
        &["--fix-suggestions", "--format", "json"],
        &p.path(""),
    ));
    assert!(
        serde_json::from_str::<serde_json::Value>(&out).is_ok(),
        "{out}"
    );
    assert!(
        err.contains("Fix suggestions: no vulnerable packages."),
        "{err}"
    );
}
#[test]
fn reachability_flag_is_accepted() {
    let p = project_with_key("reachability");
    let (code, _, err) = exec(&scan_args(&["--reachability"], &p.path("")));
    assert_eq!(code, 1, "{err}");
}

const REQ_SHA256: &str = "af00b4c0a5034a34cb85a5e9c73fe3ea636cd65677e96a6311144af0cbc5e96f";
const REQ_SHA1: &str = "1e4793db133000232bf5e844a73eb4e1b4ea06a2";

fn hash_files_run(name: &str, format: &str) -> (i32, String, String) {
    let s = Scratch::new(name);
    fs::write(s.0.join("requirements.txt"), "foo==1.0\n").unwrap();
    fs::create_dir_all(s.0.join("sub")).unwrap();
    fs::write(s.0.join("sub/requirements.txt"), "other==2.0\n").unwrap();
    exec(&[
        "--engines",
        "sbom",
        "--offline",
        "--no-cache",
        "--hash-files",
        "--format",
        format,
        &s.path(""),
    ])
}

#[test]
fn hash_files_adds_file_components_to_cyclonedx() {
    let (code, out, err) = hash_files_run("hash-cdx", "cyclonedx");
    assert_eq!(code, 0, "{out}{err}");
    let doc: serde_json::Value = serde_json::from_str(&out).unwrap();
    let files: Vec<&serde_json::Value> = doc["components"]
        .as_array()
        .unwrap()
        .iter()
        .filter(|c| c["type"] == "file")
        .collect();
    assert_eq!(files.len(), 2, "{out}");
    assert_eq!(files[0]["name"], "requirements.txt");
    assert_eq!(files[0]["hashes"][0]["alg"], "SHA-256");
    assert_eq!(files[0]["hashes"][0]["content"], REQ_SHA256);
    assert_eq!(files[1]["name"], "sub/requirements.txt");
    // The packages are still listed once each.
    let libs = doc["components"]
        .as_array()
        .unwrap()
        .iter()
        .filter(|c| c["type"] == "library")
        .count();
    assert_eq!(libs, 2, "{out}");
}

#[test]
fn hash_files_adds_file_entries_to_spdx_json() {
    let (code, out, err) = hash_files_run("hash-spdx", "spdx-json");
    assert_eq!(code, 0, "{out}{err}");
    let doc: serde_json::Value = serde_json::from_str(&out).unwrap();
    let files = doc["files"].as_array().unwrap();
    assert_eq!(files.len(), 2, "{out}");
    assert_eq!(files[0]["fileName"], "./requirements.txt");
    let sums: Vec<(&str, &str)> = files[0]["checksums"]
        .as_array()
        .unwrap()
        .iter()
        .map(|c| {
            (
                c["algorithm"].as_str().unwrap(),
                c["checksumValue"].as_str().unwrap(),
            )
        })
        .collect();
    assert_eq!(sums, [("SHA1", REQ_SHA1), ("SHA256", REQ_SHA256)]);
    let contains = doc["relationships"]
        .as_array()
        .unwrap()
        .iter()
        .filter(|r| r["relationshipType"] == "CONTAINS")
        .count();
    assert_eq!(contains, 2, "{out}");
}

#[test]
fn without_hash_files_the_documents_have_no_file_entries() {
    let s = Scratch::new("hash-off");
    fs::write(s.0.join("requirements.txt"), "foo==1.0\n").unwrap();
    for format in ["cyclonedx", "spdx-json"] {
        let (code, out, err) = exec(&[
            "--engines",
            "sbom",
            "--offline",
            "--no-cache",
            "--format",
            format,
            &s.path(""),
        ]);
        assert_eq!(code, 0, "{err}");
        assert!(
            !out.contains("\"type\": \"file\"") && !out.contains("\"files\""),
            "{out}"
        );
    }
}

#[test]
fn hash_files_needs_a_supported_format_and_a_target() {
    let s = Scratch::new("hash-usage");
    fs::write(s.0.join("bom.json"), SBOM_DOC).unwrap();
    for args in [
        vec!["--hash-files", "--format", "json"],
        vec!["--hash-files", "--format", "cyclonedx-xml"],
        vec!["--hash-files"],
        vec!["--hash-files", "--format", "cyclonedx", "--stream"],
    ] {
        let dir = s.path("");
        let (code, out, err) = exec(&[&args[..], &[dir.as_str()]].concat());
        assert_eq!(code, 2, "{args:?}: {out}{err}");
        assert!(err.contains("--hash-files"), "{err}");
        assert!(out.is_empty(), "{out}");
    }
    let bom = s.path("bom.json");
    let (code, out, err) = exec(&[
        "--hash-files",
        "--format",
        "cyclonedx",
        "--sbom",
        &bom,
        "--offline",
    ]);
    assert_eq!(code, 2, "{out}{err}");
    assert!(err.contains("--hash-files") && out.is_empty(), "{err}");
}

const FLAG_OFF: &str = "def h(request):\n    SESSION_COOKIE_SECURE = False\n";
fn code_args<'a>(extra: &[&'a str], target: &'a str) -> Vec<&'a str> {
    let mut v = vec!["--no-cache", "--engines", "code", "--fail-on", "critical"];
    v.extend_from_slice(extra);
    v.push(target);
    v
}
#[test]
fn apply_fixes_is_off_by_default_and_the_finding_carries_the_fix() {
    let s = Scratch::new("fix-off");
    fs::write(s.0.join("settings.py"), FLAG_OFF).unwrap();
    let (code, out, err) = exec(&code_args(&["--format", "json"], &s.path("")));
    assert_eq!(code, 0, "{err}");
    assert_eq!(
        fs::read_to_string(s.0.join("settings.py")).unwrap(),
        FLAG_OFF
    );
    let v: serde_json::Value = serde_json::from_str(&out).unwrap();
    let f = &v["findings"][0]["details"]["fix"];
    assert_eq!(f["replacement"], "= True");
    assert_eq!(f["source_sha256"].as_str().unwrap().len(), 64);
}
#[test]
fn apply_fixes_rewrites_the_file_and_lists_it() {
    let s = Scratch::new("fix-on");
    fs::write(s.0.join("settings.py"), FLAG_OFF).unwrap();
    let (code, out, err) = exec(&code_args(&["--apply-fixes"], &s.path("")));
    assert_eq!(code, 0, "{err}");
    assert_eq!(
        fs::read_to_string(s.0.join("settings.py")).unwrap(),
        "def h(request):\n    SESSION_COOKIE_SECURE = True\n"
    );
    assert!(out.contains("Applied 1 fix(es) in 1 file(s)."), "{out}");
    assert!(out.contains("modified settings.py (1)"), "{out}");
    // The next scan finds nothing to fix.
    let (_, out, _) = exec(&code_args(
        &["--apply-fixes", "--format", "json"],
        &s.path(""),
    ));
    let v: serde_json::Value = serde_json::from_str(&out).unwrap();
    assert!(v["findings"].as_array().unwrap().is_empty(), "{out}");
}
#[test]
fn apply_fixes_machine_formats_keep_stdout_valid_and_list_files_on_stderr() {
    let s = Scratch::new("fix-json");
    fs::write(s.0.join("settings.py"), FLAG_OFF).unwrap();
    let (_, out, err) = exec(&code_args(
        &["--apply-fixes", "--format", "json"],
        &s.path(""),
    ));
    assert!(
        serde_json::from_str::<serde_json::Value>(&out).is_ok(),
        "{out}"
    );
    assert!(err.contains("modified settings.py (1)"), "{err}");
}
#[test]
fn apply_fixes_without_a_target_directory_is_a_usage_error() {
    let s = Scratch::new("fix-sbom");
    fs::write(
        s.0.join("doc.json"),
        r#"{"bomFormat":"CycloneDX","specVersion":"1.5","version":1,"components":[]}"#,
    )
    .unwrap();
    let (code, _, err) = exec(&["--apply-fixes", "--sbom", &s.path("doc.json")]);
    assert_eq!(code, 2, "{err}");
    assert!(err.contains("--apply-fixes"), "{err}");
}
const OVERLAP_SRC: &str = "x = outer(inner(1))\n";
/// A user rule that rewrites a call to `to`.
fn call_fix_rule(name: &str, callee: &str, to: &str) -> String {
    format!(
        "id: code.python.test-overlap-{name}\nlanguages: [python]\nmessage: call\nseverity: low\nauthor: t\nsource: bellu-code-team\npattern: {{\"call\": {{\"callee\": \"{callee}\"}}}}\nfix: \"{to}\"\nexamples:\n  positive: [\"x = {callee}(1)\\n\"]\n  negative: [\"x = 1\\n\"]\n  fixed:\n    - {{from: \"x = {callee}(1)\\n\", to: \"x = {to}\\n\"}}\n"
    )
}
#[test]
fn overlapping_fixes_apply_neither_and_warn_with_file_and_both_rules() {
    let s = Scratch::new("fix-overlap");
    fs::write(s.0.join("app.py"), OVERLAP_SRC).unwrap();
    let rules = Scratch::new("fix-overlap-rules");
    fs::write(
        rules.0.join("one.yml"),
        call_fix_rule("one", "outer", "outer(2)"),
    )
    .unwrap();
    fs::write(
        rules.0.join("two.yml"),
        call_fix_rule("two", "inner", "inner(3)"),
    )
    .unwrap();
    let (code, out, err) = exec(&code_args(
        &[
            "--apply-fixes",
            "--format",
            "json",
            "--rules-dir",
            &rules.path(""),
        ],
        &s.path(""),
    ));
    assert_eq!(code, 0, "{err}");
    assert_eq!(fs::read_to_string(s.0.join("app.py")).unwrap(), OVERLAP_SRC);
    let v: serde_json::Value = serde_json::from_str(&out).unwrap();
    let w = v["warnings"]
        .as_array()
        .unwrap()
        .iter()
        .find(|w| w["code"] == "fix_overlap")
        .unwrap_or_else(|| panic!("{out}"));
    let m = w["message"].as_str().unwrap();
    assert!(
        m.contains("app.py") && m.contains("test-overlap-one") && m.contains("test-overlap-two"),
        "{m}"
    );
    // One of them alone is applied.
    let (_, _, err) = exec(&code_args(
        &[
            "--apply-fixes",
            "--rules-dir",
            &rules.path(""),
            "--rules",
            "code.python.test-overlap-two",
        ],
        &s.path(""),
    ));
    assert!(err.is_empty(), "{err}");
    assert_eq!(
        fs::read_to_string(s.0.join("app.py")).unwrap(),
        "x = outer(inner(3))\n"
    );
}
#[cfg(unix)]
#[test]
fn apply_fixes_does_not_write_through_a_symbolic_link() {
    let s = Scratch::new("fix-link");
    let outside = Scratch::new("fix-link-outside");
    fs::write(outside.0.join("real.py"), FLAG_OFF).unwrap();
    std::os::unix::fs::symlink(outside.0.join("real.py"), s.0.join("settings.py")).unwrap();
    let (code, _, err) = exec(&code_args(&["--apply-fixes"], &s.path("")));
    assert_eq!(code, 0, "{err}");
    assert_eq!(
        fs::read_to_string(outside.0.join("real.py")).unwrap(),
        FLAG_OFF
    );
}
