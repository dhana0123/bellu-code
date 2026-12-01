//! PHP, Ruby and C# adapters (task 21.23, Req 17.14). Fixtures are written
//! by the Bellu Code team (Req 43.14).
use std::ops::ControlFlow;

use std::time::Duration;

use bellu_scan_rules::TaintSpec;
use bellu_scan_sast::{
    AliasTable, DeadlineGuard, FileCtx, Language, TaintRule, adapter_for, parse,
};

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

#[test]
fn php_call_shapes() {
    let l = Language::Php;
    assert_eq!(path(l, "<?php f($a);", 0), "f");
    assert_eq!(path(l, "<?php \\System\\exec($a);", 0), "System.exec");
    assert_eq!(path(l, "<?php $o->query($a);", 0), "$o.query");
    assert_eq!(path(l, "<?php $this->db->exec($a);", 0), "$this.db.exec");
    assert_eq!(path(l, "<?php $o?->q($a);", 0), "$o.q");
    assert_eq!(path(l, "<?php Foo::bar($a);", 0), "Foo.bar");
    assert_eq!(path(l, "<?php new PDO($a, 'x');", 0), "PDO");
    // Arguments are unwrapped; a named argument is a keyword.
    let c = &calls(l, "<?php system(cmd: $a, other: 1);")[0];
    assert_eq!((c.1, c.2.clone()), (0, vec!["cmd".into(), "other".into()]));
    // Language constructs act as calls.
    assert_eq!(path(l, "<?php echo $a, $b;", 0), "echo");
    assert_eq!(calls(l, "<?php echo $a, $b;")[0].1, 2);
    assert_eq!(path(l, "<?php include $a;", 0), "include");
    assert_eq!(path(l, "<?php print($a);", 0), "print");
    assert_eq!(calls(l, "<?php $f($a);")[0].0, None);
    let c = &calls(l, "<?php $x = `ls $a`;")[0];
    assert_eq!((c.0.as_deref(), c.1), (Some("shell_exec"), 1));
}

#[test]
fn php_imports_and_literals() {
    let t = imports(
        Language::Php,
        "<?php\nuse PDO as P;\nuse Foo\\Bar\\Baz;\nuse function Foo\\helper as h;\n",
    );
    assert_eq!(t.get("P").map(String::as_str), Some("PDO"));
    assert_eq!(t.get("Baz").map(String::as_str), Some("Foo.Bar.Baz"));
    assert_eq!(t.get("h").map(String::as_str), Some("Foo.helper"));
    let lits = literals(
        Language::Php,
        "<?php $a = ['x', \"y\", \"z $v\", \"w{$v}\"];",
    );
    assert_eq!(lits, ["x", "y"]);
}

#[test]
fn ruby_call_shapes() {
    let l = Language::Ruby;
    assert_eq!(path(l, "system(a)", 0), "system");
    assert_eq!(path(l, "system \"ls #{a}\"", 0), "system");
    assert_eq!(path(l, "Net::HTTP.get(u)", 0), "Net.HTTP.get");
    assert_eq!(path(l, "::Foo::Bar.baz(a)", 0), "Foo.Bar.baz");
    assert_eq!(path(l, "request.env.fetch(a)", 0), "request.env.fetch");
    assert_eq!(path(l, "@c.get(a)", 0), "@c.get");
    // `params[:id].to_s` has a computed receiver.
    assert_eq!(calls(l, "params[:id].to_s")[0].0, None);
    let c = &calls(l, "render inline: a, status: 1")[0];
    assert_eq!(
        (c.1, c.2.clone()),
        (0, vec!["inline".into(), "status".into()])
    );
    // Backticks and %x run the shell; only interpolated values are arguments.
    let c = &calls(l, "`ls #{a} #{b}`")[0];
    assert_eq!((c.0.as_deref(), c.1), (Some("backtick"), 2));
    assert_eq!(calls(l, "`ls -l`")[0].1, 0);
}

#[test]
fn ruby_literals_skip_interpolation() {
    let lits = literals(Language::Ruby, "a = ['x', \"y\", \"z #{v}\"]");
    assert_eq!(lits, ["x", "y"]);
    assert!(imports(Language::Ruby, "require 'open3'\n").is_empty());
}

#[test]
fn csharp_call_shapes() {
    let l = Language::CSharp;
    assert_eq!(path(l, "class A { void M() { F(a); } }", 0), "F");
    assert_eq!(
        path(
            l,
            "class A { void M() { System.IO.File.ReadAllText(a); } }",
            0
        ),
        "System.IO.File.ReadAllText"
    );
    assert_eq!(
        path(l, "class A { void M() { int.Parse(a); } }", 0),
        "int.Parse"
    );
    assert_eq!(path(l, "class A { void M() { obj?.Q(a); } }", 0), "obj.Q");
    assert_eq!(
        path(l, "class A { void M() { new Foo<int>(a); } }", 0),
        "Foo"
    );
    assert_eq!(
        path(l, "class A { void M() { x.Deserialize<T>(a); } }", 0),
        "x.Deserialize"
    );
    assert_eq!(
        path(
            l,
            "class A { void M() { new BinaryFormatter().Deserialize(s); } }",
            0
        ),
        "BinaryFormatter.Deserialize"
    );
    let c = &calls(l, "class A { void M() { F(1, name: b); } }")[0];
    assert_eq!((c.1, c.2.clone()), (1, vec!["name".into()]));
}

