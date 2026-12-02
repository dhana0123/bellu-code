//! Cross-file interprocedural taint (task 21.26, Req 18.9). Each test writes
//! a small project to a temporary Target, runs the SastEngine the way the
//! Orchestrator does (`prepare`, `wants` and `scan_file` per file, then
//! `finish`) and checks the Findings `finish` reports. Fixtures are written
//! by the Bellu Code team (Req 43.14).
use std::collections::BTreeSet;
use std::fs;
use std::path::PathBuf;
use std::sync::Arc;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::time::Duration;

use bellu_scan_config::Settings;
use bellu_scan_core::{
    ArtifactStore, Budget, BufferSink, Engine, Interest, NetPolicy, RawFinding, ScanContext,
};
use bellu_scan_finding::{Details, RelPath, TraceStepKind};
use bellu_scan_rules::{LoadOptions, RulePack};
use bellu_scan_sast::SastEngine;
use bellu_scan_walker::{FileInput, FileMeta};

const LANGS: &str = "[python, javascript, typescript, go, java, ruby, php, csharp, kotlin]";

fn rule() -> String {
    format!(
        "id: code.test.cross\ntitle: cross\nlanguages: {LANGS}\nmessage: tainted value reaches sink\nseverity: high\ncwe: [CWE-78]\nowasp: [A03:2021]\nauthor: t\nsource: bellu-code-team\ntaint:\n  sources: [ {{ call: src }}, {{ call: Src }} ]\n  sinks: [ {{ call: sink, arg: 0 }}, {{ call: Sink, arg: 0 }} ]\n  sanitizers: [ {{ call: clean }} ]\nexamples:\n  positive: [\"sink(src())\\n\"]\n  negative: [\"sink('a')\\n\"]\n"
    )
}

fn temp_dir(tag: &str) -> PathBuf {
    static N: AtomicUsize = AtomicUsize::new(0);
    let dir = std::env::temp_dir().join(format!(
        "bellu-scan-cross-{tag}-{}-{}",
        std::process::id(),
        N.fetch_add(1, Ordering::Relaxed)
    ));
    fs::create_dir_all(&dir).unwrap();
    dir
}

fn context(root: PathBuf) -> ScanContext {
    let rules = temp_dir("rules");
    fs::write(rules.join("cross.yml"), rule()).unwrap();
    let pack = RulePack::load(&LoadOptions {
        skip_builtin: true,
        user_dir: Some(rules),
        ..LoadOptions::default()
    })
    .unwrap_or_else(|e| panic!("{e}"));
    let selected: BTreeSet<String> = pack.rules().iter().map(|r| r.meta.id.clone()).collect();
    ScanContext {
        settings: Arc::new(Settings::defaults(None)),
        rules: Arc::new(pack),
        selected_rules: Arc::new(selected),
        cache: None,
        artifacts: Arc::new(ArtifactStore::default()),
        net: NetPolicy {
            offline: true,
            proxy_unix: None,
        },
        target_root: root,
    }
}

struct Run {
    /// Findings from the per-file phase.
    per_file: Vec<RawFinding>,
    /// Findings from `finish` (the cross-file pass).
    cross: Vec<RawFinding>,
}

/// Scans `files` like the Orchestrator. `cached` files skip `scan_file` (a
/// warm file cache) but still go through `wants`.
fn run_with(files: &[(&str, &str)], cached: &[&str]) -> Run {
    let root = temp_dir("target");
    let ctx = context(root.clone());
    let engine = SastEngine::new();
    engine.prepare(&ctx).unwrap();
    let mut per = BufferSink::default();
    for (path, text) in files {
        let abs = root.join(path);
        fs::create_dir_all(abs.parent().unwrap()).unwrap();
        fs::write(&abs, text).unwrap();
        let input = FileInput {
            meta: FileMeta {
                path: RelPath::parse(path).unwrap(),
                size: text.len() as u64,
                binary: false,
                minified: false,
                vendored: false,
                generated: false,
            },
            abs_path: abs,
            content: Arc::from(text.as_bytes()),
        };
        if engine.wants(&input.meta) == Interest::Skip || cached.contains(path) {
            continue;
        }
        engine
            .scan_file(
                &ctx,
                &input,
                &Budget::new(Duration::from_secs(60)),
                &mut per,
            )
            .unwrap();
    }
    let mut sink = BufferSink::default();
    engine.finish(&ctx, &mut sink).unwrap();
    let _ = fs::remove_dir_all(&root);
    Run {
        per_file: per.findings,
        cross: sink.findings,
    }
}

fn run(files: &[(&str, &str)]) -> Run {
    run_with(files, &[])
}

/// `(file, line)` of each cross-file Finding, sorted.
fn at(r: &Run) -> Vec<(String, u32)> {
    let mut v: Vec<_> = r
        .cross
        .iter()
        .map(|f| (f.finding.file().as_str().to_owned(), f.finding.start_line()))
        .collect();
    v.sort();
    v
}

