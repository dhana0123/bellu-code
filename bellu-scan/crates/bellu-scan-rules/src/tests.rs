//! Loader, validation and selection tests. Edge-case fixtures are written by
//! the Bellu Code team (reference check in ~/scanner-ref/notes/rules.md).

use std::collections::BTreeSet;
use std::fs;
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicUsize, Ordering};

use bellu_scan_finding::{Engine, Kind, Severity};

use crate::*;

/// A temporary folder removed on drop.
struct TempDir(PathBuf);

impl TempDir {
    fn new() -> Self {
        static N: AtomicUsize = AtomicUsize::new(0);
        let p = std::env::temp_dir().join(format!(
            "bellu-scan-rules-test-{}-{}",
            std::process::id(),
            N.fetch_add(1, Ordering::Relaxed)
        ));
        let _ = fs::remove_dir_all(&p);
        fs::create_dir_all(&p).unwrap();
        TempDir(p)
    }

    fn write(&self, rel: &str, text: &str) -> PathBuf {
        let p = self.0.join(rel);
        fs::create_dir_all(p.parent().unwrap()).unwrap();
        fs::write(&p, text).unwrap();
        p
    }
}

impl Drop for TempDir {
    fn drop(&mut self) {
        let _ = fs::remove_dir_all(&self.0);
    }
}

const SECRET: &str = "\
id: secrets.test.token
title: Test token
severity: high
author: tester
source: bellu-code-team
keywords: [tst_]
regex: '\\b(tst_[a-z0-9]{12})\\b'
secret_group: 1
entropy: 3.0
tags: [CWE-798]
allowlist:
  paths: ['**/fixtures/**']
  stopwords: [dummy]
  regexes: ['tst_0{12}']
examples:
  positive: ['k = tst_a8f3k2m9q1z7']
  negative: ['k = tst_short']
";

const PATTERN: &str = "\
id: code.python.test-eval
languages: [python]
message: eval called with $ARG
severity: medium
cwe: [CWE-95]
owasp: [A03:2021]
author: tester
source: bellu-code-team
pattern:
  all:
    - call: { callee: eval, args: { positional: [ $ARG ] } }
    - not: { call: { callee: eval, args: { positional: [ { literal: string } ] } } }
examples:
  positive: ['eval(x)']
  negative: ['eval(\"1\")']
";

fn parse(text: &str) -> Result<Rule, Vec<RuleError>> {
    parse_yaml_rule(text, Path::new("r.yml"), CheckOptions::default())
}

fn one_err(text: &str) -> RuleError {
    let mut e = parse(text).expect_err("rule should be invalid");
    assert_eq!(e.len(), 1, "{e:?}");
    e.remove(0)
}

#[test]
fn builtin_pack_loads_with_version_and_all_kinds() {
    let pack = RulePack::builtin().unwrap_or_else(|e| panic!("{e}"));
    let v = pack.version();
    assert_eq!(v, rule_pack_version());
    let parts: Vec<&str> = v.split('.').collect();
    assert_eq!(parts.len(), 3, "{v}");
    assert_eq!(parts[0].len(), 4, "{v}");
    let ids: Vec<&str> = pack.rules().iter().map(|r| r.meta.id.as_str()).collect();
    let mut sorted = ids.clone();
    sorted.sort();
    assert_eq!(ids, sorted, "rules are sorted by ID");
    let engines: BTreeSet<Engine> = pack.rules().iter().map(|r| r.meta.engine).collect();
    assert!(engines.is_superset(&[Engine::Secrets, Engine::Code, Engine::Iac].into()));
    for r in pack.rules() {
        assert_eq!(r.origin, Origin::Builtin);
        assert!(r.path.starts_with("rules"), "{}", r.path.display());
        assert_eq!(r.meta.source, RULE_SOURCE);
        assert!(!r.meta.author.is_empty());
    }
    let rego = pack.get("iac.k8s.privileged-container").expect("rego rule");
    let Rule::Rego(g) = &rego.rule else {
        panic!("not rego")
    };
    assert_eq!(g.fail_fixtures.len(), 1);
    assert_eq!(g.pass_fixtures.len(), 1);
    assert_eq!(rego.meta.kind, Kind::Misconfiguration);
    assert!(pack.get("secrets.generic.url-password").is_some());
    assert!(pack.get("nope.nope").is_none());
}

#[test]
fn builtin_secret_positive_examples_match_their_regex() {
    let pack = RulePack::builtin().unwrap();
    for r in pack.rules() {
        if let Rule::Secrets(s) = &r.rule {
            let Some(re) = s.regex.as_ref().map(|r| r.compile()) else {
                continue;
            };
            for p in &s.examples.positive {
                assert!(re.is_match(p), "{}: {p}", s.id);
            }
        }
    }
}

#[test]
fn canonical_yaml_round_trips_and_is_stable() {
    let pack = RulePack::builtin().unwrap();
    let mut texts: Vec<(String, String)> = pack
        .rules()
        .iter()
        .filter_map(|r| r.rule.to_canonical_yaml().map(|y| (r.meta.id.clone(), y)))
        .collect();
    for t in [SECRET, PATTERN] {
        let r = parse(t).unwrap();
        texts.push((r.id().to_owned(), r.to_canonical_yaml().unwrap()));
    }
    assert!(texts.len() >= 6);
    for (id, yaml) in texts {
        let back = parse(&yaml).unwrap_or_else(|e| panic!("{id}: {e:?}\n{yaml}"));
        assert_eq!(back.to_canonical_yaml().unwrap(), yaml, "{id}");
        let orig = pack
            .get(&id)
            .map(|r| r.rule.clone())
            .unwrap_or_else(|| back.clone());
        assert_eq!(back, orig, "{id}");
    }
    // Keys come out sorted.
    let y = parse(SECRET).unwrap().to_canonical_yaml().unwrap();
    let top: Vec<&str> = y
        .lines()
        .filter(|l| !l.starts_with([' ', '-']))
        .map(|l| l.split(':').next().unwrap())
        .collect();
    let mut sorted = top.clone();
    sorted.sort();
    assert_eq!(top, sorted);
}

