//! IaC discovery applies the Walker's skip rules (Requirement 1): example
//! trees for the root name, noise and test dirs, `include_dirs`, globs,
//! nested `.gitignore` files and the discovery limits; plus the file-tree
//! properties against `walk_sorted` as the model.
use std::collections::BTreeSet;
use std::fs;
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::{Arc, OnceLock};
use std::time::Duration;

use bellu_scan_config::Settings;
use bellu_scan_core::{ArtifactStore, BufferSink, Engine, NetPolicy, ScanContext};
use bellu_scan_iac::IacEngine;
use bellu_scan_iac::bicep::BicepCompiler;
use bellu_scan_iac::discover::{Discovered, discover};
use bellu_scan_iac::render::{RenderOutcome, Renderer};
use bellu_scan_rules::RulePack;
use bellu_scan_walker::{Exclusions, WalkOptions, walk_sorted};
use proptest::prelude::*;

// ------------------------------------------------------------ helpers

/// Temp dir removed on drop.
struct TempDir(PathBuf);

impl TempDir {
    fn path(&self) -> &Path {
        &self.0
    }
}

impl Drop for TempDir {
    fn drop(&mut self) {
        let _ = fs::remove_dir_all(&self.0);
    }
}

/// A fresh, empty, canonical temp dir.
fn tempdir() -> TempDir {
    static N: AtomicUsize = AtomicUsize::new(0);
    let p = std::env::temp_dir().join(format!(
        "bellu-iac-discovery-{}-{}",
        std::process::id(),
        N.fetch_add(1, Ordering::Relaxed)
    ));
    let _ = fs::remove_dir_all(&p);
    fs::create_dir_all(&p).unwrap();
    TempDir(p.canonicalize().unwrap())
}

/// Writes `(path, content)` pairs below `root`, creating parent dirs.
fn write_files(root: &Path, files: &[(&str, &str)]) {
    for (f, text) in files {
        let p = root.join(f);
        fs::create_dir_all(p.parent().unwrap()).unwrap();
        fs::write(p, text).unwrap();
    }
}

/// Minimal content for an IaC file name: discovery only looks at names.
fn content(path: &str) -> &'static str {
    if path.ends_with("Chart.yaml") {
        "apiVersion: v2\nname: c\nversion: 0.1.0\n"
    } else if path.ends_with("kustomization.yaml") {
        "resources: []\n"
    } else if path.ends_with(".tf") {
        "resource \"null_resource\" \"x\" {}\n"
    } else {
        "x\n"
    }
}

/// A temp tree holding `files`, each with [`content`].
fn tree(files: &[&str]) -> TempDir {
    let t = tempdir();
    let pairs: Vec<(&str, &str)> = files.iter().map(|f| (*f, content(f))).collect();
    write_files(t.path(), &pairs);
    t
}

/// Discovery results as sorted root-relative `/` paths (`""` is the root).
#[derive(Debug, Default, PartialEq, Eq)]
struct Found {
    charts: Vec<String>,
    kustomize: Vec<String>,
    terraform_dirs: Vec<String>,
    bicep_files: Vec<String>,
}

fn rel(root: &Path, p: &Path) -> String {
    p.strip_prefix(root)
        .unwrap()
        .components()
        .map(|c| c.as_os_str().to_str().unwrap())
        .collect::<Vec<_>>()
        .join("/")
}

fn rels(root: &Path, ps: &[PathBuf]) -> Vec<String> {
    let mut v: Vec<String> = ps.iter().map(|p| rel(root, p)).collect();
    v.sort();
    v
}

/// Runs IaC discovery on `root` with the Walker settings `opts`.
fn found(root: &Path, opts: &WalkOptions) -> Found {
    let root = root.canonicalize().unwrap();
    let excl = Exclusions::new(&root, opts).unwrap();
    let Discovered {
        charts,
        kustomize,
        terraform_dirs,
        bicep_files,
    } = discover(&root, &excl);
    Found {
        charts: rels(&root, &charts),
        kustomize: rels(&root, &kustomize),
        terraform_dirs: rels(&root, &terraform_dirs),
        bicep_files: rels(&root, &bicep_files),
    }
}