/// The trace of the only cross-file Finding as `(file, line, kind)`.
fn trace(r: &Run) -> Vec<(String, u32, TraceStepKind)> {
    assert_eq!(r.cross.len(), 1, "{:?}", at(r));
    let Details::Code(d) = r.cross[0].finding.details() else {
        panic!("not a code finding")
    };
    d.trace
        .iter()
        .map(|s| (s.file.as_str().to_owned(), s.line, s.step))
        .collect()
}

fn s(p: &str, l: u32) -> (String, u32) {
    (p.to_owned(), l)
}

// ---- Python ----

#[test]
fn python_argument_reaches_a_sink_in_an_imported_module() {
    let r = run(&[
        (
            "app/views.py",
            "from app.helpers import run\n\ndef handle():\n    v = src()\n    run(v)\n",
        ),
        ("app/helpers.py", "def run(cmd):\n    sink(cmd)\n"),
    ]);
    // The helper alone has no source, the caller alone has no sink.
    assert!(r.per_file.is_empty());
    assert_eq!(at(&r), [s("app/helpers.py", 2)]);
    let t = trace(&r);
    assert_eq!(
        t.first().unwrap(),
        &("app/views.py".into(), 4, TraceStepKind::Source)
    );
    assert_eq!(
        t.last().unwrap(),
        &("app/helpers.py".into(), 2, TraceStepKind::Sink)
    );
    assert!(
        t.iter()
            .any(|x| x == &("app/views.py".into(), 5, TraceStepKind::Propagate))
    );
    let f = &r.cross[0].finding;
    assert_eq!(f.evidence(), "sink(cmd)");
    assert_eq!(f.rule_id(), "code.test.cross");
}

#[test]
fn python_relative_and_module_imports_resolve() {
    let helper = ("pkg/util.py", "def run(cmd):\n    sink(cmd)\n");
    let rel = run(&[("pkg/a.py", "from .util import run\nrun(src())\n"), helper]);
    assert_eq!(at(&rel), [s("pkg/util.py", 2)]);
    let module = run(&[("pkg/a.py", "import pkg.util as u\nu.run(src())\n"), helper]);
    assert_eq!(at(&module), [s("pkg/util.py", 2)]);
}

#[test]
fn python_source_returned_from_another_file() {
    let r = run(&[
        (
            "app/main.py",
            "from app.inputs import read\nx = read()\nsink(x)\n",
        ),
        ("app/inputs.py", "def read():\n    return src()\n"),
    ]);
    assert_eq!(at(&r), [s("app/main.py", 3)]);
    let t = trace(&r);
    assert_eq!(t[0], ("app/inputs.py".into(), 2, TraceStepKind::Source));
}

#[test]
fn python_clean_argument_and_sanitized_helper_give_nothing() {
    let helper = ("app/helpers.py", "def run(cmd):\n    sink(clean(cmd))\n");
    let r = run(&[
        ("app/v.py", "from app.helpers import run\nrun(src())\n"),
        helper,
    ]);
    assert!(r.cross.is_empty(), "{:?}", at(&r));
    let helper = ("app/helpers.py", "def run(cmd, n):\n    sink(n)\n");
    let r = run(&[
        ("app/v.py", "from app.helpers import run\nrun(src(), 1)\n"),
        helper,
    ]);
    assert!(r.cross.is_empty(), "parameter-sensitive: {:?}", at(&r));
}

#[test]
fn python_unrelated_module_is_not_linked() {
    let r = run(&[
        ("app/v.py", "from other.helpers import run\nrun(src())\n"),
        ("app/helpers.py", "def run(cmd):\n    sink(cmd)\n"),
    ]);
    assert!(r.cross.is_empty(), "{:?}", at(&r));
}

#[test]
fn chains_across_three_files_resolve_in_rounds() {
    let r = run(&[
        ("a.py", "from b import mid\nmid(src())\n"),
        ("b.py", "from c import low\ndef mid(x):\n    low(x)\n"),
        ("c.py", "def low(y):\n    sink(y)\n"),
    ]);
    assert_eq!(at(&r), [s("c.py", 2)]);
    assert_eq!(trace(&r)[0], ("a.py".into(), 2, TraceStepKind::Source));
}

#[test]
fn mutual_recursion_between_files_ends() {
    let r = run(&[
        (
            "a.py",
            "from b import pong\ndef ping(x):\n    pong(x)\n    sink(x)\nping(src())\n",
        ),
        ("b.py", "from a import ping\ndef pong(y):\n    ping(y)\n"),
        ("c.py", "from b import pong\npong(src())\n"),
    ]);
    // The intra-file flow in a.py is reported by scan_file; c.py reaches
    // the sink in a.py through b.py.
    assert_eq!(r.per_file.len(), 1);
    assert_eq!(at(&r), [s("a.py", 4)]);
}

