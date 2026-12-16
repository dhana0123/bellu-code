//! Property tests 76 and 77 (task 21.28): import-alias resolution and
//! cross-file taint. Fixtures are written by the Bellu Code team (Req 43.14).
use std::collections::BTreeSet;
use std::fs;
use std::path::{Path, PathBuf};
use std::sync::Arc;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::time::Duration;

use bellu_scan_config::Settings;
use bellu_scan_core::{
    ArtifactStore, Budget, BufferSink, Engine, Interest, NetPolicy, RawFinding, ScanContext,
};
use bellu_scan_finding::RelPath;
use bellu_scan_rules::{CheckOptions, LoadOptions, Rule, RulePack, SastRule, parse_yaml_rule};
use bellu_scan_sast::{SastEngine, run_example};
use bellu_scan_walker::{FileInput, FileMeta};
use proptest::prelude::*;

// ---- Property 76: import alias resolution ----

fn call_rule(lang: &str, callee: &str) -> SastRule {
    let text = format!(
        "id: code.test.alias\nlanguages: [{lang}]\nmessage: found\nseverity: high\ncwe: [CWE-78]\nowasp: [A03:2021]\nauthor: t\nsource: bellu-code-team\npattern:\n  call: {{ callee: \"{callee}\" }}\n"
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

/// Start lines of the matches of `src`.
fn lines_of(rule: &SastRule, src: &str) -> Vec<usize> {
    let mut v: Vec<usize> = run_example(rule, src)
        .unwrap_or_else(|e| panic!("{e:?}\n{src}"))
        .iter()
        .map(|m| src[..m.start].matches('\n').count())
        .collect();
    v.sort_unstable();
    v
}

/// One callee in one language: the canonical (unaliased) program, programs that
/// reach the same function through an alias (`{A}` is the alias, `{X}` the
/// argument), and programs whose alias names another module.
struct AliasCase {
    lang: &'static str,
    callee: &'static str,
    canonical: &'static str,
    aliased: &'static [&'static str],
    foreign: &'static [&'static str],
}

const CASES: &[AliasCase] = &[
    AliasCase {
        lang: "python",
        callee: "os.system",
        canonical: "import os\nos.system({X})\n",
        aliased: &[
            "import os as {A}\n{A}.system({X})\n",
            "from os import system as {A}\n{A}({X})\n",
            "import os, sys as q\nos.system({X})\n",
        ],
        foreign: &[
            "import sys as {A}\n{A}.system({X})\n",
            "from sys import system as {A}\n{A}({X})\n",
        ],
    },
    AliasCase {
        lang: "python",
        callee: "os.path.join",
        canonical: "import os.path\nos.path.join({X})\n",
        aliased: &[
            "import os.path as {A}\n{A}.join({X})\n",
            "from os import path as {A}\n{A}.join({X})\n",
            "from os.path import join as {A}\n{A}({X})\n",
        ],
        foreign: &["from os.pth import join as {A}\n{A}({X})\n"],
    },
    AliasCase {
        lang: "javascript",
        callee: "child_process.exec",
        canonical: "const child_process = require('child_process');\nchild_process.exec({X});\n",
        aliased: &[
            "import {exec as {A}} from 'child_process';\n{A}({X});\n",
            "const { exec: {A} } = require('child_process');\n{A}({X});\n",
            "const {A} = require('child_process');\n{A}.exec({X});\n",
            "import * as {A} from 'child_process';\n{A}.exec({X});\n",
        ],
        foreign: &[
            "import {exec as {A}} from 'other';\n{A}({X});\n",
            "const { exec: {A} } = require('other');\n{A}({X});\n",
            "import * as {A} from 'other';\n{A}.exec({X});\n",
        ],
    },
    AliasCase {
        lang: "typescript",
        callee: "child_process.exec",
        canonical: "import * as child_process from 'child_process';\nchild_process.exec({X});\n",
        aliased: &[
            "import {exec as {A}} from 'child_process';\n{A}({X});\n",
            "import * as {A} from 'child_process';\n{A}.exec({X});\n",
            "const { exec: {A} } = require('child_process');\n{A}({X});\n",
        ],
        foreign: &["import * as {A} from 'other';\n{A}.exec({X});\n"],
    },
    AliasCase {
        lang: "go",
        callee: "http.Get",
        canonical: "package m\nimport \"net/http\"\nfunc f({X} string) { http.Get({X}) }\n",
        aliased: &[
            "package m\nimport {A} \"net/http\"\nfunc f({X} string) { {A}.Get({X}) }\n",
            "package m\nimport (\n\t\"fmt\"\n\t{A} \"net/http\"\n)\nfunc f({X} string) { {A}.Get({X}); fmt.Println() }\n",
        ],
        foreign: &["package m\nimport {A} \"net/other\"\nfunc f({X} string) { {A}.Get({X}) }\n"],
    },
    AliasCase {
        lang: "csharp",
        callee: "System.Diagnostics.Process.Start",
        canonical: "class K { void F(string {X}) { System.Diagnostics.Process.Start({X}); } }\n",
        aliased: &[
            "using {A} = System.Diagnostics.Process;\nclass K { void F(string {X}) { {A}.Start({X}); } }\n",
            "using System;\nusing {A} = System.Diagnostics.Process;\nclass K { void F(string {X}) { {A}.Start({X}); } }\n",
        ],
        foreign: &[
            "using {A} = System.Other.Process;\nclass K { void F(string {X}) { {A}.Start({X}); } }\n",
        ],
    },
    AliasCase {
        lang: "rust",
        callee: "std.process.Command.new",
        canonical: "fn f() { std::process::Command::new({X}); }\n",
        aliased: &[
            "use std::process::Command as {A};\nfn f() { {A}::new({X}); }\n",
            "use std::process as {A};\nfn f() { {A}::Command::new({X}); }\n",
            "use std::process::{Command as {A}, exit};\nfn f() { {A}::new({X}); }\n",
        ],
        foreign: &["use std::other::Command as {A};\nfn f() { {A}::new({X}); }\n"],
    },
    AliasCase {
        lang: "kotlin",
        callee: "kotlin.io.println",
        canonical: "fun f() { kotlin.io.println({X}) }\n",
        aliased: &["import kotlin.io.println as {A}\nfun f() { {A}({X}) }\n"],
        foreign: &["import kotlin.text.println as {A}\nfun f() { {A}({X}) }\n"],
    },
    AliasCase {
        lang: "php",
        callee: "App.Util.run",
        canonical: "<?php\nApp\\Util\\run($x);\n",
        aliased: &["<?php\nuse App\\Util as {A};\n{A}\\run($x);\n"],
        foreign: &["<?php\nuse Other\\Util as {A};\n{A}\\run($x);\n"],
    },
];