fn skip_tests() -> WalkOptions {
    WalkOptions {
        skip_tests: true,
        ..WalkOptions::default()
    }
}

/// One of each IaC kind below `prefix` (`""` for the root).
fn all_kinds(prefix: &str) -> Vec<String> {
    let p = |f: &str| {
        if prefix.is_empty() {
            f.to_owned()
        } else {
            format!("{prefix}/{f}")
        }
    };
    vec![
        p("chart/Chart.yaml"),
        p("kust/kustomization.yaml"),
        p("main.tf"),
        p("main.bicep"),
    ]
}

fn found_kinds(prefix: &str) -> Found {
    let p = |f: &str| {
        if prefix.is_empty() {
            f.to_owned()
        } else {
            format!("{prefix}/{f}")
        }
    };
    Found {
        charts: vec![p("chart")],
        kustomize: vec![p("kust")],
        terraform_dirs: vec![prefix.to_owned()],
        bicep_files: vec![p("main.bicep")],
    }
}

fn strs(v: &[String]) -> Vec<&str> {
    v.iter().map(String::as_str).collect()
}

// ------------------------------------------------------------ examples

/// Requirement 1.2: a root named like a test dir is still walked, while a
/// `tests` dir below it is skipped.
#[test]
fn root_named_tests_is_walked() {
    let t = tempdir();
    let root = t.path().join("tests");
    let mut files = all_kinds("");
    files.extend(all_kinds("tests"));
    let pairs: Vec<(&str, &str)> = files.iter().map(|f| (f.as_str(), content(f))).collect();
    write_files(&root, &pairs);
    assert_eq!(found(&root, &skip_tests()), found_kinds(""));
}

/// Requirements 1.2, 1.3: a root named like a noise dir is still walked,
/// while a `vendor` dir below it is skipped.
#[test]
fn root_named_vendor_is_walked() {
    let t = tempdir();
    let root = t.path().join("vendor");
    let mut files = all_kinds("");
    files.extend(all_kinds("vendor"));
    files.extend(all_kinds("a/node_modules"));
    let pairs: Vec<(&str, &str)> = files.iter().map(|f| (f.as_str(), content(f))).collect();
    write_files(&root, &pairs);
    assert_eq!(found(&root, &WalkOptions::default()), found_kinds(""));
}

/// Requirement 1.3: the noise dir match is exact and case-sensitive.
#[test]
fn noise_dir_match_is_case_sensitive() {
    let mut files = all_kinds("Vendor");
    files.extend(all_kinds("vendor"));
    files.extend(all_kinds("deep/x/vendor"));
    let refs: Vec<&str> = files.iter().map(String::as_str).collect();
    let t = tree(&refs);
    assert_eq!(found(t.path(), &WalkOptions::default()), found_kinds("Vendor"));
}

/// Requirements 1.4, 1.5: test dirs and test-named files are skipped while
/// `include_tests` is off and walked like other dirs while it is on.
#[test]
fn include_tests_on_walks_test_dirs_and_files() {
    let t = tree(&[
        "app/main.tf",
        "app/main_test.tf",
        "infra/test_net.bicep",
        "infra/main.bicep",
        "tests/Chart.yaml",
        "fixtures/kust/kustomization.yaml",
        "mod/examples/basic/main.tf",
        "mod/x_test.tf",
    ]);

    let off = found(t.path(), &skip_tests());
    assert!(off.charts.is_empty());
    assert!(off.kustomize.is_empty());
    assert_eq!(strs(&off.terraform_dirs), ["app"]);
    assert_eq!(strs(&off.bicep_files), ["infra/main.bicep"]);

    let on = found(t.path(), &WalkOptions::default());
    assert_eq!(strs(&on.charts), ["tests"]);
    assert_eq!(strs(&on.kustomize), ["fixtures/kust"]);
    assert_eq!(strs(&on.terraform_dirs), ["app", "mod", "mod/examples/basic"]);
    assert_eq!(
        strs(&on.bicep_files),
        ["infra/main.bicep", "infra/test_net.bicep"]
    );
}