#[test]
fn several_callers_give_one_finding_per_sink() {
    let r = run(&[
        ("x.py", "from h import run\nrun(src())\n"),
        ("y.py", "from h import run\nv = src()\nw = v\nrun(w)\n"),
        ("h.py", "def run(cmd):\n    sink(cmd)\n"),
    ]);
    assert_eq!(at(&r), [s("h.py", 2)]);
    // The shorter path (x.py, no extra step) is kept.
    assert_eq!(trace(&r)[0].0, "x.py");
}

#[test]
fn a_warm_file_cache_does_not_hide_files() {
    let r = run_with(
        &[
            ("app/v.py", "from app.h import run\nrun(src())\n"),
            ("app/h.py", "def run(cmd):\n    sink(cmd)\n"),
        ],
        &["app/v.py", "app/h.py"],
    );
    assert_eq!(at(&r), [s("app/h.py", 2)]);
}

// ---- other languages ----

#[test]
fn javascript_and_typescript_named_and_namespace_imports() {
    let r = run(&[
        (
            "src/a.js",
            "import { run } from './helpers';\nrun(src());\n",
        ),
        (
            "src/helpers.js",
            "export function run(cmd) {\n  sink(cmd);\n}\n",
        ),
    ]);
    assert_eq!(at(&r), [s("src/helpers.js", 2)]);
    let r = run(&[
        ("src/a.ts", "import * as h from './lib/h';\nh.run(src());\n"),
        (
            "src/lib/h.ts",
            "export const run = (cmd: string) => {\n  sink(cmd);\n};\n",
        ),
    ]);
    assert_eq!(at(&r), [s("src/lib/h.ts", 2)]);
    let r = run(&[
        ("a.js", "const { run } = require('./h');\nrun(src());\n"),
        (
            "h.js",
            "function run(cmd) {\n  sink(cmd);\n}\nmodule.exports = { run };\n",
        ),
    ]);
    assert_eq!(at(&r), [s("h.js", 2)]);
}

#[test]
fn go_same_package_and_imported_package() {
    let r = run(&[
        (
            "cmd/main.go",
            "package main\n\nfunc main() {\n\thelper(src())\n}\n",
        ),
        (
            "cmd/util.go",
            "package main\n\nfunc helper(x string) {\n\tsink(x)\n}\n",
        ),
    ]);
    assert_eq!(at(&r), [s("cmd/util.go", 4)]);
    let r = run(&[
        (
            "cmd/main.go",
            "package main\n\nimport \"example.com/app/internal/db\"\n\nfunc main() {\n\tdb.Query(src())\n}\n",
        ),
        (
            "internal/db/db.go",
            "package db\n\nfunc Query(q string) {\n\tsink(q)\n}\n",
        ),
    ]);
    assert_eq!(at(&r), [s("internal/db/db.go", 4)]);
}

#[test]
fn java_static_call_on_a_class_of_the_package() {
    let r = run(&[
        (
            "src/com/x/Main.java",
            "class Main {\n  void go() {\n    Helper.run(src());\n  }\n}\n",
        ),
        (
            "src/com/x/Helper.java",
            "class Helper {\n  static void run(String c) {\n    sink(c);\n  }\n}\n",
        ),
    ]);
    assert_eq!(at(&r), [s("src/com/x/Helper.java", 3)]);
}

#[test]
fn ruby_php_csharp_kotlin() {
    let r = run(&[
        ("app/main.rb", "helper(src())\n"),
        ("app/util.rb", "def helper(x)\n  sink(x)\nend\n"),
    ]);
    assert_eq!(at(&r), [s("app/util.rb", 2)], "ruby");
    let r = run(&[
        ("web/index.php", "<?php\nhelper(src());\n"),
        (
            "web/util.php",
            "<?php\nfunction helper($x) {\n  sink($x);\n}\n",
        ),
    ]);
    assert_eq!(at(&r), [s("web/util.php", 3)], "php");
    let r = run(&[
        (
            "App/Main.cs",
            "class Main {\n  void Go() {\n    Helper.Run(Src());\n  }\n}\n",
        ),
        (
            "App/Helper.cs",
            "class Helper {\n  public static void Run(string c) {\n    Sink(c);\n  }\n}\n",
        ),
    ]);
    assert_eq!(at(&r), [s("App/Helper.cs", 3)], "csharp");
    let r = run(&[
        ("app/Main.kt", "fun go() {\n    helper(src())\n}\n"),
        ("app/Util.kt", "fun helper(x: String) {\n    sink(x)\n}\n"),
    ]);
    assert_eq!(at(&r), [s("app/Util.kt", 2)], "kotlin");
}

#[test]
fn languages_do_not_link_to_each_other() {
    let r = run(&[
        ("app/main.rb", "helper(src())\n"),
        ("app/util.py", "def helper(x):\n    sink(x)\n"),
    ]);
    assert!(r.cross.is_empty(), "{:?}", at(&r));
}