#[test]
fn valid_rules_parse() {
    let Rule::Secrets(s) = parse(SECRET).unwrap() else {
        panic!()
    };
    assert_eq!(s.severity, Severity::High);
    assert_eq!(s.regex.as_ref().unwrap().groups(), 1);
    let Rule::Sast(p) = parse(PATTERN).unwrap() else {
        panic!()
    };
    assert_eq!(p.languages, [Language::Python]);
    assert!(p.pattern.unwrap().bound_metavars().contains("$ARG"));
}

#[test]
fn unknown_key_is_located() {
    let t = SECRET.replace("entropy: 3.0", "entropy: 3.0\nentropie: 4");
    let e = one_err(&t);
    assert_eq!(e.kind, RuleErrorKind::UnknownKey);
    assert_eq!(e.key.as_deref(), Some("entropie"));
    assert_eq!(e.line, Some(10));
    assert_eq!(e.rule_id.as_deref(), Some("secrets.test.token"));
    let nested = SECRET.replace("  stopwords: [dummy]", "  stopword: [dummy]");
    let e = one_err(&nested);
    assert_eq!(e.kind, RuleErrorKind::UnknownKey);
    assert_eq!(e.key.as_deref(), Some("allowlist.stopword"));
    let pat = PATTERN.replace("callee: eval, args", "callee: eval, argz");
    assert_eq!(one_err(&pat).kind, RuleErrorKind::UnknownKey);
}

#[test]
fn bad_regex_names_rule_key_and_line() {
    let t = SECRET.replace("(tst_[a-z0-9]{12})", "(tst_[a-z0-9{12}");
    let e = one_err(&t);
    assert_eq!(e.kind, RuleErrorKind::InvalidRegex);
    assert_eq!(e.key.as_deref(), Some("regex"));
    assert_eq!(e.line, Some(7));
    assert_eq!(e.rule_id.as_deref(), Some("secrets.test.token"));
    let shown = e.to_string();
    assert!(shown.starts_with("r.yml:7:"), "{shown}");
    assert!(shown.contains("secrets.test.token"), "{shown}");

    let t = SECRET.replace("'tst_0{12}'", "'tst_(0'");
    let e = one_err(&t);
    assert_eq!(e.kind, RuleErrorKind::InvalidRegex);
    assert_eq!(e.key.as_deref(), Some("allowlist.regexes[0]"));
    assert_eq!(e.line, Some(14));
}

#[test]
fn huge_regex_is_rejected() {
    let t = SECRET.replace("(tst_[a-z0-9]{12})", "((\\w{50}){50}){20}");
    let e = one_err(&t);
    assert_eq!(e.kind, RuleErrorKind::InvalidRegex);
    let long = format!("'{}'", "a".repeat(MAX_REGEX_LEN + 1));
    let t = SECRET.replace("'\\b(tst_[a-z0-9]{12})\\b'", &long);
    assert_eq!(one_err(&t).kind, RuleErrorKind::InvalidRegex);
}

#[test]
fn empty_keywords_and_bad_values() {
    let e = one_err(&SECRET.replace("keywords: [tst_]", "keywords: []"));
    assert_eq!(
        (e.kind, e.key.as_deref()),
        (RuleErrorKind::InvalidValue, Some("keywords"))
    );
    let e = one_err(&SECRET.replace("keywords: [tst_]", "keywords: ['']"));
    assert_eq!(e.kind, RuleErrorKind::InvalidValue);
    let e = one_err(&SECRET.replace("entropy: 3.0", "entropy: 9.5"));
    assert_eq!(
        (e.kind, e.key.as_deref()),
        (RuleErrorKind::InvalidValue, Some("entropy"))
    );
    let e = one_err(&SECRET.replace("secret_group: 1", "secret_group: 2"));
    assert_eq!(
        (e.kind, e.key.as_deref(), e.line),
        (RuleErrorKind::InvalidValue, Some("secret_group"), Some(8))
    );
    let e = one_err(&SECRET.replace("'**/fixtures/**'", "'a/[b'"));
    assert_eq!(e.key.as_deref(), Some("allowlist.paths[0]"));
    let e = one_err(&PATTERN.replace("CWE-95", "95"));
    assert_eq!(e.key.as_deref(), Some("cwe[0]"));
}

#[test]
fn invalid_severity_lists_valid_values() {
    let e = one_err(&SECRET.replace("severity: high", "severity: HIGH"));
    assert_eq!(e.kind, RuleErrorKind::InvalidSeverity);
    assert_eq!(e.line, Some(3));
    assert!(
        e.message.contains("critical, high, medium, low, info"),
        "{}",
        e.message
    );
}

