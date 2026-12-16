//! Task 21.25: metavariable conditions in rule files, import-alias
//! resolution across languages (Req 18.10) and Framework_Models (Req 18.11).
//! Fixtures are written by the Bellu Code team (Req 43.14); rules go through
//! the real YAML loader and the real built-in Rule_Pack.
use std::path::Path;

use bellu_scan_rules::{CheckOptions, Rule, RulePack, SastRule, parse_yaml_rule};
use bellu_scan_sast::run_example;

const HEAD: &str = "message: \"found $X\"\nseverity: high\ncwe: [CWE-79]\nowasp: [A03:2021]\nauthor: t\nsource: bellu-code-team\n";

fn parse(text: &str) -> Result<SastRule, String> {
    match parse_yaml_rule(
        text,
        Path::new("rule.yml"),
        CheckOptions {
            require_examples: false,
        },
    ) {
        Ok(Rule::Sast(r)) => Ok(r),
        Ok(_) => Err("not a SAST rule".into()),
        Err(e) => Err(e
            .iter()
            .map(|e| e.to_string())
            .collect::<Vec<_>>()
            .join("\n")),
    }
}

fn pattern_rule(lang: &str, body: &str) -> SastRule {
    let head = if body.contains("$X") {
        HEAD.to_owned()
    } else {
        HEAD.replace(" $X", "")
    };
    let text = format!("id: code.test.rule\nlanguages: [{lang}]\n{head}{body}");
    parse(&text).unwrap_or_else(|e| panic!("{e}\n{text}"))
}

fn hits(r: &SastRule, src: &str) -> usize {
    run_example(r, src)
        .unwrap_or_else(|e| panic!("{e:?}"))
        .len()
}

// ---- conditions ----