/// Requirement 1.6: `include_dirs` (bare name or relative path) re-enables a
/// noise or test dir, but an `exclude` glob still wins inside it.
#[test]
fn include_dirs_does_not_override_exclude() {
    let t = tree(&[
        "vendor/a/main.tf",
        "vendor/b/main.tf",
        "vendor/a/skip.bicep",
        "vendor/a/keep.bicep",
        "svc/tests/Chart.yaml",
        "other/tests/Chart.yaml",
        "svc/fixtures/kust/kustomization.yaml",
    ]);
    let opts = WalkOptions {
        skip_tests: true,
        include_dirs: vec!["vendor".into(), "./svc/tests/".into(), "fixtures".into()],
        ignore_globs: vec![
            "vendor/b/**".into(),
            "**/skip.bicep".into(),
            "svc/fixtures/**".into(),
        ],
        ..WalkOptions::default()
    };
    let f = found(t.path(), &opts);
    assert_eq!(strs(&f.terraform_dirs), ["vendor/a"]);
    assert_eq!(strs(&f.bicep_files), ["vendor/a/keep.bicep"]);
    // The path entry names only `svc/tests`, not `other/tests`.
    assert_eq!(strs(&f.charts), ["svc/tests"]);
    // `fixtures` is included by name, but the glob excludes it.
    assert!(f.kustomize.is_empty());
}

/// Requirement 1.8: `.gitignore` files at the root and below it apply, and
/// a deeper `!` line keeps a file a parent `.gitignore` drops.
#[test]
fn nested_gitignore_with_negation() {
    let t = tree(&[
        "top.bicep",
        "sub/keep.bicep",
        "sub/drop.bicep",
        "sub/gen/main.tf",
        "sub/live/main.tf",
        "charts/a/Chart.yaml",
        "charts/b/Chart.yaml",
    ]);
    write_files(
        t.path(),
        &[
            (".gitignore", "*.bicep\ncharts/b/\n"),
            ("sub/.gitignore", "!keep.bicep\ngen/\n"),
        ],
    );
    let f = found(t.path(), &WalkOptions::default());
    assert_eq!(strs(&f.bicep_files), ["sub/keep.bicep"]);
    assert_eq!(strs(&f.terraform_dirs), ["sub/live"]);
    assert_eq!(strs(&f.charts), ["charts/a"]);
}

/// Requirement 1.9: excluded dirs do not use up the discovery dir limits
/// (`MAX_DIRS` / `MAX_TF_DIRS` = 5000). 5001 excluded dirs sort before the
/// one kept dir, and every kind is still found there.
#[test]
fn excluded_dirs_do_not_use_up_max_dirs() {
    let t = tempdir();
    for i in 0..5001 {
        let d = t.path().join(format!("skip{i:04}"));
        fs::create_dir(&d).unwrap();
        for f in ["Chart.yaml", "main.tf", "main.bicep"] {
            fs::write(d.join(f), content(f)).unwrap();
        }
    }
    write_files(
        t.path(),
        &[
            (".gitignore", "/skip*/\n"),
            ("zz/Chart.yaml", content("Chart.yaml")),
            ("zz/main.tf", content("main.tf")),
            ("zz/main.bicep", content("main.bicep")),
        ],
    );
    let f = found(t.path(), &WalkOptions::default());
    assert_eq!(strs(&f.charts), ["zz"]);
    assert_eq!(strs(&f.terraform_dirs), ["zz"]);
    assert_eq!(strs(&f.bicep_files), ["zz/main.bicep"]);
}