#[test]
fn missing_required_field() {
    let e = one_err(&SECRET.replace("regex: '\\b(tst_[a-z0-9]{12})\\b'\n", ""));
    assert_eq!(
        (e.kind, e.key.as_deref()),
        (RuleErrorKind::MissingField, Some("regex"))
    );
    assert_eq!(e.rule_id.as_deref(), Some("secrets.test.token"));
    let e = one_err(&SECRET.replace("id: secrets.test.token\n", ""));
    assert_eq!(
        (e.kind, e.key.as_deref()),
        (RuleErrorKind::MissingField, Some("id"))
    );
    let e = one_err(
        &PATTERN
            .replace("pattern:", "patterns:")
            .replace("  all:", "  xall:"),
    );
    assert_eq!(e.kind, RuleErrorKind::UnknownKey);
}

#[test]
fn missing_provenance_names_the_rule() {
    let t = SECRET
        .replace("author: tester\n", "")
        .replace("source: bellu-code-team\n", "");
    let errs = parse(&t).unwrap_err();
    assert_eq!(errs.len(), 2, "{errs:?}");
    for e in &errs {
        assert_eq!(e.kind, RuleErrorKind::MissingProvenance);
        assert_eq!(e.rule_id.as_deref(), Some("secrets.test.token"));
    }
    let e = one_err(&SECRET.replace("source: bellu-code-team", "source: semgrep-registry"));
    assert_eq!(
        (e.kind, e.line),
        (RuleErrorKind::MissingProvenance, Some(5))
    );
}

#[test]
fn examples_are_required_unless_the_harness_checks_them() {
    let t = SECRET.replace("  positive: ['k = tst_a8f3k2m9q1z7']\n", "");
    let e = one_err(&t);
    assert_eq!(
        (e.kind, e.key.as_deref()),
        (RuleErrorKind::MissingExample, Some("examples"))
    );
    let opts = CheckOptions {
        require_examples: false,
    };
    assert!(parse_yaml_rule(&t, Path::new("r.yml"), opts).is_ok());
}

#[test]
fn unsupported_language_names_rule_and_language() {
    let e = one_err(&PATTERN.replace("languages: [python]", "languages: [python, cobol]"));
    assert_eq!(e.kind, RuleErrorKind::UnsupportedLanguage);
    assert_eq!(e.rule_id.as_deref(), Some("code.python.test-eval"));
    assert!(e.message.contains("cobol"), "{}", e.message);
    assert_eq!(e.key.as_deref(), Some("languages[1]"));
}

const GENERIC: &str = "id: code.generic.curl-sh
languages: [generic]
message: remote script piped into a shell
severity: medium
author: t
source: bellu-code-team
files: ['*.sh']
generic:
  regex: 'curl[^|]*[|]\\s*sh'
examples:
  positive: ['curl x | sh']
  negative: ['curl x']
";

#[test]
fn generic_rule_needs_file_globs_and_names_the_rule() {
    assert!(matches!(parse(GENERIC), Ok(Rule::Sast(r)) if r.is_generic()));
    let e = one_err(&GENERIC.replace("files: ['*.sh']\n", ""));
    assert_eq!(e.kind, RuleErrorKind::MissingField);
    assert_eq!(e.rule_id.as_deref(), Some("code.generic.curl-sh"));
    assert_eq!(e.key.as_deref(), Some("files"));
    assert!(e.message.contains("code.generic.curl-sh"), "{}", e.message);
    let e = one_err(&GENERIC.replace("files: ['*.sh']", "files: []"));
    assert_eq!(e.key.as_deref(), Some("files"));
}

#[test]
fn generic_rule_shape_is_checked() {
    let e = one_err(&GENERIC.replace("[generic]", "[generic, python]"));
    assert_eq!(e.key.as_deref(), Some("languages"));
    let e = one_err(&GENERIC.replace("generic:\n  regex: 'curl[^|]*[|]\\s*sh'\n", ""));
    assert_eq!(e.key.as_deref(), Some("generic"));
    let e = one_err(&GENERIC.replace("files: ['*.sh']", "files: ['[']"));
    assert_eq!(e.kind, RuleErrorKind::InvalidValue);
    let e = one_err(&PATTERN.replace("pattern:", "files: ['*.py']\npattern:"));
    assert_eq!(e.key.as_deref(), Some("files"));
}

#[test]
fn generic_rule_round_trips_and_globs_match_at_any_depth() {
    let rule = parse(GENERIC).unwrap();
    let yaml = rule.to_canonical_yaml().unwrap();
    let again = parse(&yaml).unwrap_or_else(|e| panic!("{e:?}\n{yaml}"));
    assert_eq!(rule, again);
    let Rule::Sast(r) = rule else {
        panic!("not a SAST rule")
    };
    let set = r.file_globs().unwrap();
    assert!(set.is_match("run.sh") && set.is_match("a/b/run.sh") && !set.is_match("run.py"));
}

