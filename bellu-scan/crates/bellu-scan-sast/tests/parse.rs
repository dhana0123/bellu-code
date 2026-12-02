//! Parsing, error tolerance, budget and adapter tests (task 13.2).
//! Fixtures are written by the Bellu Code team (Req 43.14).

use std::ops::ControlFlow;
use std::path::Path;
use std::time::Duration;

use bellu_scan_sast::{
    DeadlineGuard, Language, ParseError, adapter_for, budget_warning, parse, parse_error_warning,
};
use proptest::prelude::*;

fn kinds_of(lang: Language, src: &str) -> Vec<String> {
    let f = parse(lang, src.as_bytes()).unwrap();
    let mut v = Vec::new();
    f.visit_valid(|n| {
        v.push(n.kind().to_owned());
        ControlFlow::Continue(())
    });
    v
}

fn first_call<'t>(f: &'t bellu_scan_sast::ParsedFile, src: &'t [u8]) -> bellu_scan_sast::Call<'t> {
    let a = adapter_for(f.language);
    let mut found = None;
    f.visit_valid(|n| {
        if found.is_none() {
            found = a.call_parts(n, src);
        }
        if found.is_some() {
            ControlFlow::Break(())
        } else {
            ControlFlow::Continue(())
        }
    });
    found.expect("a call")
}

#[test]
fn extensions_select_language() {
    let cases = [
        ("a.js", Language::JavaScript),
        ("a.mjs", Language::JavaScript),
        ("a.cjs", Language::JavaScript),
        ("a.jsx", Language::JavaScript),
        ("a.ts", Language::TypeScript),
        ("a.mts", Language::TypeScript),
        ("a.cts", Language::TypeScript),
        ("a.tsx", Language::Tsx),
        ("dir/a.py", Language::Python),
        ("a.go", Language::Go),
        ("a.java", Language::Java),
        ("a.php", Language::Php),
        ("a.phtml", Language::Php),
        ("a.rb", Language::Ruby),
        ("a.rake", Language::Ruby),
        ("a.gemspec", Language::Ruby),
        ("a.ru", Language::Ruby),
        ("a.cs", Language::CSharp),
        ("a.kt", Language::Kotlin),
        ("a.kts", Language::Kotlin),
        ("a.rs", Language::Rust),
        ("a.c", Language::C),
        ("a.h", Language::C),
        ("a.cc", Language::Cpp),
        ("a.cpp", Language::Cpp),
        ("a.cxx", Language::Cpp),
        ("a.hpp", Language::Cpp),
        ("a.hh", Language::Cpp),
        ("a.swift", Language::Swift),
        ("a.scala", Language::Scala),
        ("a.sc", Language::Scala),
        ("a.groovy", Language::Groovy),
        ("build.gradle", Language::Groovy),
        ("a.sh", Language::Bash),
        ("a.bash", Language::Bash),
        ("a.sol", Language::Solidity),
        ("a.cls", Language::Apex),
        ("a.trigger", Language::Apex),
    ];
    for (p, l) in cases {
        assert_eq!(Language::from_path(Path::new(p)), Some(l), "{p}");
    }
    assert_eq!(Language::from_path(Path::new("a.erb")), None);
    assert_eq!(Language::from_path(Path::new("Makefile")), None);
    assert_eq!(
        Language::from_rule_name("swift"),
        Some(&[Language::Swift][..])
    );
    assert_eq!(
        Language::from_rule_name("shell"),
        Some(&[Language::Bash][..])
    );
    assert_eq!(Language::from_rule_name("erb"), None);
    assert_eq!(
        Language::from_rule_name("kotlin"),
        Some(&[Language::Kotlin][..])
    );
    assert_eq!(
        Language::from_rule_name("rust"),
        Some(&[Language::Rust][..])
    );
    assert_eq!(Language::from_rule_name("c"), Some(&[Language::C][..]));
    assert_eq!(Language::from_rule_name("cpp"), Some(&[Language::Cpp][..]));
    assert_eq!(Language::from_rule_name("php"), Some(&[Language::Php][..]));
    assert_eq!(
        Language::from_rule_name("ruby"),
        Some(&[Language::Ruby][..])
    );
    assert_eq!(
        Language::from_rule_name("csharp"),
        Some(&[Language::CSharp][..])
    );
    assert_eq!(Language::from_rule_name("typescript").unwrap().len(), 2);
}

