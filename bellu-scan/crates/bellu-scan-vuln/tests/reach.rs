//! Symbol-level reachability (Req 16.8-16.10, 31.6) and `--fix-suggestions`
//! (Req 16.11). Fixtures are small source trees written for these tests.
use bellu_scan_config::Settings;
use bellu_scan_core::{ArtifactStore, BufferSink, Engine, NetPolicy, ScanContext};
use bellu_scan_finding::{Details, Package, Reachable, RelPath, Relationship};
use bellu_scan_rules::{LoadOptions, RulePack};
use bellu_scan_vuln::reach::{Analyzer, GoImport, Symbols, Verdict, combine, symbols_of};
use bellu_scan_vuln::{
    HttpRequest, HttpResponse, Transport, TransportError, VulnEngine, render_fix_suggestions,
    suggest_fixes,
};
use proptest::prelude::*;
use serde_json::{Value, json};
use std::collections::BTreeSet;
use std::path::{Path, PathBuf};
use std::sync::Arc;
use std::time::Duration;
struct Project(PathBuf);
impl Project {
    fn new(name: &str) -> Self {
        let dir = std::env::temp_dir().join(format!("bellu-reach-{name}-{}", std::process::id()));
        let _ = std::fs::remove_dir_all(&dir);
        std::fs::create_dir_all(&dir).unwrap();
        Project(dir)
    }
    fn file(&self, rel: &str, text: &str) -> &Self {
        let p = self.0.join(rel);
        std::fs::create_dir_all(p.parent().unwrap()).unwrap();
        std::fs::write(p, text).unwrap();
        self
    }
}
impl Drop for Project {
    fn drop(&mut self) {
        let _ = std::fs::remove_dir_all(&self.0);
    }
}
struct Fake(Value);
impl Transport for Fake {
    fn send(&self, req: &HttpRequest) -> Result<HttpResponse, TransportError> {
        let body: Value = serde_json::from_slice(&req.body).unwrap();
        let results: Vec<Value> = body["queries"]
            .as_array()
            .unwrap()
            .iter()
            .map(|q| json!({"purl": q["purl"], "status": "ok", "advisories": [self.0.clone()], "next_page_token": null}))
            .collect();
        Ok(HttpResponse {
            status: 200,
            body: serde_json::to_vec(
                &json!({"schema": 1, "generated_at": "2025-01-01T00:00:00Z", "results": results}),
            )
            .unwrap(),
        })
    }
}
fn package(ty: &str, name: &str, version: &str) -> Package {
    Package {
        name: name.to_owned(),
        version: version.to_owned(),
        ecosystem: ty.to_owned(),
        purl: format!("pkg:{ty}/{name}@{version}"),
        cpe: None,
        relationship: Relationship::Direct,
        source_file: RelPath::parse("lock").unwrap(),
        licenses: Vec::new(),
        tags: Vec::new(),
    }
}
/// Runs the Vuln Engine on `pkg` against the single advisory `adv`.
fn run(root: &Path, pkg: Package, adv: Value, budget: Option<Duration>) -> BufferSink {
    let mut settings = Settings::defaults(None);
    settings.vuln.bskg_url = Some("https://bskg.test/v1".to_owned());
    settings.vuln.bskg_key = Some(bellu_scan_config::Secret::new("sk-test-0123456789"));
    let pack = RulePack::load(&LoadOptions {
        skip_builtin: true,
        ..LoadOptions::default()
    })
    .unwrap_or_else(|e| panic!("{e}"));
    let artifacts = ArtifactStore::default();
    artifacts.add(bellu_scan_core::Artifact::Packages(vec![pkg]));
    let ctx = ScanContext {
        walk: Default::default(),
        progress: None,
        settings: Arc::new(settings),
        rules: Arc::new(pack),
        selected_rules: Arc::new(BTreeSet::new()),
        cache: None,
        artifacts: Arc::new(artifacts),
        net: NetPolicy {
            offline: false,
            proxy_unix: None,
        },
        target_root: root.to_path_buf(),
    };
    let mut engine = VulnEngine::with_transport(Arc::new(Fake(adv)));
    if let Some(b) = budget {
        engine = engine.with_reachability(b);
    }
    let mut sink = BufferSink::default();
    engine.finish(&ctx, &mut sink).unwrap();
    sink
}
fn reachable(sink: &BufferSink) -> Option<Reachable> {
    assert_eq!(sink.findings.len(), 1);
    let Details::Vulnerability(d) = sink.findings[0].finding.details() else {
        panic!("kind")
    };
    d.reachable
}
const MODULE: &str = "example.com/vuln";
fn go_advisory(symbols: Value) -> Value {
    json!({"id": "GO-2024-0001", "aliases": ["CVE-2024-1"], "summary": "x",
        "affected": [{"package": {"ecosystem": "Go", "name": MODULE},
            "ranges": [{"type": "SEMVER", "events": [{"introduced": "0"}, {"fixed": "1.2.0"}]}],
            "ecosystem_specific": {"imports": [{"path": MODULE, "symbols": symbols}]}}]})
}
fn go_run(p: &Project, symbols: Value) -> Option<Reachable> {
    let sink = run(
        &p.0,
        package("golang", MODULE, "1.0.0"),
        go_advisory(symbols),
        Some(Duration::from_secs(60)),
    );
    reachable(&sink)
}
const GO_MOD: &str = "module example.com/app\n\ngo 1.21\n\nrequire example.com/vuln v1.0.0\n";
const VULN_PKG: &str = "package vuln\n\nfunc Parse() {}\nfunc Other() { helper() }\nfunc helper() {}\ntype Dec struct{}\nfunc (d *Dec) Decode() {}\nfunc (d *Dec) Safe() {}\n";
#[test]
fn go_direct_call_is_reachable() {
    let p = Project::new("go-yes");
    p.file("go.mod", GO_MOD).file(
        "main.go",
        "package main\n\nimport \"example.com/vuln\"\n\nfunc main() { run() }\nfunc run() { vuln.Parse() }\n",
    );
    assert_eq!(go_run(&p, json!(["Parse"])), Some(Reachable::Yes));
}
#[test]
fn go_call_in_a_function_nothing_calls_is_not_counted() {
    let p = Project::new("go-dead");
    p.file("go.mod", GO_MOD)
        .file(
            "main.go",
            "package main\n\nimport \"example.com/vuln\"\n\nfunc main() {}\nfunc dead() { vuln.Parse() }\n",
        );
    // The dependency source is not here, so "not called" cannot be proven.
    assert_eq!(go_run(&p, json!(["Parse"])), Some(Reachable::Unknown));
}
#[test]
fn go_vendored_source_proves_reachable_and_not_reachable() {
    let p = Project::new("go-vendor");
    p.file("go.mod", GO_MOD)
        .file(
            "vendor/modules.txt",
            "# example.com/vuln v1.0.0\nexample.com/vuln\n",
        )
        .file("vendor/example.com/vuln/vuln.go", VULN_PKG)
        .file(
            "main.go",
            "package main\n\nimport v \"example.com/vuln\"\n\nfunc main() { v.Other() }\n",
        );
    assert_eq!(go_run(&p, json!(["Parse"])), Some(Reachable::No));
    assert_eq!(go_run(&p, json!(["Other"])), Some(Reachable::Yes));
    // `helper` is reached through `Other`, a method is not.
    assert_eq!(go_run(&p, json!(["Dec.Decode"])), Some(Reachable::No));
    p.file(
        "main.go",
        "package main\n\nimport v \"example.com/vuln\"\n\nfunc main() { var d v.Dec; d.Decode() }\n",
    );
    assert_eq!(go_run(&p, json!(["(*Dec).Decode"])), Some(Reachable::Yes));
    assert_eq!(go_run(&p, json!(["Dec.Safe"])), Some(Reachable::No));
}
#[test]
fn go_names_in_comments_and_strings_are_not_calls() {
    let p = Project::new("go-masked");
    p.file("go.mod", GO_MOD)
        .file("vendor/modules.txt", "# example.com/vuln v1.0.0\n")
        .file("vendor/example.com/vuln/vuln.go", VULN_PKG)
        .file(
            "main.go",
            "package main\n\nimport \"example.com/vuln\"\n\nvar _ = vuln.Other\n\nfunc main() {\n\t// vuln.Parse()\n\t_ = \"vuln.Parse()\"\n}\n",
        );
    assert_eq!(go_run(&p, json!(["Parse"])), Some(Reachable::No));
}
#[test]
fn go_library_roots_are_its_exported_functions() {
    let p = Project::new("go-lib");
    p.file("go.mod", GO_MOD).file(
        "lib.go",
        "package lib\n\nimport \"example.com/vuln\"\n\nfunc Public() { vuln.Parse() }\nfunc private() {}\n",
    );
    assert_eq!(go_run(&p, json!(["Parse"])), Some(Reachable::Yes));
}
#[test]
fn rust_paths_use_lists_and_methods() {
    let p = Project::new("rust-yes");
    p.file("Cargo.toml", "[package]\nname = \"app\"\nversion = \"0.1.0\"\n")
        .file(
            "src/main.rs",
            "use badcrate::{decode as dec, Parser};\n\nfn main() { go(); }\nfn go() { dec(); let p = Parser::new(); p.run(); }\nfn dead() { badcrate::danger(); }\n",
        );
    let run_rs = |syms: Value| {
        let adv = json!({"id": "RUSTSEC-2024-0001", "aliases": [], "summary": "x",
            "affected": [{"package": {"ecosystem": "crates.io", "name": "badcrate"},
                "ranges": [{"type": "SEMVER", "events": [{"introduced": "0"}, {"fixed": "1.2.0"}]}],
                "ecosystem_specific": syms}]});
        reachable(&run(
            &p.0,
            package("cargo", "badcrate", "1.0.0"),
            adv,
            Some(Duration::from_secs(60)),
        ))
    };
    assert_eq!(
        run_rs(json!({"affects": {"functions": ["badcrate::codec::decode"]}})),
        Some(Reachable::Yes)
    );
    assert_eq!(
        run_rs(json!({"affected_functions": ["badcrate::Parser::run"]})),
        Some(Reachable::Yes)
    );
    // Only called from a function nothing reaches, and no vendored source.
    assert_eq!(
        run_rs(json!({"affected_functions": ["badcrate::danger"]})),
        Some(Reachable::Unknown)
    );
}
#[test]
fn rust_vendored_crates_give_a_definite_no() {
    let p = Project::new("rust-vendor");
    p.file(
        "Cargo.toml",
        "[package]\nname = \"app\"\nversion = \"0.1.0\"\n",
    )
    .file("src/main.rs", "fn main() { badcrate::safe(); }\n")
    .file(
        "vendor/badcrate/Cargo.toml",
        "[package]\nname = \"badcrate\"\nversion = \"1.0.0\"\n",
    )
    .file(
        "vendor/badcrate/src/lib.rs",
        "pub fn safe() {}\npub fn danger() {}\npub fn caller() { danger(); }\n",
    );
    let go = |f: &str| {
        let adv = json!({"id": "RUSTSEC-2024-0002", "aliases": [], "summary": "x",
            "affected": [{"package": {"ecosystem": "crates.io", "name": "badcrate"},
                "ranges": [{"type": "SEMVER", "events": [{"introduced": "0"}, {"fixed": "1.2.0"}]}],
                "ecosystem_specific": {"affected_functions": [f]}}]});
        reachable(&run(
            &p.0,
            package("cargo", "badcrate", "1.0.0"),
            adv,
            Some(Duration::from_secs(60)),
        ))
    };
    assert_eq!(go("badcrate::danger"), Some(Reachable::No));
    assert_eq!(go("badcrate::caller"), Some(Reachable::No));
    assert_eq!(go("badcrate::safe"), Some(Reachable::Yes));
    p.file("src/main.rs", "fn main() { badcrate::caller(); }\n");
    assert_eq!(go("badcrate::danger"), Some(Reachable::Yes));
}
#[test]
fn test_code_is_not_part_of_the_program() {
    let p = Project::new("rust-test-mod");
    p.file(
        "Cargo.toml",
        "[package]\nname = \"app\"\nversion = \"0.1.0\"\n",
    )
    .file(
        "src/main.rs",
        "fn main() {}\n#[cfg(test)]\nmod tests { fn t() { badcrate::danger(); } }\n",
    );
    let adv = json!({"id": "RUSTSEC-2024-0003", "aliases": [], "summary": "x",
        "affected": [{"package": {"ecosystem": "crates.io", "name": "badcrate"},
            "ranges": [{"type": "SEMVER", "events": [{"introduced": "0"}, {"fixed": "1.2.0"}]}],
            "ecosystem_specific": {"affected_functions": ["badcrate::danger"]}}]});
    let sink = run(
        &p.0,
        package("cargo", "badcrate", "1.0.0"),
        adv,
        Some(Duration::from_secs(60)),
    );
    assert_eq!(reachable(&sink), Some(Reachable::Unknown));
}
#[test]
fn unknown_without_symbols_or_support_and_absent_when_off() {
    let p = Project::new("unknown");
    p.file("go.mod", GO_MOD)
        .file("main.go", "package main\nfunc main() {}\n");
    // Advisory without symbol data.
    let mut adv = go_advisory(json!(["Parse"]));
    adv["affected"][0]
        .as_object_mut()
        .unwrap()
        .remove("ecosystem_specific");
    let s = run(
        &p.0,
        package("golang", MODULE, "1.0.0"),
        adv,
        Some(Duration::from_secs(60)),
    );
    assert_eq!(reachable(&s), Some(Reachable::Unknown));
    // An ecosystem without support.
    let npm = json!({"id": "GHSA-x", "aliases": [], "summary": "x",
        "affected": [{"package": {"ecosystem": "npm", "name": "lodash"},
            "ranges": [{"type": "SEMVER", "events": [{"introduced": "0"}, {"fixed": "2.0.0"}]}]}]});
    let s = run(
        &p.0,
        package("npm", "lodash", "1.0.0"),
        npm.clone(),
        Some(Duration::from_secs(60)),
    );
    assert_eq!(reachable(&s), Some(Reachable::Unknown));
    // Analysis off: the field is absent.
    let s = run(&p.0, package("npm", "lodash", "1.0.0"), npm, None);
    assert_eq!(reachable(&s), None);
}
#[test]
fn an_exhausted_budget_gives_unknown_and_a_warning() {
    let p = Project::new("budget");
    p.file("go.mod", GO_MOD).file(
        "main.go",
        "package main\n\nimport \"example.com/vuln\"\n\nfunc main() { vuln.Parse() }\n",
    );
    let s = run(
        &p.0,
        package("golang", MODULE, "1.0.0"),
        go_advisory(json!(["Parse"])),
        Some(Duration::ZERO),
    );
    assert_eq!(reachable(&s), Some(Reachable::Unknown));
    assert!(
        s.warnings
            .iter()
            .any(|w| w.code == "vuln_reachability_timeout")
    );
}
#[test]
fn analysis_runs_no_project_code_and_follows_no_links() {
    let p = Project::new("inert");
    let marker = p.0.join("RAN");
    p.file("go.mod", GO_MOD)
        .file(
            "main.go",
            &format!(
                "package main\n\n//go:generate touch {m}\nimport \"example.com/vuln\"\n\nfunc main() {{ _ = vuln.Other }}\n",
                m = marker.display()
            ),
        )
        .file("Cargo.toml", "[package]\nname = \"app\"\n")
        .file(
            "build.rs",
            &format!("fn main() {{ std::fs::write(\"{}\", \"x\").unwrap(); }}\n", marker.display()),
        )
        .file("src/main.rs", "fn main() {}\n");
    let syms = Symbols::Go(vec![bellu_scan_vuln::reach::GoImport {
        path: MODULE.to_owned(),
        symbols: vec!["Parse".to_owned()],
    }]);
    #[cfg(unix)]
    {
        // Only a linked directory calls the symbol; links are not followed.
        let outside = Project::new("inert-outside");
        outside.file(
            "hidden.go",
            "package main\nimport \"example.com/vuln\"\nfunc main() { vuln.Parse() }\n",
        );
        std::os::unix::fs::symlink(&outside.0, p.0.join("link")).unwrap();
        let mut a = Analyzer::new(p.0.clone(), Duration::from_secs(60));
        assert_eq!(a.verdict(&syms), Verdict::Unknown);
    }
    let mut a = Analyzer::new(p.0.clone(), Duration::from_secs(60));
    let _ = a.verdict(&syms);
    assert!(!marker.exists(), "no project code or build script may run");
}
#[test]
fn symbols_are_read_from_go_and_rust_advisories_only() {
    let adv: bellu_scan_vuln::Advisory =
        serde_json::from_value(go_advisory(json!(["A", "T.M"]))).unwrap();
    let Some(Symbols::Go(v)) = symbols_of("Go", MODULE, &adv) else {
        panic!("go symbols")
    };
    assert_eq!(v[0].symbols, ["A", "T.M"]);
    assert_eq!(symbols_of("Go", "other/module", &adv), None);
    assert_eq!(symbols_of("npm", MODULE, &adv), None);
    // A package listed without symbols means the whole package: no symbol data.
    let all: bellu_scan_vuln::Advisory = serde_json::from_value(go_advisory(json!([]))).unwrap();
    assert_eq!(symbols_of("Go", MODULE, &all), None);
}
fn vuln_findings(
    fixed: &[(&str, &str)],
    installed: &str,
) -> (Vec<bellu_scan_finding::Finding>, Vec<Package>) {
    // One finding per advisory, built by the engine from synthetic advisories.
    let mut out = Vec::new();
    let pkg = package("npm", "lodash", installed);
    for (id, fix) in fixed {
        let mut events = vec![json!({"introduced": "0"})];
        if !fix.is_empty() {
            events.push(json!({"fixed": fix}));
        }
        let adv = json!({"id": id, "aliases": [], "summary": "x",
            "affected": [{"package": {"ecosystem": "npm", "name": "lodash"},
                "ranges": [{"type": "SEMVER", "events": events}]}]});
        let s = run(Path::new("."), pkg.clone(), adv, None);
        out.extend(s.findings.into_iter().map(|r| r.finding));
    }
    (out, vec![pkg])
}
#[test]
fn fix_suggestion_is_the_lowest_version_that_fixes_every_advisory() {
    let (findings, packages) = vuln_findings(
        &[("GHSA-a", "4.17.19"), ("GHSA-b", "4.17.21"), ("GHSA-c", "")],
        "4.17.10",
    );
    let list = suggest_fixes(&findings, &packages);
    assert_eq!(list.len(), 1);
    assert_eq!(list[0].to.as_deref(), Some("4.17.21"));
    assert_eq!(list[0].fixes, ["GHSA-a", "GHSA-b"]);
    assert_eq!(list[0].unfixed, ["GHSA-c"]);
    let text = render_fix_suggestions(&list);
    assert!(
        text.contains("lock\n  - lodash 4.17.10\n  + lodash 4.17.21   # fixes GHSA-a, GHSA-b\n"),
        "{text}"
    );
    assert!(
        text.contains("! lodash 4.17.10: no fixed version known for GHSA-c"),
        "{text}"
    );
}
#[test]
fn fix_suggestions_with_nothing_vulnerable_say_so() {
    assert_eq!(
        render_fix_suggestions(&suggest_fixes(&[], &[])),
        "Fix suggestions: no vulnerable packages.\n"
    );
}