#[test]
fn pattern_structure_and_metavariable_consistency() {
    // Metavariable in the message bound only inside `not`.
    let t = PATTERN
        .replace("positional: [ $ARG ]", "positional: [ x ]")
        .replace(
            "positional: [ { literal: string } ]",
            "positional: [ $ARG ]",
        );
    let e = one_err(&t);
    assert_eq!(
        (e.kind, e.key.as_deref()),
        (RuleErrorKind::InvalidPattern, Some("message"))
    );
    assert!(e.message.contains("$ARG"));
    // `all` with negative branches only.
    let t = "\
id: code.python.only-not
languages: [python]
message: m
severity: low
author: a
source: bellu-code-team
pattern:
  all:
    - not: { call: { callee: eval } }
examples: { positive: [x], negative: [y] }
";
    assert_eq!(one_err(t).kind, RuleErrorKind::InvalidPattern);
    // `not` directly under `any`.
    let t = t
        .replace("  all:", "  any:")
        .replace("    - not:", "    - call: { callee: exec }\n    - not:");
    assert_eq!(one_err(&t).kind, RuleErrorKind::InvalidPattern);
    // Bad metavariable and bad name.
    let t = PATTERN
        .replace("[ $ARG ]", "[ { metavar: $arg } ]")
        .replace("with $ARG", "with x");
    assert_eq!(one_err(&t).kind, RuleErrorKind::InvalidPattern);
    let t = PATTERN.replace(
        "callee: eval, args: { positional: [ $ARG",
        "callee: 'e..v', args: { positional: [ $ARG",
    );
    assert_eq!(one_err(&t).kind, RuleErrorKind::InvalidPattern);
    // Unknown node kind and unquoted non-string argument text.
    let e = one_err(&PATTERN.replace(
        "- call: { callee: eval, args",
        "- calls: { callee: eval, args",
    ));
    assert_eq!((e.kind, e.line), (RuleErrorKind::UnknownKey, Some(11)));
    assert!(e.message.contains("calls"), "{}", e.message);
    let t = PATTERN.replace("[ $ARG ]", "[ $ARG, True ]");
    assert_eq!(one_err(&t).kind, RuleErrorKind::InvalidPattern);
    // Neither pattern nor taint.
    let t = PATTERN.split("pattern:").next().unwrap().to_owned()
        + "examples: { positive: [x], negative: [y] }\n";
    assert_eq!(one_err(&t).kind, RuleErrorKind::MissingField);
}

#[test]
fn taint_spec_checks() {
    let base = "\
id: code.javascript.t
languages: [javascript]
message: m
severity: high
author: a
source: bellu-code-team
taint:
  sources: [ { attribute: req.query } ]
  sinks: [ { call: eval, arg: 0 } ]
  propagators: [ { method: concat, from: arg, to: receiver } ]
examples: { positive: [x], negative: [y] }
";
    assert!(parse(base).is_ok());
    let two = base.replace("{ call: eval, arg: 0 }", "{ call: eval, method: run }");
    assert_eq!(one_err(&two).kind, RuleErrorKind::InvalidPattern);
    let arg = base.replace(
        "{ attribute: req.query }",
        "{ attribute: req.query, arg: 1 }",
    );
    assert_eq!(one_err(&arg).kind, RuleErrorKind::InvalidPattern);
    let empty = base.replace("sinks: [ { call: eval, arg: 0 } ]", "sinks: []");
    assert_eq!(one_err(&empty).kind, RuleErrorKind::InvalidPattern);
    let same = base.replace("from: arg, to: receiver", "from: receiver, to: receiver");
    assert_eq!(one_err(&same).kind, RuleErrorKind::InvalidPattern);
    // `arg` to `arg` is allowed: C out-parameters such as `strcpy(dst, src)`.
    assert!(parse(&base.replace("to: receiver", "to: arg")).is_ok());
}

#[test]
fn rule_id_names_the_engine() {
    let e = one_err(&SECRET.replace("id: secrets.test.token", "id: tokens.test"));
    assert_eq!(
        (e.kind, e.key.as_deref(), e.line),
        (RuleErrorKind::InvalidValue, Some("id"), Some(1))
    );
    let e = one_err(&SECRET.replace("id: secrets.test.token", "id: Secrets.Test"));
    assert_eq!(e.kind, RuleErrorKind::InvalidValue);
    let e = one_err(&SECRET.replace("id: secrets.test.token", "id: iac.test.token"));
    assert!(e.message.contains("Rego"), "{}", e.message);
    assert_eq!(check_id("crypto.java.weak-hash"), Ok(Engine::Crypto));
    assert_eq!(check_id("ai.python.prompt-injection"), Ok(Engine::Ai));
}

#[test]
fn yaml_syntax_errors_are_located() {
    let e = one_err("id: secrets.a.b\ntitle: [unclosed\n");
    assert_eq!(e.kind, RuleErrorKind::InvalidYaml);
    assert!(e.line.is_some());
    let e = one_err("id: secrets.a.b\nid: secrets.a.c\n");
    assert_eq!(
        (e.kind, e.key.as_deref()),
        (RuleErrorKind::InvalidYaml, Some("id"))
    );
    let e = one_err("- id: secrets.a.b\n");
    assert_eq!(e.kind, RuleErrorKind::InvalidValue);
}

#[test]
fn user_dir_loads_rules_and_fixtures() {
    let dir = TempDir::new();
    dir.write("secrets/token.yml", SECRET);
    dir.write("python/eval.yaml", PATTERN);
    let rego = builtin_files()
        .iter()
        .find(|(p, _)| p.ends_with("kubernetes/privileged-container.rego"))
        .unwrap()
        .1
        .replace("iac.k8s.privileged-container", "iac.k8s.user-copy");
    dir.write("k8s/user-copy.rego", &rego);
    dir.write("k8s/user-copy.fail.yaml", "kind: Pod\n");
    dir.write("k8s/user-copy.pass.json", "{}\n");
    dir.write("README.md", "not a rule\n");
    dir.write(".hidden/bad.yml", "garbage: [");
    let opts = LoadOptions {
        user_dir: Some(dir.0.clone()),
        ..LoadOptions::default()
    };
    let pack = RulePack::load(&opts).unwrap_or_else(|e| panic!("{e}"));
    let user: Vec<&str> = pack
        .rules()
        .iter()
        .filter(|r| r.origin == Origin::User)
        .map(|r| r.meta.id.as_str())
        .collect();
    assert_eq!(
        user,
        [
            "code.python.test-eval",
            "iac.k8s.user-copy",
            "secrets.test.token"
        ]
    );
    let Rule::Rego(g) = &pack.get("iac.k8s.user-copy").unwrap().rule else {
        panic!()
    };
    assert_eq!((g.fail_fixtures.len(), g.pass_fixtures.len()), (1, 1));

    let only_user = LoadOptions {
        skip_builtin: true,
        ..opts
    };
    assert_eq!(RulePack::load(&only_user).unwrap().rules().len(), 3);
}

