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
// ---- Kotlin, Rust, C and C++ (task 21.24) ----
#[test]
fn kotlin_call_shapes() {
    let l = Language::Kotlin;
    assert_eq!(path(l, "fun m() { f(a) }", 0), "f");
    assert_eq!(path(l, "fun m() { a.b.c(x) }", 0), "a.b.c");
    assert_eq!(path(l, "fun m() { this.h(a) }", 0), "this.h");
    assert_eq!(path(l, "fun m() { obj?.bar(a) }", 0), "obj.bar");
    assert_eq!(path(l, "fun m() { obj!!.baz(a) }", 0), "obj.baz");
    assert_eq!(
        path(l, "fun m() { Runtime.getRuntime().exec(a) }", 0),
        "Runtime.getRuntime.exec"
    );
    assert_eq!(
        path(l, "fun m() { ProcessBuilder(\"ls\", a).start() }", 0),
        "ProcessBuilder.start"
    );
    // A named argument is a keyword, a trailing lambda is the last argument.
    let c = &calls(l, "fun m() { f(1, name = b) }")[0];
    assert_eq!((c.1, c.2.clone()), (1, vec!["name".into()]));
    assert_eq!(calls(l, "fun m() { a.let { x } }")[0].1, 1);
}
#[test]
fn kotlin_imports_and_literals() {
    let t = imports(
        Language::Kotlin,
        "import java.io.File as F\nimport foo.bar.Baz\nimport a.b.*\n",
    );
    assert_eq!(t.get("F").map(String::as_str), Some("java.io.File"));
    assert_eq!(t.get("Baz").map(String::as_str), Some("foo.bar.Baz"));
    assert_eq!(t.len(), 2);
    let lits = literals(
        Language::Kotlin,
        "fun m() { val a = \"x\"; val b = \"\"\"y\"\"\"; val c = \"z${v}\"; val d = \"w$v\" }",
    );
    assert_eq!(lits, ["x", "y"]);
}
#[test]
fn rust_call_shapes() {
    let l = Language::Rust;
    assert_eq!(path(l, "fn m() { f(a); }", 0), "f");
    assert_eq!(
        path(l, "fn m() { std::fs::read_to_string(a); }", 0),
        "std.fs.read_to_string"
    );
    assert_eq!(path(l, "fn m() { foo::<T>(1); }", 0), "foo");
    assert_eq!(path(l, "fn m() { obj.bar(a).baz(); }", 0), "obj.bar.baz");
    assert_eq!(path(l, "fn m() { self.h(a); }", 0), "self.h");
    assert_eq!(
        path(l, "fn m() { Command::new(\"sh\").arg(a); }", 0),
        "Command.new.arg"
    );
    // A macro is a call: its name is the callee, its tokens are arguments.
    let c = &calls(l, "fn m() { format!(\"x{}\", a); }")[0];
    assert_eq!((c.0.as_deref(), c.1), (Some("format!"), 2));
    assert_eq!(
        path(l, "fn m() { std::println!(\"x\"); }", 0),
        "std.println!"
    );
}
#[test]
fn rust_imports_and_literals() {
    let t = imports(
        Language::Rust,
        "use std::process::Command as Cmd;\nuse std::{fs, io::Read};\nuse a::b::C;\nuse x::*;\n",
    );
    assert_eq!(
        t.get("Cmd").map(String::as_str),
        Some("std.process.Command")
    );
    assert_eq!(t.get("fs").map(String::as_str), Some("std.fs"));
    assert_eq!(t.get("Read").map(String::as_str), Some("std.io.Read"));
    assert_eq!(t.get("C").map(String::as_str), Some("a.b.C"));
    assert_eq!(t.len(), 4);
    let lits = literals(
        Language::Rust,
        "fn m() { let a = \"x\"; let b = r\"y\"; let c = r#\"z\"#; }",
    );
    assert_eq!(lits, ["x", "y", "z"]);
}
#[test]
fn c_call_shapes() {
    let l = Language::C;
    assert_eq!(path(l, "void m() { system(a); }", 0), "system");
    assert_eq!(path(l, "void m() { obj->f.g(a); }", 0), "obj.f.g");
    assert_eq!(calls(l, "void m() { (*fp)(a); }")[0].0, None);
    assert_eq!(calls(l, "void m() { sprintf(buf, \"x\", a); }")[0].1, 3);
    let lits = literals(l, "void m() { char *a = \"x\"; char *b = L\"y\"; }");
    assert_eq!(lits, ["x", "y"]);
    assert!(imports(l, "#include <stdio.h>\n").is_empty());
}
#[test]
fn cpp_call_shapes_and_imports() {
    let l = Language::Cpp;
    assert_eq!(path(l, "void m() { std::system(a); }", 0), "std.system");
    assert_eq!(path(l, "void m() { ptr->bar(a); }", 0), "ptr.bar");
    assert_eq!(path(l, "void m() { this->n(a); }", 0), "this.n");
    assert_eq!(path(l, "void m() { new Foo(a); }", 0), "Foo");
    assert_eq!(path(l, "void m() { Foo<int>::bar(a); }", 0), "Foo.bar");
    assert_eq!(
        path(l, "void m() { std::make_unique<Foo>(a); }", 0),
        "std.make_unique"
    );
    let t = imports(
        l,
        "using Alias = std::string;\nusing std::system;\nnamespace fs = std::filesystem;\nusing namespace std;\n",
    );
    assert_eq!(t.get("Alias").map(String::as_str), Some("std.string"));
    assert_eq!(t.get("system").map(String::as_str), Some("std.system"));
    assert_eq!(t.get("fs").map(String::as_str), Some("std.filesystem"));
    assert_eq!(t.len(), 3);
    assert_eq!(
        literals(l, "void m() { auto a = R\"(raw)\"; auto b = \"x\"; }"),
        ["raw", "x"]
    );
}
#[test]
fn kotlin_taint_follows_templates_and_branches() {
    let l = Language::Kotlin;
    let wrap = |b: &str| format!("fun m() {{ {b} }}");
    assert_eq!(
        hits(l, &wrap("val a = src(); val b = a + \"x\"; sink(b)")),
        1
    );
    assert_eq!(hits(l, &wrap("val a = src(); sink(\"x$a\")")), 1);
    assert_eq!(hits(l, &wrap("val a = src(); sink(\"x${a}\")")), 1);
    assert_eq!(hits(l, &wrap("val a = src(); sink(clean(a))")), 0);
    assert_eq!(hits(l, &wrap("var a = src(); a = \"x\"; sink(a)")), 0);
    assert_eq!(
        hits(
            l,
            &wrap("var a = src(); if (c) { a = \"x\" } else { a = \"y\" }; sink(a)")
        ),
        0
    );
    assert_eq!(
        hits(l, &wrap("var a = src(); if (c) { a = \"x\" }; sink(a)")),
        1
    );
    assert_eq!(
        hits(l, &wrap("val a = if (c) src() else \"y\"; sink(a)")),
        1
    );
    assert_eq!(hits(l, &wrap("for (i in src()) { sink(i) }")), 1);
    assert_eq!(hits(l, &wrap("val o = X(); o.p = src(); sink(o.p)")), 1);
    assert_eq!(hits(l, &wrap("val a = src(); val f = { sink(a) }")), 1);
    assert_eq!(
        hits(l, "fun g() { h(src()) }\nfun h(p: String) { sink(p) }\n"),
        1
    );
    assert_eq!(
        hits(l, "fun id(p: String) = p\nfun g() { sink(id(src())) }\n"),
        1
    );
}
#[test]
fn rust_taint_follows_blocks_macros_and_closures() {
    let l = Language::Rust;
    let wrap = |b: &str| format!("fn m() {{ {b} }}");
    assert_eq!(
        hits(
            l,
            &wrap("let a = src(); let b = format!(\"x{}\", a); sink(b);")
        ),
        1
    );
    assert_eq!(
        hits(
            l,
            &wrap("let a = src(); let b = format!(\"x{a}\"); sink(b);")
        ),
        1
    );
    assert_eq!(hits(l, &wrap("let a = src(); sink(clean(a));")), 0);
    assert_eq!(hits(l, &wrap("let mut a = src(); a = \"x\"; sink(a);")), 0);
    assert_eq!(
        hits(
            l,
            &wrap("let mut a = src(); if c { a = \"x\"; } else { a = \"y\"; } sink(a);")
        ),
        0
    );
    assert_eq!(
        hits(l, &wrap("let mut a = src(); if c { a = \"x\"; } sink(a);")),
        1
    );
    assert_eq!(
        hits(l, &wrap("let a = if c { src() } else { \"y\" }; sink(a);")),
        1
    );
    assert_eq!(hits(l, &wrap("for i in src() { sink(i); }")), 1);
    assert_eq!(hits(l, &wrap("if let Some(x) = src() { sink(x); }")), 1);
    assert_eq!(hits(l, &wrap("let a = src(); let f = |x| sink(a); ")), 1);
    assert_eq!(
        hits(l, &wrap("let mut s = String::new(); s += src(); sink(s);")),
        1
    );
    assert_eq!(hits(l, &wrap("let (x, y) = (src(), \"k\"); sink(y);")), 0);
    // The last expression of a function body is its value.
    assert_eq!(
        hits(
            l,
            "fn id(p: String) -> String { p }\nfn g() { sink(id(src())); }\n"
        ),
        1
    );
    assert_eq!(
        hits(
            l,
            "impl K { fn g(&self) { self.h(src()); } fn h(&self, p: String) { sink(p); } }"
        ),
        1
    );
}
#[test]
fn c_taint_follows_declarators_and_pointers() {
    let l = Language::C;
    let wrap = |b: &str| format!("void m() {{ {b} }}");
    assert_eq!(hits(l, &wrap("char *a = src(); char *b = a; sink(b);")), 1);
    assert_eq!(hits(l, &wrap("char *a = src(), *k = \"x\"; sink(k);")), 0);
    assert_eq!(hits(l, &wrap("char *a = src(); sink(clean(a));")), 0);
    assert_eq!(hits(l, &wrap("char *a = src(); a = \"x\"; sink(a);")), 0);
    assert_eq!(
        hits(
            l,
            &wrap("char *a = src(); if (c) { a = \"x\"; } else { a = \"y\"; } sink(a);")
        ),
        0
    );
    assert_eq!(
        hits(l, &wrap("char *a = src(); if (c) { a = \"x\"; } sink(a);")),
        1
    );
    assert_eq!(hits(l, &wrap("struct S s; s.f = src(); sink(s.f);")), 1);
    assert_eq!(hits(l, &wrap("struct S *s; s->f = src(); sink(s->f);")), 1);
    assert_eq!(
        hits(l, &wrap("char *arr[2]; arr[0] = src(); sink(arr[0]);")),
        1
    );
    assert_eq!(
        hits(
            l,
            &wrap("char *a = src(); char *q = \"\"; q += 1; sink(a);")
        ),
        1
    );
    assert_eq!(hits(l, &wrap("char *a = src(); while (a) { sink(a); }")), 1);
    assert_eq!(
        hits(l, "void g() { h(src()); }\nvoid h(char *p) { sink(p); }\n"),
        1
    );
    assert_eq!(
        hits(
            l,
            "char *id(char *p) { return p; }\nvoid g() { sink(id(src())); }\n"
        ),
        1
    );
}
#[test]
fn cpp_taint_follows_methods_and_range_loops() {
    let l = Language::Cpp;
    let wrap = |b: &str| format!("void m() {{ {b} }}");
    assert_eq!(
        hits(
            l,
            &wrap("std::string a = src(); std::string b = a + \"x\"; sink(b);")
        ),
        1
    );
    assert_eq!(
        hits(l, &wrap("std::string a = src(); a = \"x\"; sink(a);")),
        0
    );
    assert_eq!(
        hits(l, &wrap("std::string a = src(); a += \"z\"; sink(a);")),
        1
    );
    assert_eq!(hits(l, &wrap("for (auto &i : src()) { sink(i); }")), 1);
    assert_eq!(
        hits(
            l,
            &wrap("std::string a = src(); auto f = [&]() { sink(a); };")
        ),
        1
    );
    assert_eq!(
        hits(l, &wrap("auto s = std::make_unique<Foo>(src()); sink(s);")),
        1
    );
    assert_eq!(
        hits(
            l,
            "class K { public: void g() { this->h(src()); } void h(std::string p) { sink(p); } };"
        ),
        1
    );
    // `Type name(args);` constructs an object: a call of `Type` that declares `name`.
    assert_eq!(hits(l, &wrap("std::string a = src(); sink g(a);")), 1);
    assert_eq!(
        hits(l, &wrap("std::string a = src(); sink g(a + \"x\");")),
        1
    );
    assert_eq!(hits(l, &wrap("std::string a(src(1)); sink(a);")), 1);
    assert_eq!(hits(l, &wrap("std::string a = \"x\"; sink g(a);")), 0);
    assert_eq!(
        hits(
            l,
            "void K::g() { h(src()); }\nvoid K::h(std::string p) { sink(p); }\n"
        ),
        1
    );
}