proptest::proptest! {
    #![proptest_config(proptest::prelude::ProptestConfig::with_cases(24))]
    /// Whatever the source text is, the analysis neither panics nor claims
    /// `false` without vendored dependency source.
    #[test]
    fn arbitrary_source_never_gives_false_without_vendored_source(go in "[ -~\\n\\t]{0,300}", rs in "[ -~\\n\\t]{0,300}") {
        let p = Project::new("prop");
        p.file("go.mod", GO_MOD).file("main.go", &format!("package main\n{go}")).file("Cargo.toml", "[package]\nname = \"app\"\n").file("src/main.rs", &rs);
        let mut a = Analyzer::new(p.0.clone(), Duration::from_secs(60));
        let g = Symbols::Go(vec![bellu_scan_vuln::reach::GoImport { path: MODULE.to_owned(), symbols: vec!["Parse".to_owned()] }]);
        let r = Symbols::Rust(vec!["badcrate::danger".to_owned()]);
        proptest::prop_assert_ne!(a.verdict(&g), Verdict::No);
        proptest::prop_assert_ne!(a.verdict(&r), Verdict::No);
    }
}

// ------------------------------------------------------------ Property 83

fn verdict_strategy() -> impl Strategy<Value = Verdict> {
    prop::sample::select(vec![Verdict::Yes, Verdict::No, Verdict::Unknown])
}