#[test]
fn duplicate_ids_across_builtin_and_user_files() {
    let dir = TempDir::new();
    let builtin = builtin_files()
        .iter()
        .find(|(p, _)| p.ends_with("url-password.yml"))
        .unwrap()
        .1;
    let user = dir.write("mine/url.yml", builtin);
    let errs = RulePack::load(&LoadOptions {
        user_dir: Some(dir.0.clone()),
        ..LoadOptions::default()
    })
    .unwrap_err();
    assert_eq!(errs.len(), 1, "{errs}");
    let e = &errs.0[0];
    assert_eq!(e.kind, RuleErrorKind::DuplicateId);
    assert_eq!(e.path, user);
    assert_eq!(e.rule_id.as_deref(), Some("secrets.generic.url-password"));
    assert!(
        e.message.contains("rules/secrets/url-password.yml"),
        "{}",
        e.message
    );
    assert!(e.line.is_some());

    // Two user files with one ID.
    let dir = TempDir::new();
    dir.write("a.yml", SECRET);
    dir.write("b/c.yml", SECRET);
    let errs = RulePack::load(&LoadOptions {
        skip_builtin: true,
        user_dir: Some(dir.0.clone()),
        ..LoadOptions::default()
    })
    .unwrap_err();
    assert_eq!(errs.0[0].kind, RuleErrorKind::DuplicateId);
    assert!(errs.0[0].path.ends_with("b/c.yml"));
}

#[test]
fn rego_without_metadata_and_bad_user_dirs() {
    let dir = TempDir::new();
    let p = dir.write("plain.rego", "package x\n\ndeny contains 1 if { true }\n");
    let errs = RulePack::load(&LoadOptions {
        skip_builtin: true,
        user_dir: Some(dir.0.clone()),
        ..LoadOptions::default()
    })
    .unwrap_err();
    assert_eq!(errs.0[0].kind, RuleErrorKind::MissingMetadata);
    assert_eq!(errs.0[0].path, p);

    let missing = dir.0.join("does-not-exist");
    let errs = RulePack::load(&LoadOptions {
        user_dir: Some(missing.clone()),
        ..LoadOptions::default()
    })
    .unwrap_err();
    assert_eq!(
        (errs.0[0].kind, &errs.0[0].path),
        (RuleErrorKind::Io, &missing)
    );
}

#[test]
fn rego_provenance_and_engine_checks() {
    let dir = TempDir::new();
    let base = builtin_files()
        .iter()
        .find(|(p, _)| p.ends_with("kubernetes/privileged-container.rego"))
        .unwrap()
        .1;
    dir.write(
        "a.rego",
        &base
            .replace("#   author: bellu-scan-maintainers\n", "")
            .replace("privileged-container", "a"),
    );
    dir.write(
        "b.rego",
        &base.replace("iac.k8s.privileged-container", "secrets.k8s.b"),
    );
    let errs = RulePack::load(&LoadOptions {
        skip_builtin: true,
        user_dir: Some(dir.0.clone()),
        ..LoadOptions::default()
    })
    .unwrap_err();
    let kinds: Vec<_> = errs.iter().map(|e| (e.kind, e.key.clone())).collect();
    assert_eq!(
        kinds,
        [
            (
                RuleErrorKind::MissingProvenance,
                Some("custom.author".to_owned())
            ),
            (RuleErrorKind::InvalidValue, Some("custom.id".to_owned())),
        ]
    );
    assert_eq!(errs.0[0].rule_id.as_deref(), Some("iac.k8s.a"));
}

#[test]
fn errors_from_several_files_are_all_reported() {
    let dir = TempDir::new();
    dir.write(
        "a.yml",
        &SECRET.replace("severity: high", "severity: urgent"),
    );
    dir.write("b.yml", &PATTERN.replace("[python]", "[cobol]"));
    let errs = RulePack::load(&LoadOptions {
        skip_builtin: true,
        user_dir: Some(dir.0.clone()),
        ..LoadOptions::default()
    })
    .unwrap_err();
    let kinds: Vec<_> = errs.iter().map(|e| e.kind).collect();
    assert_eq!(
        kinds,
        [
            RuleErrorKind::InvalidSeverity,
            RuleErrorKind::UnsupportedLanguage
        ]
    );
}

fn ids<'a>(v: &[&'a LoadedRule]) -> Vec<&'a str> {
    v.iter().map(|r| r.meta.id.as_str()).collect()
}

