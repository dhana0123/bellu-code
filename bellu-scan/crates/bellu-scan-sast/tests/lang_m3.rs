//! Swift, Scala, Groovy, Bash, Solidity and Apex adapters (task 21.50,
//! Req 17.15). Fixtures are written by the Bellu Code team (Req 43.14).
use bellu_scan_rules::TaintSpec;
use bellu_scan_sast::{
    AliasTable, DeadlineGuard, FileCtx, Language, TaintRule, adapter_for, parse,
};
use std::ops::ControlFlow;
use std::time::Duration;
/// `(path, argument count, keyword names)` of every call, in tree order.
fn calls(lang: Language, src: &str) -> Vec<(Option<String>, usize, Vec<String>)> {
    let f = parse(lang, src.as_bytes()).unwrap();
    let a = adapter_for(lang);
    let mut out = Vec::new();
    f.visit_valid(|n| {
        if let Some(c) = a.call_parts(n, src.as_bytes()) {
            out.push((
                c.path,
                c.args.len(),
                c.kwargs.into_iter().map(|(k, _)| k).collect(),
            ));
        }
        ControlFlow::Continue(())
    });
    out
}
fn path(lang: Language, src: &str, i: usize) -> String {
    calls(lang, src)[i].0.clone().expect("a call path")
}
fn imports(lang: Language, src: &str) -> AliasTable {
    let f = parse(lang, src.as_bytes()).unwrap();
    adapter_for(lang).imports(f.root(), src.as_bytes())
}
fn literals(lang: Language, src: &str) -> Vec<String> {
    let f = parse(lang, src.as_bytes()).unwrap();
    let a = adapter_for(lang);
    let mut out = Vec::new();
    f.visit_valid(|n| {
        if let Some(s) = a.string_literal(n, src.as_bytes()) {
            out.push(s.into_owned());
        }
        ControlFlow::Continue(())
    });
    out
}
const SPEC: &str = "sources: [ { call: src } ]\nsinks: [ { call: sink, arg: 0 } ]\nsanitizers: [ { call: clean } ]\n";
fn hits(lang: Language, src: &str) -> usize {
    let spec: TaintSpec = serde_yaml_ng::from_str(SPEC).unwrap();
    let rule = TaintRule::compile(&spec).unwrap();
    let file = parse(lang, src.as_bytes()).unwrap();
    let ctx = FileCtx::new(&file, src.as_bytes(), rule.needs_exprs());
    let _g = DeadlineGuard::new(Duration::from_secs(10));
    rule.analyze(&ctx, file.root(), 5).hits.len()
}
#[test]
fn extensions_select_the_new_languages() {
    for (ext, lang) in [
        ("swift", Language::Swift),
        ("scala", Language::Scala),
        ("groovy", Language::Groovy),
        ("gradle", Language::Groovy),
        ("sh", Language::Bash),
        ("bash", Language::Bash),
        ("sol", Language::Solidity),
        ("cls", Language::Apex),
        ("trigger", Language::Apex),
    ] {
        assert_eq!(Language::from_extension(ext), Some(lang), "{ext}");
    }
}
#[test]
fn swift_call_shapes() {
    let l = Language::Swift;
    assert_eq!(path(l, "func m() { f(a) }", 0), "f");
    assert_eq!(path(l, "func m() { a.b.c(x) }", 0), "a.b.c");
    assert_eq!(path(l, "func m() { self.h(a) }", 0), "self.h");
    // A label gives a keyword and the value stays positional.
    let c = &calls(l, "func m() { f(a, to: b) }")[0];
    assert_eq!((c.1, c.2.clone()), (2, vec!["to".into()]));
}
#[test]
fn swift_imports_and_literals() {
    let t = imports(Language::Swift, "import Foundation\nimport Vapor\n");
    assert_eq!(t.get("Vapor").map(String::as_str), Some("Vapor"));
    let lits = literals(
        Language::Swift,
        "func m() { let a = \"x\"; let b = \"y\\(v)\"; let c = \"\"\"\nz\n\"\"\" }",
    );
    assert_eq!(lits.len(), 2);
    assert_eq!(lits[0], "x");
}
#[test]
fn swift_taint_follows_interpolation_and_reassignment() {
    let l = Language::Swift;
    assert_eq!(
        hits(l, "func m() { let a = src(); let b = \"x\\(a)\"; sink(b) }"),
        1
    );
    assert_eq!(hits(l, "func m() { var a = src(); a = \"x\"; sink(a) }"), 0);
    assert_eq!(hits(l, "func m() { let a = src(); sink(clean(a)) }"), 0);
    assert_eq!(
        hits(l, "func m(p: String) { let a = src(); sink(label: a) }"),
        1
    );
}
#[test]
fn scala_call_shapes_and_imports() {
    let l = Language::Scala;
    assert_eq!(path(l, "object A { def m() = f(a) }", 0), "f");
    assert_eq!(path(l, "object A { def m() = a.b.c(x) }", 0), "a.b.c");
    assert_eq!(
        path(l, "object A { def m() = new java.io.File(x) }", 0),
        "java.io.File"
    );
    assert_eq!(path(l, "object A { def m() = new File(x) }", 0), "File");
    let c = &calls(l, "object A { def m() = f(1, name = b) }")[0];
    assert_eq!((c.1, c.2.clone()), (1, vec!["name".into()]));
    let t = imports(
        l,
        "import java.io.{File => F, Reader}\nimport scala.sys.process._\nimport a.b.C\n",
    );
    assert_eq!(t.get("F").map(String::as_str), Some("java.io.File"));
    assert_eq!(t.get("Reader").map(String::as_str), Some("java.io.Reader"));
    assert_eq!(t.get("C").map(String::as_str), Some("a.b.C"));
    assert_eq!(t.len(), 3);
    let lits = literals(
        l,
        "object A { val a = \"x\"; val b = s\"y$v\"; val c = \"\"\"z\"\"\" }",
    );
    assert_eq!(lits, ["x", "z"]);
}
#[test]
fn scala_taint_follows_interpolation_and_constructors() {
    let l = Language::Scala;
    assert_eq!(
        hits(
            l,
            "object A { def m() = { val a = src(); sink(s\"x$a\") } }"
        ),
        1
    );
    assert_eq!(
        hits(
            l,
            "object A { def m() = { var a = src(); a = \"x\"; sink(a) } }"
        ),
        0
    );
    assert_eq!(
        hits(
            l,
            "object A { def m() = { val a = src(); sink(clean(a)) } }"
        ),
        0
    );
}
#[test]
fn groovy_call_shapes_keywords_and_literals() {
    let l = Language::Groovy;
    assert_eq!(path(l, "a.b.c(x)\n", 0), "a.b.c");
    // A call without parentheses and named arguments.
    assert_eq!(path(l, "sh \"make\"\n", 0), "sh");
    let c = &calls(l, "sh(script: \"x\", returnStdout: true)\n")[0];
    assert_eq!(
        (c.1, c.2.clone()),
        (0, vec!["script".into(), "returnStdout".into()])
    );
    let t = imports(l, "import java.io.File\n");
    assert_eq!(t.get("File").map(String::as_str), Some("java.io.File"));
    // A double-quoted string with `$` is a GString.
    assert_eq!(
        literals(l, "def a = \"x\"\ndef b = \"y ${v}\"\ndef c = 'z'\n"),
        ["x", "z"]
    );
}
#[test]
fn groovy_taint_follows_declarations() {
    let l = Language::Groovy;
    assert_eq!(hits(l, "def a = src()\nsink(\"x\" + a)\n"), 1);
    assert_eq!(hits(l, "def a = src()\na = 'x'\nsink(a)\n"), 0);
}
#[test]
fn bash_call_shapes_and_literals() {
    let l = Language::Bash;
    assert_eq!(path(l, "ls -l /tmp\n", 0), "ls");
    // The program is known by its base name.
    assert_eq!(path(l, "/bin/sh -c \"echo $x\"\n", 0), "sh");
    assert_eq!(calls(l, "bash -c \"echo $x\"\n")[0].1, 2);
    assert_eq!(literals(l, "a=\"x\"\nb='y'\nc=\"z $v\"\n"), ["x", "y"]);
}
#[test]
fn bash_taint_follows_assignments_and_expansions() {
    let l = Language::Bash;
    assert_eq!(hits(l, "a=$(src)\nsink \"x $a\"\n"), 1);
    assert_eq!(hits(l, "a=$(src)\na=safe\nsink \"$a\"\n"), 0);
}
#[test]
fn solidity_call_shapes_and_literals() {
    let l = Language::Solidity;
    let wrap = |b: &str| {
        format!("contract C {{ function f(address a, bytes memory d) public {{ {b} }} }}")
    };
    assert_eq!(path(l, &wrap("a.delegatecall(d);"), 0), "a.delegatecall");
    // Call options do not change the callee.
    assert_eq!(path(l, &wrap("a.call{value: 1}(d);"), 0), "a.call");
    assert_eq!(calls(l, &wrap("f(1, 2);"))[0].1, 2);
    assert_eq!(
        literals(l, &wrap("string memory s = \"x\";"))
            .first()
            .map(String::as_str),
        Some("x")
    );
}
#[test]
fn solidity_taint_follows_declarations_and_assignments() {
    let l = Language::Solidity;
    let wrap = |b: &str| format!("contract C {{ function f() public {{ {b} }} }}");
    assert_eq!(
        hits(l, &wrap("uint a = src(); uint b = a + 1; sink(b);")),
        1
    );
    assert_eq!(hits(l, &wrap("uint a = src(); a = 5; sink(a);")), 0);
    assert_eq!(hits(l, &wrap("uint a = src(); sink(clean(a));")), 0);
}
#[test]
fn apex_call_shapes_and_literals() {
    let l = Language::Apex;
    let wrap = |b: &str| format!("public class C {{ void m() {{ {b} }} }}");
    assert_eq!(path(l, &wrap("a.b.c(x);"), 0), "a.b.c");
    assert_eq!(path(l, &wrap("Database.query(q);"), 0), "Database.query");
    assert_eq!(path(l, &wrap("new PageReference(u);"), 0), "PageReference");
    assert_eq!(
        literals(l, &wrap("String a = 'x'; String b = 'it\\'s';")),
        ["x", "it\\'s"]
    );
}
#[test]
fn apex_taint_follows_declarations_and_concatenation() {
    let l = Language::Apex;
    let wrap = |b: &str| format!("public class C {{ void m() {{ {b} }} }}");
    assert_eq!(hits(l, &wrap("String a = src(); sink('x' + a);")), 1);
    assert_eq!(hits(l, &wrap("String a = src(); a = 'x'; sink(a);")), 0);
}