#[test]
fn every_language_parses_clean_code() {
    let cases = [
        (Language::JavaScript, "const a = <div>{x}</div>; f(a);"),
        (Language::TypeScript, "const a: number = f<string>(1);"),
        (Language::Tsx, "const a = <div>{x as string}</div>;"),
        (Language::Python, "x = f(1, k=2)\n"),
        (Language::Go, "package main\nfunc main() { f(1) }\n"),
        (Language::Java, "class A { void m() { f(1); } }"),
        (Language::Php, "<?php\nfunction m($a) { f($a, 1); }\n"),
        (Language::Ruby, "def m(a)\n  f(a, k: 1)\nend\n"),
        (Language::CSharp, "class A { void M() { F(1); } }"),
        (Language::Kotlin, "fun m(a: String) { f(a, k = 1) }\n"),
        (Language::Rust, "fn m(a: &str) { f(a, 1); }\n"),
        (Language::C, "void m(char *a) { f(a, 1); }\n"),
        (Language::Cpp, "void m(std::string a) { f(a, 1); }\n"),
        (Language::Swift, "func m(a: String) { f(a, to: 1) }\n"),
        (Language::Scala, "object A { def m(a: String) = f(a, 1) }\n"),
        (Language::Groovy, "def m(String a) { f(a, 1) }\n"),
        (Language::Bash, "m() { f \"$1\" 1; }\n"),
        (
            Language::Solidity,
            "contract C { function m(uint a) public { f(a, 1); } }\n",
        ),
        (
            Language::Apex,
            "public class A { void m(String a) { f(a, 1); } }\n",
        ),
    ];
    for (l, s) in cases {
        let f = parse(l, s.as_bytes()).unwrap();
        assert!(!f.has_error(), "{l:?}");
    }
}

#[test]
fn syntax_error_keeps_parsed_parts_and_skips_error_nodes() {
    let cases = [
        (Language::Python, "import os\nos.system(cmd)\ndef (:\n"),
        (Language::JavaScript, "run(a);\nlet = = ;\nrun(b);\n"),
        (Language::Go, "package p\nfunc f() { g(1) }\nfunc ( {{\n"),
        (Language::Java, "class A { void m() { g(1); } void ( }"),
        (Language::Kotlin, "fun a() { g(1) }\nfun ( {{\n"),
        (Language::Rust, "fn a() { g(1); }\nfn ( {{\n"),
        (Language::C, "void a() { g(1); }\nvoid ( {{\n"),
        (Language::Cpp, "void a() { g(1); }\nvoid ( {{\n"),
    ];
    for (l, s) in cases {
        let f = parse(l, s.as_bytes()).unwrap();
        assert!(f.has_error(), "{l:?} should have errors");
        let kinds = kinds_of(l, s);
        assert!(!kinds.iter().any(|k| k == "ERROR"), "{l:?}");
        let a = adapter_for(l);
        let mut calls = 0;
        f.visit_valid(|n| {
            if a.call_parts(n, s.as_bytes()).is_some() {
                calls += 1;
            }
            ControlFlow::Continue(())
        });
        assert!(calls >= 1, "{l:?}: parsed calls must survive");
    }
}

#[test]
fn parse_warning_names_the_file() {
    let w = parse_error_warning("src/a.py").unwrap();
    assert_eq!(w.code, "parse_error");
    assert_eq!(w.file.unwrap().as_str(), "src/a.py");
    let b = budget_warning("src/a.py", Duration::from_secs(5)).unwrap();
    assert_eq!(b.code, "budget_exceeded");
    assert!(b.message.contains("5.0s"));
    assert!(parse_error_warning("/abs").is_none());
}

#[test]
fn expired_deadline_stops_the_parse() {
    let mut src = String::new();
    for i in 0..50_000 {
        src.push_str(&format!("x{i} = f({i})\n"));
    }
    {
        let _g = DeadlineGuard::new(Duration::ZERO);
        assert_eq!(
            parse(Language::Python, src.as_bytes()).unwrap_err(),
            ParseError::BudgetExceeded
        );
    }
    // The guard restores "no deadline", and the parser is reusable after a cancel.
    assert!(!bellu_scan_sast::expired());
    assert!(parse(Language::Python, src.as_bytes()).is_ok());
}