#[test]
fn selection_by_id_tag_engine_language() {
    let pack = RulePack::builtin().unwrap();
    let all = ids(&pack.select(&Selection::default()).unwrap());
    assert_eq!(all.len(), pack.rules().len());

    let a = "secrets.generic.url-password".to_owned();
    let b = "code.python.subprocess-shell-true".to_owned();
    let sel = Selection {
        enable: vec![a.clone(), b.clone()],
        ..Selection::default()
    };
    assert_eq!(ids(&pack.select(&sel).unwrap()), [b.as_str(), a.as_str()]);
    // Same ID in both lists is excluded.
    let sel = Selection {
        enable: vec![a.clone(), b.clone()],
        disable: vec![a.clone()],
        ..Selection::default()
    };
    assert_eq!(ids(&pack.select(&sel).unwrap()), [b.as_str()]);
    let sel = Selection {
        disable: vec![a.clone()],
        ..Selection::default()
    };
    assert_eq!(pack.select(&sel).unwrap().len(), all.len() - 1);
    // Unknown IDs in either list.
    let sel = Selection {
        enable: vec!["secrets.no.such".into()],
        disable: vec!["code.no.such".into(), a.clone()],
        ..Selection::default()
    };
    assert_eq!(
        pack.select(&sel).unwrap_err().unknown,
        ["code.no.such".to_owned(), "secrets.no.such".to_owned()]
    );

    let by_tag = Selection {
        tags: vec!["CWE-78".into()],
        ..Selection::default()
    };
    let got = ids(&pack.select(&by_tag).unwrap());
    assert!(got.contains(&b.as_str()));
    assert!(got.iter().all(|id| id.starts_with("code.")), "{got:?}");

    let by_engine = Selection {
        engines: Some([Engine::Secrets].into()),
        ..Selection::default()
    };
    let got = pack.select(&by_engine).unwrap();
    assert!(!got.is_empty() && got.iter().all(|r| r.meta.engine == Engine::Secrets));

    let by_lang = Selection {
        languages: Some([Language::Javascript].into()),
        ..Selection::default()
    };
    let got = ids(&pack.select(&by_lang).unwrap());
    assert!(got.contains(&"code.javascript.express-sqli"));
    assert!(!got.contains(&b.as_str()));
    assert!(
        got.contains(&a.as_str()),
        "rules without languages are kept"
    );
}

fn check_meta(id: &str, engine: Engine, cwe: &str) -> RuleMeta {
    RuleMeta {
        id: id.into(),
        title: Some("t".into()),
        message: "m".into(),
        severity: Severity::Low,
        cwe: vec![cwe.into()],
        owasp: Vec::new(),
        tags: Vec::new(),
        languages: Vec::new(),
        author: "a".into(),
        source: RULE_SOURCE.into(),
        resolution: None,
        engine,
        kind: Kind::Code,
    }
}
#[test]
fn registered_checks_are_known_ids_for_selection() {
    let mut pack = RulePack::builtin().unwrap();
    let sel = Selection {
        disable: vec!["crypto.x509.weak".into()],
        ..Selection::default()
    };
    assert!(pack.select(&sel).is_err(), "unknown before registration");
    let a = check_meta("crypto.x509.weak", Engine::Crypto, "CWE-328");
    let b = check_meta("ai.inventory", Engine::Ai, "CWE-1");
    pack.register_checks([a.clone(), b.clone()]).unwrap();
    assert_eq!(pack.checks().len(), 2);
    assert_eq!(pack.checks()[0].id, "ai.inventory", "sorted by ID");
    assert!(pack.is_known_id("ai.inventory"));
    // Selection by ID works and leaves rule-file rules alone.
    assert_eq!(
        pack.select(&sel).unwrap().len(),
        pack.rules().len(),
        "a check ID is not a rule file"
    );
    let on = pack.select_checks(&sel).unwrap();
    assert_eq!(on.len(), 1);
    assert_eq!(on[0].id, "ai.inventory");
    let only = Selection {
        enable: vec!["crypto.x509.weak".into()],
        ..Selection::default()
    };
    assert_eq!(pack.select_checks(&only).unwrap()[0].id, "crypto.x509.weak");
    assert_eq!(pack.select_checks(&only).unwrap().len(), 1);
    let by_tag = Selection {
        tags: vec!["CWE-328".into()],
        ..Selection::default()
    };
    assert_eq!(pack.select_checks(&by_tag).unwrap().len(), 1);
    let by_engine = Selection {
        engines: Some([Engine::Ai].into()),
        ..Selection::default()
    };
    assert_eq!(
        pack.select_checks(&by_engine).unwrap()[0].id,
        "ai.inventory"
    );
    // Still unknown IDs are rejected.
    let bad = Selection {
        enable: vec!["ai.nope".into()],
        ..Selection::default()
    };
    assert_eq!(pack.select_checks(&bad).unwrap_err().unknown, ["ai.nope"]);
    // Same metadata twice is accepted; different metadata under one ID is not.
    pack.register_checks([a]).unwrap();
    assert_eq!(pack.checks().len(), 2);
    let changed = check_meta("ai.inventory", Engine::Ai, "CWE-2");
    assert!(pack.register_checks([changed]).is_err());
}
#[test]
fn register_checks_rejects_bad_ids_and_rule_file_ids() {
    let mut pack = RulePack::builtin().unwrap();
    let rule_id = pack.rules()[0].meta.id.clone();
    let engine = pack.rules()[0].meta.engine;
    assert!(
        pack.register_checks([check_meta(&rule_id, engine, "CWE-1")])
            .is_err()
    );
    assert!(
        pack.register_checks([check_meta("Bad ID", Engine::Ai, "CWE-1")])
            .is_err()
    );
    assert!(
        pack.register_checks([check_meta("ai.x", Engine::Crypto, "CWE-1")])
            .is_err(),
        "ID prefix must match the Engine"
    );
    // A rejected batch registers nothing.
    let r = pack.register_checks([
        check_meta("ai.ok", Engine::Ai, "CWE-1"),
        check_meta("bad", Engine::Ai, "CWE-1"),
    ]);
    assert!(r.is_err());
    assert!(pack.checks().is_empty());
}