// ------------------------------------------------------------ generators
//
// Random trees for the file-tree properties (Properties 1 and 2): dirs up to
// depth 3 below the root (files at depth ≤ 4), at most 12 generated files
// (each Chart and Kustomization adds one companion file) plus up to 4
// `.gitignore` files, so at most 28 files per tree.

/// Dir names: every noise dir kind, test dirs, case variants, `charts` (so
/// subcharts appear) and plain names.
const SEGMENTS: &[&str] = &[
    "node_modules",
    "vendor",
    "third_party",
    "build",
    "dist",
    "target",
    ".git",
    "tests",
    "test",
    "fixtures",
    "examples",
    "spec",
    "Vendor",
    "Tests",
    "Build",
    "charts",
    "app",
    "infra",
    "base",
    "gen",
    "live",
];

/// `.gitignore` lines, including `!` lines that keep files a parent drops.
const GITIGNORE_LINES: &[&str] = &[
    "vendor/",
    "*.bicep",
    "!a.bicep",
    "gen/",
    "*.tf",
    "!main.tf",
    "charts/",
    "/app/",
    "templates/",
    "Chart.yaml",
    "base/",
    "*_test.tf",
    "!tests/",
];

/// `include_dirs` entries: bare names and root-relative paths.
const INCLUDE_DIRS: &[&str] = &[
    "vendor",
    "tests",
    "fixtures",
    "build",
    "Vendor",
    "app/vendor",
    "./infra/tests/",
    "charts/vendor",
];

/// `exclude` / Ignore_File globs (both end up in `ignore_globs`).
const IGNORE_GLOBS: &[&str] = &[
    "**/*.bicep",
    "vendor/**",
    "app/**",
    "**/x_test.tf",
    "**/charts/**",
    "infra/*.tf",
    "**/kustomization.yaml",
    "**/templates/**",
    "live/**",
];

/// The kind of file an entry writes into its dir.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum GenFile {
    /// `Chart.yaml` plus `templates/pod.yaml` (a privileged Pod).
    Chart,
    /// `kustomization.yaml` plus `deploy.yaml`; it also lists every other
    /// Kustomize dir that sorts after it, so bases cross excluded dirs.
    Kustomization,
    /// `main.tf`; it calls every Terraform dir below it as a module.
    MainTf,
    /// `x_test.tf`, same content as `main.tf`.
    TestTf,
    /// `a.bicep`.
    Bicep,
    /// `a.test.bicep`.
    TestBicep,
    /// `notes.txt`.
    Plain,
}

const GEN_FILES: &[GenFile] = &[
    GenFile::Chart,
    GenFile::Kustomization,
    GenFile::MainTf,
    GenFile::TestTf,
    GenFile::Bicep,
    GenFile::TestBicep,
    GenFile::Plain,
];

/// A generated tree and the Walker settings for it.
#[derive(Debug, Clone)]
struct GenTree {
    /// `(root-relative dir, file kind)`; `""` is the root.
    files: Vec<(String, GenFile)>,
    /// `(root-relative dir, lines)` of `.gitignore` files.
    gitignores: Vec<(String, Vec<&'static str>)>,
    skip_tests: bool,
    include_dirs: Vec<&'static str>,
    ignore_globs: Vec<&'static str>,
}

impl GenTree {
    /// The `WalkOptions` the Walker and the IaC engine both get.
    fn walk_options(&self) -> WalkOptions {
        WalkOptions {
            skip_tests: self.skip_tests,
            include_dirs: self.include_dirs.iter().map(|s| (*s).to_owned()).collect(),
            ignore_globs: self.ignore_globs.iter().map(|s| (*s).to_owned()).collect(),
            ..WalkOptions::default()
        }
    }