fn ident() -> impl Strategy<Value = String> {
    "[a-z][a-z0-9_]{0,6}".prop_map(|s| format!("zq_{s}"))
}

fn fill(t: &str, alias: &str, arg: &str) -> String {
    t.replace("{A}", alias).replace("{X}", arg)
}

proptest! {
    #![proptest_config(ProptestConfig::with_cases(100))]

    // Feature: bellu-scan, Property 76: Import alias resolution
    /// **Validates: Requirements 18.10**
    #[test]
    fn prop76_import_alias_resolution(
        case in 0..CASES.len(),
        alias in ident(),
        arg in ident(),
        pad in 0usize..3,
    ) {
        let c = &CASES[case];
        let rule = call_rule(c.lang, c.callee);
        // Leading blank lines move the match; they never change the count.
        let pad = "\n".repeat(pad);
        let canon = lines_of(&rule, &format!("{pad}{}", fill(c.canonical, &alias, &arg)));
        prop_assert_eq!(canon.len(), 1, "canonical form of {} must match once", c.callee);
        for t in c.aliased {
            let src = format!("{pad}{}", fill(t, &alias, &arg));
            let got = lines_of(&rule, &src);
            prop_assert_eq!(got.len(), 1, "{}: {}", c.lang, src);
        }
        for t in c.foreign {
            let src = format!("{pad}{}", fill(t, &alias, &arg));
            let got = lines_of(&rule, &src);
            prop_assert!(got.is_empty(), "{}: alias of another module matched: {}", c.lang, src);
        }
    }
}

// ---- Property 77: cross-file taint monotonicity ----

const LANGS: &str = "[python, javascript]";

fn taint_rule() -> String {
    format!(
        "id: code.test.cross\ntitle: cross\nlanguages: {LANGS}\nmessage: tainted value reaches sink\nseverity: high\ncwe: [CWE-78]\nowasp: [A03:2021]\nauthor: t\nsource: bellu-code-team\ntaint:\n  sources: [ {{ call: src }} ]\n  sinks: [ {{ call: sink, arg: 0 }} ]\n  sanitizers: [ {{ call: clean }} ]\nexamples:\n  positive: [\"sink(src())\\n\"]\n  negative: [\"sink('a')\\n\"]\n"
    )
}

