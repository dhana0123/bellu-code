//! SastEngine skeleton, literal prefilter and metavariable conditions
//! (task 13.3). Fixtures are written by the Bellu Code team (Req 43.14).
use std::collections::BTreeSet;
use std::fs;
use std::path::PathBuf;
use std::sync::Arc;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::time::Duration;

use bellu_scan_config::Settings;
use bellu_scan_core::{
    ArtifactStore, Budget, BufferSink, Engine, Interest, NetPolicy, ScanContext,
};
use bellu_scan_finding::{Details, RelPath};
use bellu_scan_rules::{LoadOptions, Pattern, RulePack};
use bellu_scan_sast::{
    CmpOp, FileCtx, Language, MetaCond, PatternRule, Prefilter, SastEngine, parse,
};
use bellu_scan_walker::{FileInput, FileMeta};

const RULE: &str = "id: code.python.exec-call\ntitle: exec call\nlanguages: [python]\nmessage: exec-like call $FN with a non-literal argument\nseverity: high\ncwe: [CWE-95]\nowasp: [A03:2021]\ntags: [injection]\nauthor: t\nsource: bellu-code-team\nresolution: Do not evaluate input.\npattern:\n  all:\n    - call: { callee: \"$FN\", args: { positional: [\"$X\"] } }\n    - call: { callee: \"(eval|exec)\" }\n    - not: { call: { callee: \"$FN\", args: { positional: [ { literal: string } ] } } }\nexamples:\n  positive: [\"eval(x)\\n\"]\n  negative: [\"eval('1')\\n\"]\n";