    /// Writes the tree below `root`.
    fn write(&self, root: &Path) {
        let dirs_of = |kinds: &[GenFile]| -> BTreeSet<&str> {
            self.files
                .iter()
                .filter(|(_, k)| kinds.contains(k))
                .map(|(d, _)| d.as_str())
                .collect()
        };
        let kusts = dirs_of(&[GenFile::Kustomization]);
        let tf_dirs = dirs_of(&[GenFile::MainTf, GenFile::TestTf]);
        let mut out: Vec<(String, String)> = Vec::new();
        for (d, k) in &self.files {
            match k {
                GenFile::Chart => {
                    out.push((join(d, "Chart.yaml"), content("Chart.yaml").to_owned()));
                    out.push((join(d, "templates/pod.yaml"), POD.to_owned()));
                }
                GenFile::Kustomization => {
                    let mut text = String::from("resources:\n  - deploy.yaml\n");
                    for e in kusts.iter().filter(|e| **e > d.as_str()) {
                        text.push_str(&format!("  - {}\n", relative(d, e)));
                    }
                    out.push((join(d, "kustomization.yaml"), text));
                    out.push((join(d, "deploy.yaml"), DEPLOY.to_owned()));
                }
                GenFile::MainTf | GenFile::TestTf => {
                    let mut text = String::from(TF);
                    let below = tf_dirs.iter().filter(|e| is_below(e, d));
                    for (i, e) in below.enumerate() {
                        let sub = e.strip_prefix(d.as_str()).unwrap().trim_start_matches('/');
                        text.push_str(&format!("\nmodule \"m{i}\" {{\n  source = \"./{sub}\"\n}}\n"));
                    }
                    let name = if *k == GenFile::MainTf { "main.tf" } else { "x_test.tf" };
                    out.push((join(d, name), text));
                }
                GenFile::Bicep => out.push((join(d, "a.bicep"), BICEP.to_owned())),
                GenFile::TestBicep => out.push((join(d, "a.test.bicep"), BICEP.to_owned())),
                GenFile::Plain => out.push((join(d, "notes.txt"), "x\n".to_owned())),
            }
        }
        for (d, lines) in &self.gitignores {
            out.push((join(d, ".gitignore"), lines.join("\n") + "\n"));
        }
        let pairs: Vec<(&str, &str)> = out.iter().map(|(p, t)| (p.as_str(), t.as_str())).collect();
        write_files(root, &pairs);
    }
}

const POD: &str = "apiVersion: v1\nkind: Pod\nmetadata:\n  name: {{ .Release.Name }}-pod\n\
spec:\n  containers:\n    - name: c\n      image: nginx\n      securityContext:\n\
\x20       privileged: true\n";
const DEPLOY: &str = "apiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: app\n\
spec:\n  template:\n    spec:\n      containers:\n        - name: app\n\
\x20         image: nginx\n          securityContext:\n            privileged: true\n";
const TF: &str = "resource \"aws_s3_bucket\" \"b\" {\n  acl = \"public-read\"\n}\n";
const BICEP: &str = "param name string\n";

fn join(dir: &str, f: &str) -> String {
    if dir.is_empty() {
        f.to_owned()
    } else {
        format!("{dir}/{f}")
    }
}

/// `e` is strictly below `d` (`""` is the root).
fn is_below(e: &str, d: &str) -> bool {
    e != d && (d.is_empty() || e.strip_prefix(d).is_some_and(|t| t.starts_with('/')))
}

/// Path of dir `to` relative to dir `from` (both root-relative).
fn relative(from: &str, to: &str) -> String {
    let up = if from.is_empty() { 0 } else { from.split('/').count() };
    format!("{}{to}", "../".repeat(up))
}

fn arb_dir() -> impl Strategy<Value = String> {
    prop::collection::vec(prop::sample::select(SEGMENTS), 0..=3).prop_map(|v| v.join("/"))
}

fn arb_tree() -> impl Strategy<Value = GenTree> {
    (
        prop::collection::vec((arb_dir(), prop::sample::select(GEN_FILES)), 1..=12),
        prop::collection::vec(
            (
                arb_dir(),
                prop::collection::vec(prop::sample::select(GITIGNORE_LINES), 1..=3),
            ),
            0..=4,
        ),
        any::<bool>(),
        prop::sample::subsequence(INCLUDE_DIRS, 0..=3),
        prop::sample::subsequence(IGNORE_GLOBS, 0..=2),
    )
        .prop_map(
            |(files, gitignores, skip_tests, include_dirs, ignore_globs)| GenTree {
                files,
                gitignores,
                skip_tests,
                include_dirs,
                ignore_globs,
            },
        )
}

/// The files `walk_sorted` scans for `t`, as root-relative `/` paths.
fn walked(root: &Path, opts: &WalkOptions) -> BTreeSet<String> {
    walk_sorted(root, opts)
        .unwrap()
        .files
        .iter()
        .map(|f| f.meta.path.as_str().to_owned())
        .collect()
}

/// Root dir names for Property 2: the root is walked whatever its name.
const ROOT_NAMES: &[&str] = &["repo", "tests", "vendor", "node_modules", "fixtures"];

/// The discovery result computed from the Walker's kept files `walked`:
/// drop files below a dot dir (the IaC-only skip, which covers
/// `.terraform`), then take dirs with `Chart.yaml` not below another chart
/// dir, dirs with a kustomization file not in or below a chart dir, dirs
/// with a `*.tf` file and `*.bicep` files.
fn model_found(walked: &BTreeSet<String>) -> Found {
    let split = |f: &str| match f.rsplit_once('/') {
        Some((d, n)) => (d.to_owned(), n.to_owned()),
        None => (String::new(), f.to_owned()),
    };
    let kept: Vec<(String, String)> = walked
        .iter()
        .map(|f| split(f))
        .filter(|(d, _)| d.is_empty() || !d.split('/').any(|s| s.starts_with('.')))
        .collect();
    let dirs_with = |pred: &dyn Fn(&str) -> bool| -> BTreeSet<String> {
        kept.iter()
            .filter(|(_, n)| pred(n))
            .map(|(d, _)| d.clone())
            .collect()
    };
    let chart_dirs = dirs_with(&|n| n == "Chart.yaml");
    let in_chart = |d: &str, self_too: bool| {
        chart_dirs
            .iter()
            .any(|c| is_below(d, c) || (self_too && c == d))
    };
    let charts = chart_dirs.iter().filter(|d| !in_chart(d, false)).cloned().collect();
    let kustomize = dirs_with(&|n| {
        ["kustomization.yaml", "kustomization.yml", "Kustomization"].contains(&n)
    })
    .into_iter()
    .filter(|d| !in_chart(d, true))
    .collect();
    let terraform_dirs = dirs_with(&|n| Path::new(n).extension().is_some_and(|e| e == "tf"))
        .into_iter()
        .collect();
    let bicep_files = kept
        .iter()
        .filter(|(_, n)| n.to_ascii_lowercase().ends_with(".bicep"))
        .map(|(d, n)| join(d, n))
        .collect::<BTreeSet<_>>()
        .into_iter()
        .collect();
    Found {
        charts,
        kustomize,
        terraform_dirs,
        bicep_files,
    }
}

// ------------------------------------------------------------ engine

/// The IaC engine prepared once with the built-in pack.
struct Prepared {
    engine: IacEngine,
    settings: Arc<Settings>,
    rules: Arc<RulePack>,
    selected: Arc<BTreeSet<String>>,
}

fn context(p: &Prepared, root: &Path, opts: &WalkOptions) -> ScanContext {
    ScanContext {
        walk: Arc::new(opts.clone()),
        progress: None,
        settings: p.settings.clone(),
        rules: p.rules.clone(),
        selected_rules: p.selected.clone(),
        cache: None,
        artifacts: Arc::new(ArtifactStore::default()),
        net: NetPolicy {
            offline: true,
            proxy_unix: None,
        },
        target_root: root.to_path_buf(),
    }
}

fn prepared() -> &'static Prepared {
    static P: OnceLock<Prepared> = OnceLock::new();
    P.get_or_init(|| {
        let rules = RulePack::builtin().unwrap();
        let selected = rules.rules().iter().map(|r| r.meta.id.clone()).collect();
        let p = Prepared {
            engine: IacEngine::new(),
            settings: Arc::new(Settings::defaults(None)),
            rules: Arc::new(rules),
            selected: Arc::new(selected),
        };
        let t = tempdir();
        p.engine
            .prepare(&context(&p, t.path(), &WalkOptions::default()))
            .unwrap();
        p
    })
}