/// A vendored Go project whose `main` calls only `Other`, so the dependency
/// source is complete and an uncalled symbol is a definite `No`.
fn vendored_go_project(name: &str) -> Project {
    let p = Project::new(name);
    p.file("go.mod", GO_MOD)
        .file(
            "vendor/modules.txt",
            "# example.com/vuln v1.0.0\nexample.com/vuln\n",
        )
        .file("vendor/example.com/vuln/vuln.go", VULN_PKG)
        .file(
            "main.go",
            "package main\n\nimport v \"example.com/vuln\"\n\nfunc main() { v.Other() }\n",
        );
    p
}

fn go_symbols(symbol: &str) -> Symbols {
    Symbols::Go(vec![GoImport {
        path: MODULE.to_owned(),
        symbols: vec![symbol.to_owned()],
    }])
}

proptest! {
    #![proptest_config(ProptestConfig::with_cases(100))]

    // Feature: bellu-scan, Property 83: Reachability budget
    /// **Validates: Requirements 16.8, 16.9, 16.10**
    ///
    /// `combine` is `Yes` when any answer is `Yes`, `No` when the list is
    /// not empty and every answer is `No`, and `Unknown` otherwise, whatever
    /// the order of the answers.
    #[test]
    fn reachability_combine_semantics(
        answers in prop::collection::vec(verdict_strategy(), 0..8),
        rot in 0usize..8,
    ) {
        let want = if answers.contains(&Verdict::Yes) {
            Verdict::Yes
        } else if !answers.is_empty() && answers.iter().all(|a| *a == Verdict::No) {
            Verdict::No
        } else {
            Verdict::Unknown
        };
        prop_assert_eq!(combine(&answers), want);
        let mut rotated = answers.clone();
        if !rotated.is_empty() {
            let n = rot % rotated.len();
            rotated.rotate_left(n);
        }
        rotated.reverse();
        prop_assert_eq!(combine(&rotated), want);
        // `Unknown` never hides a `Yes`, and never turns into `No`.
        let mut with_unknown = answers.clone();
        with_unknown.push(Verdict::Unknown);
        prop_assert_ne!(combine(&with_unknown), Verdict::No);
        prop_assert_eq!(combine(&with_unknown) == Verdict::Yes, want == Verdict::Yes);
    }
}