fn temp_dir(tag: &str) -> PathBuf {
    static N: AtomicUsize = AtomicUsize::new(0);
    let dir = std::env::temp_dir().join(format!(
        "bellu-scan-props-{tag}-{}-{}",
        std::process::id(),
        N.fetch_add(1, Ordering::Relaxed)
    ));
    fs::create_dir_all(&dir).unwrap();
    dir
}

fn context(root: PathBuf) -> ScanContext {
    context_with(root, &taint_rule())
}

fn context_with(root: PathBuf, rule: &str) -> ScanContext {
    let rules = temp_dir("rules");
    fs::write(rules.join("rule.yml"), rule).unwrap();
    let pack = RulePack::load(&LoadOptions {
        skip_builtin: true,
        user_dir: Some(rules),
        ..LoadOptions::default()
    })
    .unwrap_or_else(|e| panic!("{e}"));
    let selected: BTreeSet<String> = pack.rules().iter().map(|r| r.meta.id.clone()).collect();
    ScanContext {
        walk: Default::default(),
        progress: None,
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

/// Scans like the Orchestrator and returns the `(file, line)` of each
/// Finding of the cross-file pass (`finish`).
fn cross_findings(files: &[(String, String)]) -> BTreeSet<(String, u32)> {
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
        if engine.wants(&input.meta) == Interest::Skip {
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
    let at = |r: &RawFinding| (r.finding.file().as_str().to_owned(), r.finding.start_line());
    // A chain has no flow inside one file, so scan_file reports nothing.
    assert!(per.findings.is_empty(), "{:?}", per.findings.len());
    sink.findings.iter().map(at).collect()
}

#[derive(Debug, Clone, Copy)]
enum Lang {
    Python,
    JavaScript,
}

impl Lang {
    fn ext(self) -> &'static str {
        match self {
            Lang::Python => "py",
            Lang::JavaScript => "js",
        }
    }
}

/// `files` files `c_0 .. c_{n-1}`: `c_0` passes a source to `f1` of `c_1`,
/// each middle file hands its argument on, the last one reaches the sink.
/// `sanitize` wraps the value in `clean(..)` after file `k` (the call that
/// leaves file `k`, or the sink call for the last file).
fn chain(lang: Lang, n: usize, sanitize: Option<usize>) -> Vec<(String, String)> {
    let name = |i: usize| format!("c_{i}.{}", lang.ext());
    let wrap = |k: usize, v: &str| match sanitize {
        Some(s) if s == k => format!("clean({v})"),
        _ => v.to_owned(),
    };
    let mut out = Vec::new();
    for i in 0..n {
        let text = match (lang, i) {
            (Lang::Python, 0) => format!("from c_1 import f1\nf1({})\n", wrap(0, "src()")),
            (Lang::Python, i) if i + 1 == n => {
                format!("def f{i}(x):\n    sink({})\n", wrap(i, "x"))
            }
            (Lang::Python, i) => format!(
                "from c_{} import f{}\ndef f{i}(x):\n    f{}({})\n",
                i + 1,
                i + 1,
                i + 1,
                wrap(i, "x")
            ),
            (Lang::JavaScript, 0) => {
                format!("import {{ f1 }} from './c_1';\nf1({});\n", wrap(0, "src()"))
            }
            (Lang::JavaScript, i) if i + 1 == n => {
                format!(
                    "export function f{i}(x) {{\n  sink({});\n}}\n",
                    wrap(i, "x")
                )
            }
            (Lang::JavaScript, i) => format!(
                "import {{ f{} }} from './c_{}';\nexport function f{i}(x) {{\n  f{}({});\n}}\n",
                i + 1,
                i + 1,
                i + 1,
                wrap(i, "x")
            ),
        };
        out.push((name(i), text));
    }
    out
}

/// Files unrelated to the chain: other modules, other names, another language.
fn noise(k: usize, kind: u8) -> (String, String) {
    match kind {
        0 => (
            format!("noise/n{k}.py"),
            format!("def helper_{k}(x):\n    return x\nhelper_{k}(1)\n"),
        ),
        1 => (
            format!("noise/n{k}.js"),
            format!("export function helper_{k}(x) {{\n  return x;\n}}\n"),
        ),
        2 => (
            format!("noise/m{k}.py"),
            format!("from noise.n{k} import helper_{k}\nhelper_{k}(src_value)\n"),
        ),
        _ => (format!("noise/n{k}.txt"), format!("plain text {k}\n")),
    }
}

proptest! {
    #![proptest_config(ProptestConfig::with_cases(64))]

    // Feature: bellu-scan, Property 77: Cross-file taint monotonicity
    /// **Validates: Requirements 18.9**
    #[test]
    fn prop77_cross_file_taint_monotonicity(
        python in any::<bool>(),
        n in 2usize..=5,
        sanitize in prop::option::of(0usize..5),
        extra in prop::collection::vec(0u8..4, 0..5),
    ) {
        let lang = if python { Lang::Python } else { Lang::JavaScript };
        let sanitize = sanitize.map(|k| k % n);
        let base_files = chain(lang, n, sanitize);
        let last = format!("c_{}.{}", n - 1, lang.ext());
        let base = cross_findings(&base_files);

        // A chain of up to four hops is found at its sink; a sanitizer on
        // any hop removes it.
        let want: BTreeSet<(String, u32)> = if sanitize.is_some() {
            BTreeSet::new()
        } else {
            BTreeSet::from([(last, 2)])
        };
        prop_assert_eq!(&base, &want);

        // Unrelated files never remove a Finding, and add none here.
        let mut files = base_files.clone();
        files.extend(extra.iter().enumerate().map(|(k, kind)| noise(k, *kind)));
        let more = cross_findings(&files);
        prop_assert!(base.is_subset(&more), "{:?} not in {:?}", base, more);
        prop_assert_eq!(&more, &base);
    }
}

// ---- Property 78: generic-mode glob scoping ----

/// A file glob of a generic-mode rule and the paths it selects, written
/// without the glob library: `*` stays in one segment, a glob with no `/`
/// matches at any depth.
#[derive(Debug, Clone)]
enum Glob {
    /// `*.ext`
    Ext(String),
    /// `name`
    Name(&'static str),
    /// `dir/**`
    Under(&'static str),
    /// `dir/*.ext`
    Direct(&'static str, String),
    /// `dir/**/*.ext`
    Deep(&'static str, String),
}

impl Glob {
    fn text(&self) -> String {
        match self {
            Glob::Ext(e) => format!("*.{e}"),
            Glob::Name(n) => (*n).to_owned(),
            Glob::Under(d) => format!("{d}/**"),
            Glob::Direct(d, e) => format!("{d}/*.{e}"),
            Glob::Deep(d, e) => format!("{d}/**/*.{e}"),
        }
    }

    fn selects(&self, path: &str) -> bool {
        let base = path.rsplit('/').next().unwrap_or(path);
        match self {
            Glob::Ext(e) => base.ends_with(&format!(".{e}")),
            Glob::Name(n) => base == *n,
            Glob::Under(d) => path
                .strip_prefix(&format!("{d}/"))
                .is_some_and(|r| !r.is_empty()),
            Glob::Direct(d, e) => path
                .strip_prefix(&format!("{d}/"))
                .is_some_and(|r| !r.contains('/') && r.ends_with(&format!(".{e}"))),
            Glob::Deep(d, e) => {
                path.starts_with(&format!("{d}/")) && base.ends_with(&format!(".{e}"))
            }
        }
    }
}

/// Extensions and names that no tree-sitter grammar claims.
const EXTS: &[&str] = &["conf", "cfg", "tpl", "dat", "ini"];
const DIRS: &[&str] = &["src", "conf", "deploy"];
const NAMES: &[&str] = &["settings.dat", "app.conf", "readme"];

fn ext() -> impl Strategy<Value = String> {
    prop::sample::select(EXTS).prop_map(str::to_owned)
}

fn glob() -> impl Strategy<Value = Glob> {
    prop_oneof![
        ext().prop_map(Glob::Ext),
        prop::sample::select(NAMES).prop_map(Glob::Name),
        prop::sample::select(DIRS).prop_map(Glob::Under),
        (prop::sample::select(DIRS), ext()).prop_map(|(d, e)| Glob::Direct(d, e)),
        (prop::sample::select(DIRS), ext()).prop_map(|(d, e)| Glob::Deep(d, e)),
    ]
}

fn path() -> impl Strategy<Value = String> {
    let dir = prop_oneof![
        Just(String::new()),
        prop::sample::select(DIRS).prop_map(|d| format!("{d}/")),
        prop::sample::select(DIRS).prop_map(|d| format!("{d}/deep/")),
        prop::sample::select(DIRS).prop_map(|d| format!("x/{d}/")),
    ];
    let base = prop_oneof![
        ("[a-z]{1,3}", ext()).prop_map(|(s, e)| format!("{s}.{e}")),
        prop::sample::select(NAMES).prop_map(str::to_owned),
    ];
    (dir, base).prop_map(|(d, b)| format!("{d}{b}"))
}

fn generic_rule(globs: &[Glob]) -> String {
    let files: Vec<String> = globs.iter().map(|g| format!("{:?}", g.text())).collect();
    format!(
        "id: code.test.generic\ntitle: generic\nlanguages: [generic]\nmessage: token found\nseverity: low\ncwe: [CWE-200]\nowasp: [\"A05:2021\"]\nauthor: t\nsource: bellu-code-team\nfiles: [{}]\ngeneric:\n  regex: 'TOKEN'\nexamples:\n  positive: [\"TOKEN\\n\"]\n  negative: [\"x\\n\"]\n",
        files.join(", ")
    )
}

fn generic_findings(rule: &str, paths: &[String]) -> Vec<(String, bool)> {
    let root = temp_dir("generic");
    let ctx = context_with(root, rule);
    let engine = SastEngine::new();
    engine.prepare(&ctx).unwrap();
    let mut sink = BufferSink::default();
    for p in paths {
        let text = "first\nTOKEN here\nlast\n";
        let input = FileInput {
            meta: FileMeta {
                path: RelPath::parse(p).unwrap(),
                size: text.len() as u64,
                binary: false,
                minified: false,
                vendored: false,
                generated: false,
            },
            abs_path: PathBuf::from(p),
            content: Arc::from(text.as_bytes()),
        };
        engine
            .scan_file(
                &ctx,
                &input,
                &Budget::new(Duration::from_secs(60)),
                &mut sink,
            )
            .unwrap();
    }
    sink.findings
        .iter()
        .map(|r| {
            let f = &r.finding;
            (
                f.file().as_str().to_owned(),
                f.tags().contains("generic-mode") && f.start_line() == 2,
            )
        })
        .collect()
}

proptest! {
    #![proptest_config(ProptestConfig::with_cases(64))]

    // Feature: bellu-scan, Property 78: Generic-mode glob scoping
    /// **Validates: Requirements 20.1, 20.2, 20.3**
    #[test]
    fn prop78_generic_mode_glob_scoping(
        globs in prop::collection::vec(glob(), 1..4),
        paths in prop::collection::btree_set(path(), 1..8),
    ) {
        let paths: Vec<String> = paths.into_iter().collect();
        let rule = generic_rule(&globs);
        let got = generic_findings(&rule, &paths);
        // The walker's compiled globs agree with the model, so the Rule and
        // an Ignore_File give the same meaning to the same text.
        let walker = bellu_scan_walker::IgnoreGlobs::new(
            &globs.iter().map(Glob::text).collect::<Vec<_>>(),
        )
        .unwrap();
        let want: Vec<&String> = paths
            .iter()
            .filter(|p| globs.iter().any(|g| g.selects(p)))
            .collect();
        for p in &paths {
            prop_assert_eq!(walker.matches_file(p), globs.iter().any(|g| g.selects(p)), "walker: {}", p);
        }
        // One tagged Finding on the matching line of each selected file, and none elsewhere.
        prop_assert!(got.iter().all(|(_, ok)| *ok), "{:?}", got);
        let mut files: Vec<&String> = got.iter().map(|(f, _)| f).collect();
        files.sort();
        prop_assert_eq!(files, want, "globs {:?}", globs);
    }
}

proptest! {
    #![proptest_config(ProptestConfig::with_cases(100))]

    // Feature: bellu-scan, Property 78: Generic-mode glob scoping
    /// **Validates: Requirements 20.4**
    #[test]
    fn prop78_generic_rule_without_a_glob_is_rejected_with_its_id(
        name in "[a-z]{1,8}",
        empty_list in any::<bool>(),
    ) {
        let id = format!("code.test.{name}");
        let files = if empty_list { "files: []\n" } else { "" };
        let text = format!(
            "id: {id}\nlanguages: [generic]\nmessage: m\nseverity: low\ncwe: [CWE-200]\nowasp: [\"A05:2021\"]\nauthor: t\nsource: bellu-code-team\n{files}generic:\n  regex: 'TOKEN'\n"
        );
        let err = parse_yaml_rule(
            &text,
            Path::new("rule.yml"),
            CheckOptions { require_examples: false },
        )
        .expect_err("a generic rule without a glob must not load");
        prop_assert!(
            err.iter().any(|e| e.to_string().contains(&id)),
            "{:?}",
            err.iter().map(ToString::to_string).collect::<Vec<_>>()
        );
    }
}