/// Every file a render or compile result names: doc files, span files and
/// warning files.
fn outcome_files(out: &RenderOutcome) -> Vec<String> {
    let mut names = Vec::new();
    for d in &out.docs {
        names.push(d.file.clone());
        names.extend(d.spans.iter().filter_map(|(_, s)| s.file.clone()));
    }
    names.extend(out.warnings.iter().map(|w| w.file.clone()));
    names
}

// ------------------------------------------------------------ properties

proptest! {
    #![proptest_config(ProptestConfig::with_cases(100))]

    // Feature: scan-noise-and-bom, Property 1: IaC only names files the Walker scans
    /// **Validates: Requirements 1.1, 1.3, 1.4, 1.6, 1.7, 1.8, 1.10, 1.11, 1.12**
    ///
    /// Every file named by a Helm/Kustomize document, span or warning (the
    /// built-in renderer), a Bicep warning, and an engine `finish` finding or
    /// warning (after re-attribution and the guard; a debug build panics if
    /// the guard fires) is a file `walk_sorted` scans for the same tree and
    /// `WalkOptions`.
    #[test]
    fn iac_only_names_files_the_walker_scans(t in arb_tree()) {
        let dir = tempdir();
        let root = dir.path();
        t.write(root);
        let opts = t.walk_options();
        let model = walked(root, &opts);
        let excl = Exclusions::new(root, &opts).unwrap();

        let mut named: Vec<(&str, String)> = Vec::new();
        let render = Renderer::new(Vec::new(), Duration::from_secs(30)).render(root, &excl);
        named.extend(outcome_files(&render).into_iter().map(|f| ("render", f)));
        let bicep = BicepCompiler::new(Vec::new(), Duration::from_secs(30)).compile(root, &excl);
        named.extend(outcome_files(&bicep).into_iter().map(|f| ("bicep", f)));

        let p = prepared();
        let mut sink = BufferSink::default();
        p.engine.finish(&context(p, root, &opts), &mut sink).unwrap();
        named.extend(
            sink.findings
                .iter()
                .map(|f| ("finding", f.finding.file().as_str().to_owned())),
        );
        named.extend(
            sink.warnings
                .iter()
                .filter_map(|w| w.file.as_ref())
                .map(|f| ("warning", f.as_str().to_owned())),
        );

        let bad: Vec<&(&str, String)> =
            named.iter().filter(|(_, f)| !model.contains(f)).collect();
        prop_assert!(bad.is_empty(), "not walked: {bad:?}\nwalked: {model:?}");
    }

    // Feature: scan-noise-and-bom, Property 2: IaC discovery matches the Walker's kept dirs
    /// **Validates: Requirements 1.2, 1.3, 1.4, 1.5, 1.6, 1.7, 1.8, 1.9**
    ///
    /// The Helm chart dirs, Kustomize dirs, Terraform dirs and Bicep files
    /// `discover` finds equal the sets computed from `walk_sorted`'s output
    /// for the same tree and `WalkOptions` (see [`model_found`]). The root
    /// dir gets a plain, noise or test dir name and is still walked.
    #[test]
    fn iac_discovery_matches_walker_kept_dirs(
        t in arb_tree(),
        root_name in prop::sample::select(ROOT_NAMES),
    ) {
        let dir = tempdir();
        let root = dir.path().join(root_name);
        fs::create_dir_all(&root).unwrap();
        t.write(&root);
        let opts = t.walk_options();
        let model = walked(&root, &opts);
        prop_assert_eq!(found(&root, &opts), model_found(&model), "walked: {:?}", model);
    }
}