const BITS: &str = "\
pattern:
  call: { callee: \"gen_key\", args: { positional: [\"$X\"] } }
conditions:
  - metavariable: { var: \"$X\", op: \"<\", value: 2048 }
";

#[test]
fn numeric_condition_filters_matches() {
    let r = pattern_rule("python", BITS);
    assert_eq!(hits(&r, "gen_key(1024)\n"), 1);
    assert_eq!(hits(&r, "gen_key(2048)\n"), 0);
    assert_eq!(hits(&r, "gen_key(4096)\n"), 0);
    // Not a number: never matches, so an unresolved size gives no finding.
    assert_eq!(hits(&r, "gen_key(size)\n"), 0);
}

#[test]
fn regex_condition_filters_matches() {
    let r = pattern_rule(
        "python",
        "pattern:\n  call: { callee: \"hashlib.new\", args: { positional: [\"$X\"] } }\nconditions:\n  - metavariable_regex: { var: \"$X\", regex: \"^['\\\"](md5|sha1)['\\\"]$\" }\n",
    );
    assert_eq!(hits(&r, "import hashlib\nhashlib.new('md5')\n"), 1);
    assert_eq!(hits(&r, "import hashlib\nhashlib.new(\"sha1\")\n"), 1);
    assert_eq!(hits(&r, "import hashlib\nhashlib.new('sha256')\n"), 0);
    assert_eq!(hits(&r, "import hashlib\nhashlib.new(name)\n"), 0);
}

#[test]
fn all_conditions_must_hold() {
    let r = pattern_rule(
        "python",
        "pattern:\n  call: { callee: \"f\", args: { positional: [\"$X\"] } }\nconditions:\n  - metavariable: { var: \"$X\", op: \">=\", value: 10 }\n  - metavariable: { var: \"$X\", op: \"!=\", value: 12 }\n",
    );
    assert_eq!(hits(&r, "f(11)\nf(12)\nf(9)\nf(13)\n"), 2);
}

#[test]
fn bad_conditions_are_load_errors() {
    let with = |extra: &str| {
        format!(
            "id: code.test.rule\nlanguages: [python]\n{HEAD}pattern:\n  call: {{ callee: \"f\", args: {{ positional: [\"$X\"] }} }}\n{extra}"
        )
    };
    // Variable the pattern does not bind.
    let e = parse(&with(
        "conditions:\n  - metavariable: { var: \"$Y\", op: \"<\", value: 1 }\n",
    ))
    .unwrap_err();
    assert!(e.contains("$Y") && e.contains("conditions"), "{e}");
    // Regex that does not compile.
    let e = parse(&with(
        "conditions:\n  - metavariable_regex: { var: \"$X\", regex: \"(\" }\n",
    ))
    .unwrap_err();
    assert!(e.contains("regex"), "{e}");
    // Unknown operator, unknown condition kind and unknown key.
    for bad in [
        "conditions:\n  - metavariable: { var: \"$X\", op: \"=~\", value: 1 }\n",
        "conditions:\n  - metavariable_type: { var: \"$X\", type: int }\n",
        "conditions:\n  - metavariable: { var: \"$X\", op: \"<\", value: 1, extra: 1 }\n",
        "conditions:\n  - metavariable: { var: \"X\", op: \"<\", value: 1 }\n",
    ] {
        assert!(parse(&with(bad)).is_err(), "{bad}");
    }
    // Taint rules take no conditions.
    let text = format!(
        "id: code.test.t\nlanguages: [python]\n{}taint:\n  sources: [ {{ call: input }} ]\n  sinks: [ {{ call: eval }} ]\nconditions:\n  - metavariable: {{ var: \"$X\", op: \"<\", value: 1 }}\n",
        HEAD.replace(" $X", "")
    );
    let e = parse(&text).unwrap_err();
    assert!(e.contains("conditions"), "{e}");
}

#[test]
fn conditions_survive_the_canonical_round_trip() {
    let loaded = pattern_rule("python", BITS);
    let yaml = Rule::Sast(loaded.clone()).to_canonical_yaml().unwrap();
    assert!(yaml.contains("conditions:"), "{yaml}");
    assert_eq!(parse(&yaml).unwrap(), loaded);
}

// ---- import aliases (Req 18.10) ----

#[test]
fn aliases_resolve_before_matching() {
    let cases: &[(&str, &str, &str, &str)] = &[
        (
            "python",
            "os.system",
            "import os as o\no.system(x)\n",
            "import os as o\nsystem(x)\n",
        ),
        (
            "python",
            "os.system",
            "from os import system as run\nrun(x)\n",
            "from sys import system as run\nrun(x)\n",
        ),
        (
            "javascript",
            "child_process.exec",
            "import {exec as run} from 'child_process';\nrun(x);\n",
            "import {exec as run} from 'other';\nrun(x);\n",
        ),
        (
            "javascript",
            "child_process.exec",
            "const { exec: run } = require('child_process');\nrun(x);\n",
            "const { exec: run } = require('other');\nrun(x);\n",
        ),
        (
            "typescript",
            "child_process.exec",
            "import * as cp from 'child_process';\ncp.exec(x);\n",
            "import * as cp from 'other';\ncp.exec(x);\n",
        ),
        (
            "go",
            "http.Get",
            "package m\nimport h \"net/http\"\nfunc f(u string) { h.Get(u) }\n",
            "package m\nimport h \"net/other\"\nfunc f(u string) { h.Get(u) }\n",
        ),
    ];
    for (lang, callee, yes, no) in cases {
        let r = pattern_rule(
            lang,
            &format!("pattern:\n  call: {{ callee: \"{callee}\" }}\n"),
        );
        assert_eq!(hits(&r, yes), 1, "{lang}: {yes}");
        assert_eq!(hits(&r, no), 0, "{lang}: {no}");
    }
}

#[test]
fn csharp_using_alias_resolves() {
    let r = pattern_rule(
        "csharp",
        "pattern:\n  call: { callee: \"System.Diagnostics.Process.Start\" }\n",
    );
    let yes =
        "using P = System.Diagnostics.Process;\nclass A { void F(string c) { P.Start(c); } }\n";
    let no = "using P = System.Other.Process;\nclass A { void F(string c) { P.Start(c); } }\n";
    assert_eq!(hits(&r, yes), 1);
    assert_eq!(hits(&r, no), 0);
}

#[test]
fn taint_sinks_and_sources_use_aliases() {
    let text = format!(
        "id: code.test.t\nlanguages: [python]\n{}taint:\n  sources: [ {{ call: \"os.getenv\" }} ]\n  sinks: [ {{ call: \"os.system\", arg: 0 }} ]\n",
        HEAD.replace(" $X", "")
    );
    let r = parse(&text).unwrap();
    let yes = "import os as o\nfrom os import system as run\nrun(o.getenv('X'))\n";
    assert_eq!(hits(&r, yes), 1);
    let no = "import os as o\nfrom other import system as run\nrun(o.getenv('X'))\n";
    assert_eq!(hits(&r, no), 0);
}

// ---- Framework_Models (Req 18.11) ----

fn builtin() -> RulePack {
    RulePack::builtin().unwrap_or_else(|e| panic!("{e}"))
}

#[test]
fn every_required_framework_has_a_model() {
    let pack = builtin();
    for name in [
        "express", "django", "flask", "fastapi", "spring", "rails", "aspnet",
    ] {
        let f = pack
            .framework(name)
            .unwrap_or_else(|| panic!("no model for {name}"));
        assert!(!f.model.sources.is_empty(), "{name}");
        assert!(!f.model.sinks.is_empty(), "{name}");
        assert!(!f.model.sanitizers.is_empty(), "{name}");
    }
}

/// Runs a built-in rule with and without its models.
fn with_models(id: &str, src: &str) -> (usize, usize) {
    let pack = builtin();
    let Rule::Sast(rule) = &pack.get(id).unwrap().rule else {
        panic!("{id} is not a SAST rule")
    };
    (hits(rule, src), hits(&pack.expand(rule), src))
}

#[test]
fn framework_sources_extend_builtin_taint_rules() {
    // `request.view_args` is a Flask source the rule itself does not list.
    let src =
        "from flask import request, Markup\ndef f():\n    return Markup(request.view_args['x'])\n";
    assert_eq!(with_models("code.python.xss", src), (0, 1));
    // `req.hostname` and `res.redirect` come from the Express model.
    let src = "app.get('/x', (req, res) => {\n  res.redirect(req.hostname);\n});\n";
    assert_eq!(with_models("code.javascript.open-redirect", src), (0, 1));
    // Spring: ServerRequest.queryParam into a FileSystemResource.
    let src = "class A { Object f(ServerRequest r) { return new FileSystemResource(r.queryParam(\"p\")); } }\n";
    assert_eq!(with_models("code.java.path-traversal", src), (0, 1));
}

#[test]
fn framework_sanitizers_apply_to_their_class_only() {
    // Django `escape` cleans HTML output (CWE-79)...
    let src = "from django.utils.html import escape\nfrom django.utils.safestring import mark_safe\ndef f(request):\n    return mark_safe(escape(request.GET['x']))\n";
    assert_eq!(with_models("code.python.xss", src).1, 0);
    // ...and does not clean a SQL query (CWE-89).
    let src = "def f(request, cursor):\n    q = escape(request.GET['x'])\n    cursor.execute(q)\n";
    assert_eq!(with_models("code.python.sql-injection", src).1, 1);
}

#[test]
fn rules_without_frameworks_are_unchanged_by_expand() {
    let pack = builtin();
    let Rule::Sast(rule) = &pack.get("code.python.hardcoded-credentials").unwrap().rule else {
        panic!()
    };
    assert_eq!(&pack.expand(rule), rule);
}
