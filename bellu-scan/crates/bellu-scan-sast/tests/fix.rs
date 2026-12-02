//! Fix templates (task 21.51, Req 21.5). Fixtures written by the Bellu Code team.
use bellu_scan_rules::{CheckOptions, Rule, SastRule, parse_yaml_rule};
use bellu_scan_sast::{render_fix, run_example};
use std::path::Path;

fn rule(langs: &str, pattern: &str, fix: &str) -> SastRule {
    let text = format!(
        "id: code.test.fix\nlanguages: [{langs}]\nmessage: found\nseverity: high\ncwe: [CWE-78]\nowasp: [A03:2021]\nauthor: t\nsource: bellu-code-team\n{fix}\npattern:\n{}\nexamples:\n  positive: ['x']\n  negative: ['y']\n",
        pattern
            .lines()
            .map(|l| format!("  {l}"))
            .collect::<Vec<_>>()
            .join("\n")
    );
    match parse_yaml_rule(
        &text,
        Path::new("rule.yml"),
        CheckOptions {
            require_examples: false,
        },
    ) {
        Ok(Rule::Sast(r)) => r,
        other => panic!("{other:?}\n{text}"),
    }
}
fn edits(r: &SastRule, src: &str) -> Vec<(String, usize, usize, String)> {
    run_example(r, src)
        .unwrap()
        .iter()
        .filter_map(|m| render_fix(r, m).map(|e| (m.text.clone(), e.start, e.end, e.replacement)))
        .collect()
}
fn template(t: &str) -> String {
    format!("fix: {t:?}")
}
fn regex(re: &str, repl: &str) -> String {
    format!("fix_regex: {{ regex: {re:?}, replacement: {repl:?} }}")
}
const CALL: &str = "call: { callee: \"os.system\", args: { positional: [\"$CMD\"] } }";
#[test]
fn template_fills_bound_metavariables_over_the_whole_match() {
    let r = rule(
        "python",
        CALL,
        &template("subprocess.run($CMD, shell=False)"),
    );
    let src = "import os\nos.system(cmd)\n";
    assert_eq!(
        edits(&r, src),
        vec![(
            "os.system(cmd)".into(),
            10,
            24,
            "subprocess.run(cmd, shell=False)".into()
        )]
    );
}
#[test]
fn bound_text_that_contains_a_metavariable_name_is_not_substituted_again() {
    let r = rule("python", CALL, &template("run($CMD, $CMD)"));
    let e = edits(&r, "import os\nos.system(\"$CMD\")\n");
    assert_eq!(e[0].3, "run(\"$CMD\", \"$CMD\")");
}
#[test]
fn rule_without_fix_gives_no_edit_and_finding_has_no_fix_field() {
    let r = rule("python", CALL, "");
    assert!(edits(&r, "import os\nos.system(cmd)\n").is_empty());
}
#[test]
fn fix_regex_changes_only_the_part_it_matches() {
    let r = rule(
        "java",
        "method: { name: setSecure, args: { positional: [\"false\"] } }",
        &regex("\\(\\s*false\\s*\\)", "(true)"),
    );
    let src = "class A { void f() { c.setSecure( false ); } }";
    let e = edits(&r, src);
    assert_eq!(e.len(), 1);
    let (_, start, end, new) = &e[0];
    assert_eq!(&src[*start..*end], "( false )");
    assert_eq!(new, "(true)");
}
#[test]
fn fix_regex_expands_capture_groups_and_finds_nothing_when_regex_misses() {
    let p = "assign: { target: \"X\", value: { metavar: \"$V\" } }";
    let r = rule("python", p, &regex("(=\\s*)False$", "${1}True"));
    assert_eq!(edits(&r, "X = False\n")[0].3, "= True");
    let r = rule("python", p, &regex("(=\\s*)False$", "${1}True"));
    assert!(edits(&r, "X = 1\n").is_empty());
}
#[test]
fn bad_fix_definitions_are_load_errors() {
    let load = |extra: &str| {
        let text = format!(
            "id: code.test.fix\nlanguages: [python]\nmessage: found\nseverity: high\ncwe: [CWE-78]\nowasp: [A03:2021]\nauthor: t\nsource: bellu-code-team\n{extra}\npattern:\n  call: {{ callee: \"os.system\", args: {{ positional: [\"$CMD\"] }} }}\nexamples:\n  positive: ['x']\n  negative: ['y']\n"
        );
        parse_yaml_rule(
            &text,
            Path::new("rule.yml"),
            CheckOptions {
                require_examples: false,
            },
        )
        .map(|_| ())
        .map_err(|e| {
            e.iter()
                .map(|x| x.to_string())
                .collect::<Vec<_>>()
                .join("; ")
        })
    };
    assert!(load("fix: \"run($CMD)\"").is_ok());
    let e = load("fix: \"run($OTHER)\"").unwrap_err();
    assert!(e.contains("$OTHER"), "{e}");
    let e = load("fix: \"a\"\nfix_regex: { regex: \"a\", replacement: \"b\" }").unwrap_err();
    assert!(e.contains("either `fix` or `fix_regex`"), "{e}");
    let e = load("fix_regex: { regex: \"(a)\", replacement: \"${2}\" }").unwrap_err();
    assert!(e.contains("capture group"), "{e}");
    let e = load("fix_regex: { regex: \"(\", replacement: \"b\" }").unwrap_err();
    assert!(!e.is_empty());
}