#[test]
fn nested_guard_never_extends_outer_deadline() {
    let _outer = DeadlineGuard::new(Duration::ZERO);
    let _inner = DeadlineGuard::new(Duration::from_secs(3600));
    assert!(bellu_scan_sast::expired());
}

#[test]
fn python_calls_kwargs_and_imports() {
    let src = "import os.path\nimport subprocess as sp\nfrom urllib import request as rq\nfrom a.b import c\nfrom . import rel\nsp.run(cmd, shell=True)\n";
    let f = parse(Language::Python, src.as_bytes()).unwrap();
    let a = adapter_for(Language::Python);
    let t = a.imports(f.root(), src.as_bytes());
    assert_eq!(t["os"], "os");
    assert_eq!(t["os.path"], "os.path");
    assert_eq!(t["sp"], "subprocess");
    assert_eq!(t["rq"], "urllib.request");
    assert_eq!(t["c"], "a.b.c");
    assert!(!t.contains_key("rel"));
    let c = first_call(&f, src.as_bytes());
    assert_eq!(c.path.as_deref(), Some("sp.run"));
    assert_eq!(c.args.len(), 1);
    assert_eq!(c.kwargs[0].0, "shell");
    assert!(c.receiver.is_some());
}

#[test]
fn python_strings_and_assignment_and_scope() {
    let src = "x = 'a b'\ny = f'{x}'\nz = rb'q'\ndef g(): pass\n";
    let f = parse(Language::Python, src.as_bytes()).unwrap();
    let a = adapter_for(Language::Python);
    let (mut lits, mut assigns, mut scopes) = (Vec::new(), 0, 0);
    f.visit_valid(|n| {
        if let Some(s) = a.string_literal(n, src.as_bytes()) {
            lits.push(s.into_owned());
        }
        assigns += usize::from(a.assignment(n).is_some());
        scopes += usize::from(a.function_scope(n));
        ControlFlow::Continue(())
    });
    assert_eq!(lits, ["a b", "q"]); // f-string with interpolation is not a literal
    assert_eq!(assigns, 3);
    assert_eq!(scopes, 1);
}

#[test]
fn js_imports_require_and_calls() {
    let src = "import fs, { exec as run, spawn } from 'child_process';\nimport * as p from \"path\";\nconst { execSync, x: y } = require('child_process');\nconst cp = require('child_process');\nnew Foo.Bar(1);\n";
    let f = parse(Language::JavaScript, src.as_bytes()).unwrap();
    let a = adapter_for(Language::JavaScript);
    let t = a.imports(f.root(), src.as_bytes());
    assert_eq!(t["fs"], "child_process.default");
    assert_eq!(t["run"], "child_process.exec");
    assert_eq!(t["spawn"], "child_process.spawn");
    assert_eq!(t["p"], "path");
    assert_eq!(t["execSync"], "child_process.execSync");
    assert_eq!(t["y"], "child_process.x");
    assert_eq!(t["cp"], "child_process");
    let mut paths = Vec::new();
    f.visit_valid(|n| {
        if let Some(c) = a.call_parts(n, src.as_bytes()) {
            paths.push(c.path);
        }
        ControlFlow::Continue(())
    });
    assert!(paths.contains(&Some("Foo.Bar".to_owned())));
    assert!(paths.contains(&Some("require".to_owned())));
}

#[test]
fn js_template_literals_and_computed_callee() {
    let src = "a`x`; f(`plain`, `v${y}`); g()(1); h[0].k(2);";
    let f = parse(Language::JavaScript, src.as_bytes()).unwrap();
    let a = adapter_for(Language::JavaScript);
    let mut lits = Vec::new();
    let mut paths = Vec::new();
    f.visit_valid(|n| {
        if let Some(s) = a.string_literal(n, src.as_bytes()) {
            lits.push(s.into_owned());
        }
        if let Some(c) = a.call_parts(n, src.as_bytes()) {
            paths.push(c.path);
        }
        ControlFlow::Continue(())
    });
    assert!(lits.contains(&"plain".to_owned()));
    assert!(!lits.iter().any(|l| l.contains("${")));
    assert!(paths.contains(&None)); // g()(1) and h[0].k(2)
    assert!(paths.contains(&Some("f".to_owned())));
}