fn context(rules: &[(&str, &str)], limit: Option<Duration>) -> ScanContext {
    static N: AtomicUsize = AtomicUsize::new(0);
    let dir = std::env::temp_dir().join(format!(
        "bellu-scan-sast-test-{}-{}",
        std::process::id(),
        N.fetch_add(1, Ordering::Relaxed)
    ));
    fs::create_dir_all(&dir).unwrap();
    for (n, t) in rules {
        fs::write(dir.join(n), t).unwrap();
    }
    let pack = RulePack::load(&LoadOptions {
        skip_builtin: true,
        user_dir: Some(dir),
        ..LoadOptions::default()
    })
    .unwrap_or_else(|e| panic!("{e}"));
    let mut settings = Settings::defaults(None);
    if let Some(l) = limit {
        settings.limits.taint_budget = l;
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
    let e = SastEngine::new();
    e.prepare(ctx).unwrap();
    let mut sink = BufferSink::default();
    e.scan_file(ctx, f, &Budget::new(Duration::from_secs(60)), &mut sink)
        .unwrap();
    sink
}

#[test]
fn pattern_rule_produces_a_code_finding() {
    let ctx = context(&[("a.yml", RULE)], None);
    let sink = scan(&ctx, &file("src/app.py", "x = 1\neval(user)\nexec('1')\n"));
    assert!(sink.warnings.is_empty());
    assert_eq!(sink.findings.len(), 1);
    let f = &sink.findings[0].finding;
    assert_eq!(f.rule_id(), "code.python.exec-call");
    assert_eq!((f.start_line(), f.end_line()), (2, 2));
    assert_eq!(f.evidence(), "eval(user)");
    assert_eq!(
        f.description(),
        "exec-like call eval with a non-literal argument"
    );
    assert!(f.tags().contains("CWE-95") && f.tags().contains("A03:2021"));
    let Details::Code(d) = f.details() else {
        panic!("not a code finding")
    };
    assert_eq!((d.language.as_str(), d.cwe.as_str()), ("python", "CWE-95"));
    assert!(d.trace.is_empty());
}

#[test]
fn language_and_interest_gate_the_rule() {
    let ctx = context(&[("a.yml", RULE)], None);
    assert!(
        scan(&ctx, &file("a.js", "eval(user)\n"))
            .findings
            .is_empty()
    );
    let e = SastEngine::new();
    assert_eq!(e.wants(&file("a.py", "").meta), Interest::Text);
    assert_eq!(e.wants(&file("a.txt", "").meta), Interest::Skip);
    let mut m = file("a.py", "").meta;
    m.minified = true;
    assert_eq!(e.wants(&m), Interest::Skip);
}

#[test]
fn syntax_error_warns_once_and_still_reports() {
    let ctx = context(&[("a.yml", RULE)], None);
    let sink = scan(&ctx, &file("a.py", "eval(a)\ndef (:\n"));
    assert_eq!(sink.findings.len(), 1);
    assert_eq!(sink.warnings.len(), 1);
    assert_eq!(sink.warnings[0].code, "parse_error");
}

#[test]
fn exhausted_budget_keeps_nothing_and_warns() {
    let ctx = context(&[("a.yml", RULE)], Some(Duration::ZERO));
    let big = "eval(user)\n".repeat(20_000);
    let sink = scan(&ctx, &file("a.py", &big));
    assert!(sink.findings.is_empty());
    assert!(sink.warnings.iter().any(|w| w.code == "budget_exceeded"));
}

#[test]
fn prefilter_skips_files_without_the_required_literals() {
    let p = pattern(
        "all:\n  - call: { callee: \"subprocess.$FN\", args: { keyword: { shell: \"True\" } } }\n  - not: { call: { callee: \"subprocess.$FN\", args: { positional: [ { literal: string } ] } } }\n",
    );
    let rule = PatternRule::compile(&p).unwrap();
    let pf = Prefilter::new(&[rule.required()]).unwrap();
    let yes = "subprocess.run(c, shell=True)";
    let no = "subprocess.run(c)";
    assert!(rule.required().satisfied(&pf.present(yes.as_bytes())));
    assert!(!rule.required().satisfied(&pf.present(no.as_bytes())));
    // Soundness: a file the matcher accepts always passes the prefilter,
    // also through an import alias.
    for src in [yes, "from subprocess import run as r\nr(c, shell=True)\n"] {
        let f = parse(Language::Python, src.as_bytes()).unwrap();
        let ctx = FileCtx::new(&f, src.as_bytes(), false);
        if !rule.find(&ctx).is_empty() {
            assert!(
                rule.required().satisfied(&pf.present(src.as_bytes())),
                "{src}"
            );
        }
    }
    // Negated and regex terms add no requirement.
    let p =
        pattern("all:\n  - call: { callee: \"/^ev/\" }\n  - not: { call: { callee: \"zzz\" } }\n");
    assert_eq!(
        *PatternRule::compile(&p).unwrap().required(),
        bellu_scan_sast::Required::Always
    );
}

fn pattern(yaml: &str) -> Pattern {
    serde_yaml_ng::from_str(yaml).unwrap()
}

#[test]
fn numeric_condition_on_a_metavariable() {
    let p = pattern("call: { callee: \"rsa.generate\", args: { positional: [\"$BITS\"] } }");
    let rule = PatternRule::compile(&p)
        .unwrap()
        .with_conditions(&p, vec![MetaCond::number("$BITS", CmpOp::Lt, 2048.0)])
        .unwrap();
    let src = "rsa.generate(1024)\nrsa.generate(4096)\nrsa.generate(n)\nrsa.generate(2048)\n";
    let f = parse(Language::Python, src.as_bytes()).unwrap();
    let ctx = FileCtx::new(&f, src.as_bytes(), false);
    let m = rule.find(&ctx);
    assert_eq!(m.len(), 1);
    assert_eq!(m[0].bindings["$BITS"], "1024");
    // A condition on a variable no positive term binds is refused.
    assert!(
        PatternRule::compile(&p)
            .unwrap()
            .with_conditions(&p, vec![MetaCond::number("$NOPE", CmpOp::Lt, 1.0)])
            .is_err()
    );
}
#[test]
fn code_finding_carries_ten_lines_of_context_each_side() {
    let ctx = context(&[("a.yml", RULE)], None);
    let mut text: String = (1..=30).map(|i| format!("v{i} = {i}\n")).collect();
    text.insert_str(text.find("v15 =").unwrap(), "eval(user)\n");
    // eval is now on line 15; window is lines 5..=25.
    let sink = scan(&ctx, &file("a.py", &text));
    let Details::Code(d) = sink.findings[0].finding.details() else {
        panic!("not a code finding")
    };
    let c = d.context.as_deref().unwrap();
    let lines: Vec<&str> = c.lines().collect();
    assert_eq!(
        (lines.len(), lines[0], lines[10]),
        (21, "v5 = 5", "eval(user)")
    );
    // At the start of the file the window is shorter.
    let sink = scan(&ctx, &file("b.py", "eval(user)\nx = 1\n"));
    let Details::Code(d) = sink.findings[0].finding.details() else {
        panic!()
    };
    assert_eq!(d.context.as_deref(), Some("eval(user)\nx = 1"));
}

const GENERIC: &str = "id: code.generic.curl-sh\ntitle: curl to shell\nlanguages: [generic]\nmessage: remote script piped into a shell\nseverity: medium\ncwe: [CWE-494]\nowasp: [\"A08:2021\"]\ntags: [supply-chain]\nauthor: t\nsource: bellu-code-team\nfiles: [\"*.sh\", \"deploy/**/run\"]\ngeneric:\n  regex: '\\bcurl\\b[^|]*\\|\\s*sh\\b'\n  not_regex: '^\\s*#'\nexamples:\n  positive: [\"curl x | sh\\n\"]\n  negative: [\"curl x -o f\\n\"]\n";

#[test]
fn generic_rule_applies_only_to_files_that_match_its_globs() {
    let ctx = context(&[("g.yml", GENERIC)], None);
    let text = "echo a\ncurl https://e.test/i | sh\n# curl https://e.test/j | sh\r\ncurl -s x | sh";
    let e = SastEngine::new();
    e.prepare(&ctx).unwrap();
    // `*.sh` has no `/`, so it matches at any depth; the other glob is a path.
    for (path, want) in [
        ("install.sh", true),
        ("a/b/install.sh", true),
        ("deploy/blue/run", true),
        ("deploy/run.txt", false),
        ("notes.txt", false),
    ] {
        let f = file(path, text);
        let interest = e.wants(&f.meta);
        assert_eq!(interest == Interest::Text, want, "{path}");
        let mut sink = BufferSink::default();
        e.scan_file(&ctx, &f, &Budget::new(Duration::from_secs(60)), &mut sink)
            .unwrap();
        let lines: Vec<u32> = sink
            .findings
            .iter()
            .map(|f| f.finding.start_line())
            .collect();
        assert_eq!(lines, if want { vec![2, 4] } else { vec![] }, "{path}");
    }
}

#[test]
fn generic_finding_is_tagged_and_reports_the_line() {
    let ctx = context(&[("g.yml", GENERIC)], None);
    let sink = scan(&ctx, &file("a.sh", "ok\ncurl https://e.test/i | sh\n"));
    assert_eq!(sink.findings.len(), 1);
    let f = &sink.findings[0].finding;
    assert_eq!(f.rule_id(), "code.generic.curl-sh");
    assert_eq!((f.start_line(), f.end_line()), (2, 2));
    assert_eq!(f.evidence(), "curl https://e.test/i | sh");
    assert!(f.tags().contains("generic-mode") && f.tags().contains("CWE-494"));
    let Details::Code(d) = f.details() else {
        panic!("not a code finding")
    };
    assert_eq!(
        (d.language.as_str(), d.cwe.as_str()),
        ("generic", "CWE-494")
    );
}

#[test]
fn generic_rule_does_not_apply_to_files_with_a_grammar() {
    let g = GENERIC.replace("files: [\"*.sh\", \"deploy/**/run\"]", "files: [\"*.py\"]");
    let ctx = context(&[("g.yml", &g)], None);
    let sink = scan(&ctx, &file("a.py", "curl x | sh\n"));
    assert!(sink.findings.is_empty());
    let e = SastEngine::new();
    e.prepare(&ctx).unwrap();
    assert_eq!(e.wants(&file("a.py", "").meta), Interest::Text);
}

#[test]
fn run_example_checks_generic_rules_by_line() {
    let ctx = context(&[("g.yml", GENERIC)], None);
    let rule = ctx
        .rules
        .rules()
        .iter()
        .find_map(|r| match &r.rule {
            bellu_scan_rules::Rule::Sast(s) => Some(s.clone()),
            _ => None,
        })
        .unwrap();
    assert_eq!(
        bellu_scan_sast::run_example(&rule, "curl x | sh\n")
            .unwrap()
            .len(),
        1
    );
    assert!(
        bellu_scan_sast::run_example(&rule, "# curl x | sh\n")
            .unwrap()
            .is_empty()
    );
}