const PATH_ONLY: &str = "id: secrets.t.keyfile
title: Key file
severity: high
author: t
source: bellu-code-team
file_paths: ['**/id_rsa']
examples:
  positive: ['a/id_rsa']
  negative: ['a/id_rsa.pub']
";

#[test]
fn path_only_and_composite_rules_parse_and_round_trip() {
    let r = parse(PATH_ONLY).unwrap();
    let again = parse(&r.to_canonical_yaml().unwrap()).unwrap();
    assert_eq!(r, again);
    let c = SECRET.replace(
        "secret_group: 1",
        "secret_group: 1\nrequires:\n  - rule: secrets.t.other\n    within_lines: 3",
    );
    let r = parse(&c).unwrap();
    assert_eq!(parse(&r.to_canonical_yaml().unwrap()).unwrap(), r);
}

#[test]
fn path_only_and_composite_rules_are_checked() {
    let both = PATH_ONLY.replace("file_paths", "keywords: [a]\nregex: 'a(b)'\nfile_paths");
    let e = one_err(&both);
    assert_eq!(e.key.as_deref(), Some("file_paths"));
    let none = PATH_ONLY.replace("file_paths: ['**/id_rsa']\n", "");
    let e = one_err(&none);
    assert_eq!(
        (e.kind, e.key.as_deref()),
        (RuleErrorKind::MissingField, Some("regex"))
    );
    let with_entropy = PATH_ONLY.replace("file_paths", "entropy: 3.0\nfile_paths");
    assert_eq!(one_err(&with_entropy).key.as_deref(), Some("entropy"));
    let missing_kw = SECRET.replace("keywords: [tst_]\n", "");
    assert_eq!(one_err(&missing_kw).key.as_deref(), Some("keywords"));
    let id = SECRET.lines().find_map(|l| l.strip_prefix("id: ")).unwrap();
    let selfref = SECRET.replace(
        "secret_group: 1",
        &format!("secret_group: 1\nrequires:\n  - rule: {id}"),
    );
    assert_eq!(one_err(&selfref).key.as_deref(), Some("requires"));
}

#[test]
fn allowlist_commits_are_hex_ids_in_lower_case() {
    let ok = SECRET.replace(
        "  stopwords: [dummy]",
        "  stopwords: [dummy]\n  commits: ['ABCDEF1234567']",
    );
    let Rule::Secrets(r) = parse(&ok).expect("valid rule") else {
        panic!("not a secrets rule");
    };
    assert_eq!(r.allowlist.commits, vec!["abcdef1234567".to_owned()]);
    for bad in ["abc", "not-a-commit-id", "zzzzzzzz"] {
        let t = SECRET.replace(
            "  stopwords: [dummy]",
            &format!("  stopwords: [dummy]\n  commits: ['{bad}']"),
        );
        assert_eq!(one_err(&t).kind, RuleErrorKind::InvalidValue, "{bad}");
    }
}

// ---- Framework_Models (task 21.25, Req 18.11, 18.12) ----