#[test]
fn ts_function_scopes_and_declarators() {
    let src = "const f = (a: number) => a; function g() {} class C { m() {} } let z = 1;";
    let f = parse(Language::TypeScript, src.as_bytes()).unwrap();
    let a = adapter_for(Language::TypeScript);
    let (mut scopes, mut assigns) = (0, 0);
    f.visit_valid(|n| {
        scopes += usize::from(a.function_scope(n));
        assigns += usize::from(a.assignment(n).is_some());
        ControlFlow::Continue(())
    });
    assert_eq!(scopes, 3);
    assert_eq!(assigns, 2);
}

#[test]
fn go_imports_calls_and_strings() {
    let src = "package main\nimport (\n  \"os/exec\"\n  h \"net/http\"\n  _ \"embed\"\n  . \"fmt\"\n)\nimport \"database/sql\"\nfunc f() { exec.Command(\"ls\", `raw`); x := 1; var y = 2; x = 3 }\n";
    let f = parse(Language::Go, src.as_bytes()).unwrap();
    let a = adapter_for(Language::Go);
    let t = a.imports(f.root(), src.as_bytes());
    assert_eq!(t["exec"], "os/exec");
    assert_eq!(t["h"], "net/http");
    assert_eq!(t["sql"], "database/sql");
    assert!(!t.contains_key("_") && !t.contains_key("."));
    let c = first_call(&f, src.as_bytes());
    assert_eq!(c.path.as_deref(), Some("exec.Command"));
    assert_eq!(c.args.len(), 2);
    let lit = a.string_literal(c.args[1], src.as_bytes()).unwrap();
    assert_eq!(lit, "raw");
    let (mut assigns, mut scopes) = (0, 0);
    f.visit_valid(|n| {
        assigns += usize::from(a.assignment(n).is_some());
        scopes += usize::from(a.function_scope(n));
        ControlFlow::Continue(())
    });
    assert_eq!(assigns, 3);
    assert_eq!(scopes, 1);
}

#[test]
fn java_imports_calls_strings() {
    let src = "import java.sql.Statement;\nimport static java.lang.Math.abs;\nimport java.util.*;\nclass A { void m(Statement s, String q) { s.executeQuery(\"select\" + q); new java.io.File(\"p\"); String t = \"\"\"\n  txt\"\"\"; Runtime.getRuntime().exec(q); r(1); } }";
    let f = parse(Language::Java, src.as_bytes()).unwrap();
    let a = adapter_for(Language::Java);
    let t = a.imports(f.root(), src.as_bytes());
    assert_eq!(t["Statement"], "java.sql.Statement");
    assert_eq!(t["abs"], "java.lang.Math.abs");
    assert_eq!(t.len(), 2);
    let mut paths = Vec::new();
    let (mut lits, mut scopes, mut assigns) = (Vec::new(), 0, 0);
    f.visit_valid(|n| {
        if let Some(c) = a.call_parts(n, src.as_bytes()) {
            paths.push(c.path);
        }
        if let Some(s) = a.string_literal(n, src.as_bytes()) {
            lits.push(s.into_owned());
        }
        scopes += usize::from(a.function_scope(n));
        assigns += usize::from(a.assignment(n).is_some());
        ControlFlow::Continue(())
    });
    assert!(paths.contains(&Some("s.executeQuery".to_owned())));
    assert!(paths.contains(&Some("java.io.File".to_owned())));
    assert!(paths.contains(&Some("r".to_owned())));
    assert!(paths.contains(&None)); // Runtime.getRuntime().exec: receiver is a call
    assert!(lits.contains(&"select".to_owned()));
    assert_eq!(scopes, 1);
    assert_eq!(assigns, 1);
}

proptest! {
    #![proptest_config(ProptestConfig::with_cases(64))]

    /// Any byte string parses without panic in every language, and error-free
    /// visits never yield ERROR nodes.
    #[test]
    fn arbitrary_bytes_never_panic(bytes in proptest::collection::vec(any::<u8>(), 0..300)) {
        for l in Language::ALL {
            let f = parse(l, &bytes).unwrap();
            f.visit_valid(|n| {
                assert!(!n.is_error() && !n.is_missing());
                ControlFlow::Continue(())
            });
        }
    }
}