#[test]
fn csharp_imports_and_literals() {
    let t = imports(
        Language::CSharp,
        "using System;\nusing Alias = System.Diagnostics.Process;\nnamespace N { using S = System.IO; }\n",
    );
    assert_eq!(
        t.get("Alias").map(String::as_str),
        Some("System.Diagnostics.Process")
    );
    assert_eq!(t.get("S").map(String::as_str), Some("System.IO"));
    assert_eq!(t.len(), 2);
    let lits = literals(
        Language::CSharp,
        "class A { void M() { var a = \"x\"; var b = @\"y\"; var c = $\"z{v}\"; } }",
    );
    assert_eq!(lits, ["x", "y"]);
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
fn php_taint_follows_variables_branches_and_loops() {
    let l = Language::Php;
    assert_eq!(hits(l, "<?php $a = src(); $b = $a . 'x'; sink($b);"), 1);
    assert_eq!(hits(l, "<?php $a = src(); sink(clean($a));"), 0);
    assert_eq!(hits(l, "<?php $a = src(); $a = 'x'; sink($a);"), 0);
    // A taint set in one arm of `if` survives the join; a reset in both arms does not.
    assert_eq!(
        hits(
            l,
            "<?php if ($c) { $a = src(); } else { $a = 'x'; } sink($a);"
        ),
        1
    );
    assert_eq!(
        hits(
            l,
            "<?php $a = src(); if ($c) { $a = 'y'; } else { $a = 'x'; } sink($a);"
        ),
        0
    );
    // The loop variable of `foreach` takes the taint of the iterable.
    assert_eq!(
        hits(l, "<?php foreach (src() as $k => $v) { sink($v); }"),
        1
    );
    // Parameters and `$this` method summaries.
    assert_eq!(
        hits(
            l,
            "<?php class K { function g() { $this->h(src()); } function h($p) { sink($p); } }"
        ),
        1
    );
    // Array element writes taint the array.
    assert_eq!(hits(l, "<?php $arr['k'] = src(); sink($arr);"), 1);
}

#[test]
fn ruby_taint_follows_blocks_and_conditionals() {
    let l = Language::Ruby;
    assert_eq!(hits(l, "a = src()\nb = \"x#{a}\"\nsink(b)\n"), 1);
    assert_eq!(hits(l, "a = src()\nsink(clean(a))\n"), 0);
    assert_eq!(hits(l, "a = src()\na = 'x'\nsink(a)\n"), 0);
    // Blocks share the variables of the enclosing method.
    assert_eq!(
        hits(l, "def f\n  a = src()\n  [1].each { |x| sink(a) }\nend\n"),
        1
    );
    assert_eq!(hits(l, "a = src()\nif c then a = 'x' end\nsink(a)\n"), 1);
    assert_eq!(
        hits(
            l,
            "a = src()\nif c then a = 'x' else a = 'y' end\nsink(a)\n"
        ),
        0
    );
    assert_eq!(hits(l, "x, y = src(), 'k'\nsink(y)\n"), 0);
    assert_eq!(hits(l, "@v = src()\nsink(@v)\n"), 1);
    assert_eq!(hits(l, "a = src()\nfor q in a do sink(q) end\n"), 1);
}

#[test]
fn csharp_taint_follows_declarations_and_members() {
    let l = Language::CSharp;
    let wrap = |b: &str| format!("class A {{ void M() {{ {b} }} }}");
    assert_eq!(
        hits(l, &wrap("var a = src(); var b = a + \"x\"; sink(b);")),
        1
    );
    assert_eq!(hits(l, &wrap("var a = src(); sink($\"x{a}\");")), 1);
    assert_eq!(hits(l, &wrap("var a = src(); sink(clean(a));")), 0);
    assert_eq!(hits(l, &wrap("var a = src(); a = \"x\"; sink(a);")), 0);
    assert_eq!(
        hits(l, &wrap("var o = new X(); o.P = src(); sink(o.P);")),
        1
    );
    assert_eq!(
        hits(l, &wrap("var a = src(); foreach (var i in a) { sink(i); }")),
        1
    );
    assert_eq!(
        hits(
            l,
            "class A { void M() { H(src()); } void H(string p) { sink(p); } }"
        ),
        1
    );
}