const MODEL: &str = "\
framework: demo
languages: [python]
author: tester
source: bellu-code-team
sources:
  - match: { attribute: \"req.data\" }
sinks:
  - cwe: [CWE-79]
    match: { call: \"emit\", arg: 0 }
sanitizers:
  - cwe: [CWE-79]
    match: { call: \"clean\" }
";

fn taint_rule(id: &str, cwe: &str, frameworks: &str) -> String {
    format!(
        "id: {id}\nlanguages: [python]\nmessage: m\nseverity: high\ncwe: [{cwe}]\nowasp: [A03:2021]\nauthor: tester\nsource: bellu-code-team\ntaint:\n  frameworks: [{frameworks}]\n  sources: [ {{ call: \"input\" }} ]\n  sinks: [ {{ call: \"eval\" }} ]\nexamples:\n  positive: ['x']\n  negative: ['y']\n"
    )
}

fn load_user(files: &[(&str, &str)]) -> Result<RulePack, RuleErrors> {
    let dir = TempDir::new();
    for (rel, text) in files {
        dir.write(rel, text);
    }
    RulePack::load(&LoadOptions {
        skip_builtin: true,
        user_dir: Some(dir.0.clone()),
        ..LoadOptions::default()
    })
}

#[test]
fn framework_model_loads_and_expands_by_class() {
    let pack = load_user(&[
        ("frameworks/demo.yml", MODEL),
        (
            "a/xss.yml",
            &taint_rule("code.python.t-xss", "CWE-79", "demo"),
        ),
        (
            "a/sqli.yml",
            &taint_rule("code.python.t-sqli", "CWE-89", "demo"),
        ),
    ])
    .unwrap_or_else(|e| panic!("{e}"));
    assert_eq!(pack.frameworks().len(), 1);
    assert_eq!(
        pack.framework("demo").unwrap().model.languages,
        [Language::Python]
    );
    let get = |id: &str| match &pack.get(id).unwrap().rule {
        Rule::Sast(r) => pack.expand(r),
        _ => panic!(),
    };
    let sizes = |r: &SastRule| {
        let t = r.taint.as_ref().unwrap();
        (t.sources.len(), t.sinks.len(), t.sanitizers.len())
    };
    // Unscoped source for both; sink and sanitizer only for CWE-79.
    assert_eq!(sizes(&get("code.python.t-xss")), (2, 2, 1));
    assert_eq!(sizes(&get("code.python.t-sqli")), (2, 1, 0));
}

#[test]
fn framework_model_detected_by_key_outside_a_frameworks_folder() {
    let pack = load_user(&[("models/demo.yml", MODEL)]).unwrap_or_else(|e| panic!("{e}"));
    assert!(pack.framework("demo").is_some());
    assert!(pack.rules().is_empty());
}

#[test]
fn invalid_framework_models_name_file_key_and_line() {
    let cases: &[(&str, String, &str, Option<&str>)] = &[
        (
            "unknown key",
            MODEL.replace("sources:", "source_list:"),
            "unknown key",
            Some("source_list"),
        ),
        (
            "sink without a class",
            MODEL.replace(
                "  - cwe: [CWE-79]\n    match: { call: \"emit\", arg: 0 }",
                "  - match: { call: \"emit\", arg: 0 }",
            ),
            "invalid value",
            Some("sinks"),
        ),
        (
            "no entries",
            "framework: demo\nlanguages: [python]\nauthor: t\nsource: bellu-code-team\n".to_owned(),
            "missing field",
            Some("sources"),
        ),
        (
            "bad matcher",
            MODEL.replace(
                "attribute: \"req.data\"",
                "attribute: \"req.data\", call: \"x\"",
            ),
            "invalid pattern",
            None,
        ),
        (
            "no provenance",
            MODEL.replace("source: bellu-code-team\n", ""),
            "missing provenance",
            Some("source"),
        ),
        (
            "bad language",
            MODEL.replace("[python]", "[cobol]"),
            "unsupported language",
            None,
        ),
        (
            "bad name",
            MODEL.replace("framework: demo", "framework: Demo"),
            "invalid value",
            Some("framework"),
        ),
        ("not YAML", "framework: [".to_owned(), "invalid YAML", None),
    ];
    for (what, text, kind, key) in cases {
        let errs = load_user(&[("frameworks/demo.yml", text)]).unwrap_err();
        let e = &errs.0[0];
        assert!(e.path.ends_with("frameworks/demo.yml"), "{what}: {e}");
        assert_eq!(e.kind.as_str(), *kind, "{what}: {e}");
        if let Some(k) = key {
            assert_eq!(e.key.as_deref(), Some(*k), "{what}: {e}");
        }
        assert!(e.line.is_some(), "{what}: {e}");
    }
}

#[test]
fn rules_must_name_defined_matching_frameworks() {
    // Unknown framework.
    let errs = load_user(&[("a.yml", &taint_rule("code.python.t", "CWE-79", "nope"))]).unwrap_err();
    assert_eq!(errs.0[0].key.as_deref(), Some("taint.frameworks"));
    assert!(errs.0[0].message.contains("nope"), "{}", errs.0[0]);
    // Model has no language in common with the rule.
    let ruby = MODEL.replace("[python]", "[ruby]");
    let errs = load_user(&[
        ("frameworks/demo.yml", &ruby),
        ("a.yml", &taint_rule("code.python.t", "CWE-79", "demo")),
    ])
    .unwrap_err();
    assert!(errs.0[0].message.contains("language"), "{}", errs.0[0]);
    // Only `code.` rules read models.
    let errs = load_user(&[
        ("frameworks/demo.yml", MODEL),
        ("a.yml", &taint_rule("crypto.python.t", "CWE-79", "demo")),
    ])
    .unwrap_err();
    assert!(errs.0[0].message.contains("code."), "{}", errs.0[0]);
    // Bad name or a repeated name is a schema error.
    for bad in ["Demo", "demo, demo"] {
        assert!(load_user(&[("a.yml", &taint_rule("code.python.t", "CWE-79", bad))]).is_err());
    }
}

#[test]
fn duplicate_framework_names_are_errors() {
    let errs = load_user(&[("frameworks/a.yml", MODEL), ("frameworks/b.yml", MODEL)]).unwrap_err();
    assert_eq!(errs.len(), 1, "{errs}");
    assert_eq!(errs.0[0].kind, RuleErrorKind::DuplicateId);
    assert!(errs.0[0].message.contains("a.yml"), "{}", errs.0[0]);
}

#[test]
fn builtin_pack_has_the_seven_framework_models() {
    let pack = RulePack::builtin().unwrap_or_else(|e| panic!("{e}"));
    let names: Vec<&str> = pack
        .frameworks()
        .iter()
        .map(|f| f.model.framework.as_str())
        .collect();
    assert_eq!(
        names,
        [
            "aspnet", "django", "express", "fastapi", "flask", "rails", "spring"
        ]
    );
}

#[test]
fn conditions_parse_and_round_trip() {
    let text = PATTERN.replace(
        "examples:",
        "conditions:\n  - metavariable_regex: { var: \"$ARG\", regex: \"^a\" }\n  - metavariable: { var: \"$ARG\", op: \">=\", value: 1.5 }\nexamples:",
    );
    let rule = parse_yaml_rule(&text, Path::new("c.yml"), CheckOptions::default())
        .unwrap_or_else(|e| panic!("{e:?}"));
    let Rule::Sast(r) = &rule else { panic!() };
    assert_eq!(r.conditions.len(), 2);
    let canon = rule.to_canonical_yaml().unwrap();
    let again = parse_yaml_rule(&canon, Path::new("c.yml"), CheckOptions::default()).unwrap();
    assert_eq!(again, rule);
}
