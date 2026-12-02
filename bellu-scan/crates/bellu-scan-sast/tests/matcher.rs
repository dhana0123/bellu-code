//! Pattern matcher tests (task 13.3). Fixtures are written by the Bellu Code
//! team (Req 43.14). Rules go through the real YAML loader.
use std::path::Path;

use bellu_scan_rules::{CheckOptions, Rule, SastRule, parse_yaml_rule};
use bellu_scan_sast::{RuleMatch, run_example};

fn rule(langs: &str, pattern: &str) -> SastRule {
    let text = format!(
        "id: code.test.rule\nlanguages: [{langs}]\nmessage: found\nseverity: high\ncwe: [CWE-78]\nowasp: [A03:2021]\nauthor: t\nsource: bellu-code-team\npattern:\n{}\nexamples:\n  positive: ['x']\n  negative: ['y']\n",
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

fn run(langs: &str, pattern: &str, src: &str) -> Vec<RuleMatch> {
    run_example(&rule(langs, pattern), src).unwrap_or_else(|e| panic!("{e:?}"))
}

fn count(langs: &str, pattern: &str, src: &str) -> usize {
    run(langs, pattern, src).len()
}

#[test]
fn call_resolves_import_aliases() {
    let p = "call: { callee: \"os.system\" }";
    assert_eq!(count("python", p, "import os\nos.system(x)\n"), 1);
    assert_eq!(count("python", p, "import os as o\no.system(x)\n"), 1);
    assert_eq!(count("python", p, "from os import system as s\ns(x)\n"), 1);
    assert_eq!(count("python", p, "system(x)\n"), 0);

    let p = "call: { callee: \"child_process.exec\" }";
    assert_eq!(
        count(
            "javascript",
            p,
            "const {exec: run} = require('child_process');\nrun(c);\n"
        ),
        1
    );
    assert_eq!(
        count(
            "javascript",
            p,
            "import cp from 'child_process';\ncp.exec(c);\n"
        ),
        1
    );
    assert_eq!(count("javascript", p, "other.exec(c);\n"), 0);

    // Go: the import path `net/http` is also written `net.http`.
    let src = "package m\nimport \"net/http\"\nfunc f(u string) { http.Get(u) }\n";
    assert_eq!(count("go", "call: { callee: \"http.Get\" }", src), 1);
    assert_eq!(count("go", "call: { callee: \"net.http.Get\" }", src), 1);

    let src = "import java.lang.ProcessBuilder;\nclass A { void f(String c) { new ProcessBuilder(c); } }\n";
    assert_eq!(
        count(
            "java",
            "call: { callee: \"java.lang.ProcessBuilder\" }",
            src
        ),
        1
    );
}

#[test]
fn method_and_receiver_call() {
    let src = "app.get('/', (req, res) => db.query(q));\nother(q);\n";
    assert_eq!(count("javascript", "method: { name: \"query\" }", src), 1);
    assert_eq!(count("javascript", "method: { name: \"/^qu/\" }", src), 1);
    assert_eq!(
        count(
            "javascript",
            "receiver_call: { receiver: \"db\", method: \"query\" }",
            src
        ),
        1
    );
    assert_eq!(
        count(
            "javascript",
            "receiver_call: { receiver: \"cache\", method: \"query\" }",
            src
        ),
        0
    );
    let java = "class A { void f(String c) throws Exception { Runtime.getRuntime().exec(c); } }\n";
    assert_eq!(count("java", "method: { name: \"exec\" }", java), 1);
    let go = "package m\nfunc f(d *DB, q string) { d.Query(q) }\n";
    assert_eq!(count("go", "method: { name: \"Query\" }", go), 1);
}

#[test]
fn metavariables_bind_once_and_fill_the_message() {
    let p = "call: { callee: \"cmp\", args: { positional: [\"$X\", \"$X\"] } }";
    assert_eq!(count("python", p, "cmp(a, a)\ncmp(a, b)\n"), 1);
    let m = run(
        "python",
        "call: { callee: \"subprocess.$FN\" }",
        "import subprocess\nsubprocess.run(c)\nsubprocess.call(c)\n",
    );
    let names: Vec<&str> = m.iter().map(|m| m.bindings["$FN"].as_str()).collect();
    assert_eq!(names, ["run", "call"]);
}

#[test]
fn arguments_positional_keyword_and_nodes() {
    let p = "call: { callee: \"run\", args: { keyword: { shell: \"True\" } } }";
    assert_eq!(
        count(
            "python",
            p,
            "run(c, shell=True)\nrun(c, shell=False)\nrun(c)\n"
        ),
        1
    );
    let p = "call: { callee: \"run\", args: { positional: [ { literal: string } ] } }";
    assert_eq!(count("python", p, "run('ls')\nrun(c)\nrun(f'{c}')\n"), 1);
    // Prefix semantics: more arguments than listed are fine.
    assert_eq!(count("python", p, "run('ls', 1)\n"), 1);
    // Text with a metavariable is compared on source text, ignoring spaces.
    let p = "call: { callee: \"f\", args: { positional: [\"a + $X\"] } }";
    assert_eq!(count("python", p, "f(a+b)\nf(a +  c)\nf(b + a)\n"), 2);
    let p = "call: { callee: \"f\", args: { positional: [\"...\", \"1\"] } }";
    assert_eq!(count("python", p, "f(x, 1)\nf(x, 2)\n"), 1);
}

#[test]
fn operators_nest_and_do_not_depend_on_order() {
    let src = "def test_a():\n    eval(x)\ndef handler():\n    eval(y)\n    exec(z)\n";
    let all = "all:\n  - call: { callee: \"eval\" }\n  - not: { inside: { function: { name: \"/^test_/\" } } }";
    let swapped = "all:\n  - not: { inside: { function: { name: \"/^test_/\" } } }\n  - call: { callee: \"eval\" }";
    let a = run("python", all, src);
    assert_eq!(a.len(), 1);
    assert_eq!(a[0].start_line, 4);
    assert_eq!(a, run("python", swapped, src));

    let inside = "all:\n  - call: { callee: \"(eval|exec)\" }\n  - inside: { function: { name: \"handler\" } }";
    assert_eq!(count("python", inside, src), 2);

    let nested = "all:\n  - any:\n      - call: { callee: \"eval\" }\n      - call: { callee: \"exec\" }\n  - not: { call: { callee: \"exec\" } }";
    let m = run("python", nested, src);
    assert_eq!(m.len(), 2);
    assert!(m.iter().all(|m| m.text.starts_with("eval")));

    // `inside` binds metavariables that the message can use.
    let bound = "all:\n  - call: { callee: \"eval\" }\n  - inside: { function: { name: \"$FN\" } }";
    let m = run("python", bound, src);
    let fns: Vec<&str> = m.iter().map(|m| m.bindings["$FN"].as_str()).collect();
    assert_eq!(fns, ["test_a", "handler"]);
}

#[test]
fn syntax_errors_keep_the_parsed_parts() {
    let src = "run(a);\nlet = = ;\nrun(b);\n";
    assert_eq!(count("javascript", "call: { callee: \"run\" }", src), 2);
    // A call that error recovery swallowed is not analyzed (design: ERROR
    // subtrees are skipped), and the parsed call before it still matches.
    let src = "import os\nos.system(a)\nx = = = (\nos.system(b)\n";
    assert_eq!(count("python", "call: { callee: \"os.system\" }", src), 1);
}

#[test]
fn assign_param_attribute_literal_and_function() {
    let cred = "assign: { target: \"/(?i)passw/\", value: { literal: string } }";
    assert_eq!(
        count(
            "python",
            cred,
            "password = 'hunter2'\npassword = os.environ['P']\n"
        ),
        1
    );
    assert_eq!(
        count(
            "javascript",
            cred,
            "const password = 'hunter2';\nlet x = 'a';\n"
        ),
        1
    );
    assert_eq!(
        count(
            "go",
            cred,
            "package m\nfunc f() { password := \"hunter2\" }\n"
        ),
        1
    );
    assert_eq!(
        count(
            "java",
            cred,
            "class A { void f() { String password = \"hunter2\"; } }\n"
        ),
        1
    );
    assert_eq!(
        count(
            "python",
            "assign: { target: \"x\", value: { call: { callee: \"eval\" } } }",
            "x = eval(y)\nx = len(y)\n"
        ),
        1
    );
    let v = run(
        "python",
        "assign: { target: \"x\", value: { metavar: \"$FN\" } }",
        "x = a.b(1)\n",
    );
    assert_eq!(v[0].bindings["$FN"], "a.b(1)");

    assert_eq!(
        count(
            "python",
            "param: \"request\"",
            "def f(request, n=1):\n    pass\ndef g(r):\n    pass\n"
        ),
        1
    );
    assert_eq!(
        count(
            "javascript",
            "param: \"req\"",
            "app.get('/', (req, res) => 1);\nfunction g(a) {}\n"
        ),
        1
    );
    assert_eq!(
        count(
            "go",
            "param: \"r\"",
            "package m\nfunc h(w http.ResponseWriter, r *http.Request) {}\n"
        ),
        1
    );
    assert_eq!(
        count("java", "param: \"q\"", "class A { void h(String q) {} }\n"),
        1
    );

    assert_eq!(
        count(
            "javascript",
            "attribute: \"req.query\"",
            "f(req.query.id);\ng(req.body);\n"
        ),
        1
    );
    assert_eq!(
        count(
            "python",
            "attribute: \"request.args\"",
            "x = request.args\n"
        ),
        1
    );

    let f = "function: { name: \"$N\", params: [\"request\"] }";
    let m = run(
        "python",
        f,
        "def a(request):\n    pass\ndef b(x):\n    pass\n",
    );
    assert_eq!((m.len(), m[0].bindings["$N"].as_str()), (1, "a"));
}

#[test]
fn literal_kinds() {
    let n = "literal: number";
    assert_eq!(count("python", n, "x = 1\ny = 'a'\n"), 1);
    let s = "literal: string";
    assert_eq!(count("python", s, "x = 'a'\ny = f'{z}'\nw = b'b'\n"), 1);
    assert_eq!(count("python", "literal: bytes", "w = b'b'\nx = 'a'\n"), 1);
    assert_eq!(
        count("javascript", s, "a = 'x';\nb = `t${y}`;\nc = `plain`;\n"),
        2
    );
    assert_eq!(
        count("java", n, "class A { int f() { return 2048; } }\n"),
        1
    );
}

#[test]
fn multi_line_matches_report_both_lines() {
    let m = run("python", "call: { callee: \"f\" }", "f(\n  a,\n  b,\n)\n");
    assert_eq!((m[0].start_line, m[0].end_line), (1, 4));
}

#[test]
fn taint_rules_run_through_run_example() {
    let text = "id: code.test.t\nlanguages: [python]\nmessage: m\nseverity: high\ncwe: [CWE-78]\nowasp: [A03:2021]\nauthor: t\nsource: bellu-code-team\ntaint:\n  sources: [ { call: \"input\" } ]\n  sinks: [ { call: \"eval\", arg: 0 } ]\nexamples:\n  positive: ['x']\n  negative: ['y']\n";
    let Ok(Rule::Sast(r)) = parse_yaml_rule(text, Path::new("t.yml"), CheckOptions::default())
    else {
        panic!("rule did not parse")
    };
    let hit = run_example(&r, "eval(input())\n").unwrap();
    assert_eq!(hit.len(), 1);
    assert_eq!(
        (hit[0].start_line, hit[0].text.as_str()),
        (1, "eval(input())")
    );
    assert!(run_example(&r, "eval('x')\n").unwrap().is_empty());
}

#[test]
fn attribute_pattern_sees_bare_decorator_and_annotation_names() {
    let p = "attribute: \"csrf_exempt\"";
    assert_eq!(
        count(
            "python",
            p,
            "@csrf_exempt\ndef v(r):\n    pass\n\ndef w(r):\n    pass\n"
        ),
        1
    );
    assert_eq!(
        count("python", p, "@csrf_protect\ndef v(r):\n    pass\n"),
        0
    );
    let a = "attribute: \"IgnoreAntiforgeryToken\"";
    assert_eq!(
        count(
            "csharp",
            a,
            "class A {\n  [IgnoreAntiforgeryToken]\n  void F() {}\n}\n"
        ),
        1
    );
    assert_eq!(
        count(
            "java",
            "attribute: \"Deprecated\"",
            "class A {\n  @Deprecated\n  void f() {}\n}\n"
        ),
        1
    );
}