proptest! {
    #![proptest_config(ProptestConfig::with_cases(24))]

    // Feature: bellu-scan, Property 83: Reachability budget
    /// **Validates: Requirements 16.8, 16.9, 16.10**
    ///
    /// With a budget that allows the analysis, an advisory symbol is `Yes`
    /// when a path from `main` mentions it and `No` when the vendored source
    /// is complete and none does. With a zero or an expired budget the same
    /// question gives `Unknown`, never `No` and never `Yes`, `timed_out()`
    /// becomes true, and every later answer stays `Unknown`.
    #[test]
    fn reachability_budget(
        symbol in prop::sample::select(vec!["Parse", "Other", "Dec.Decode", "Dec.Safe"]),
        rust_symbol in "[a-z]{1,8}(::[a-z]{1,8}){1,2}",
        expire in prop::sample::select(vec![0u64, 1]),
    ) {
        let p = vendored_go_project("budget-prop");
        let symbols = go_symbols(symbol);

        let mut ok = Analyzer::new(p.0.clone(), Duration::from_secs(60));
        let want = if symbol == "Other" { Verdict::Yes } else { Verdict::No };
        prop_assert_eq!(ok.verdict(&symbols), want);
        prop_assert!(!ok.timed_out());

        let mut late = Analyzer::new(p.0.clone(), Duration::from_millis(expire));
        if expire > 0 {
            std::thread::sleep(Duration::from_millis(20));
        }
        prop_assert_eq!(late.verdict(&symbols), Verdict::Unknown);
        prop_assert!(late.timed_out());
        prop_assert_eq!(late.verdict(&go_symbols("Other")), Verdict::Unknown);
        prop_assert_eq!(late.verdict(&Symbols::Rust(vec![rust_symbol])), Verdict::Unknown);
        prop_assert!(late.timed_out());
    }
}
