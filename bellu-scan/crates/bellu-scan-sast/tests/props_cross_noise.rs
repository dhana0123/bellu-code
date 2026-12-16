//! Property 6 of the sast-cross-file-speed spec: noise files are scanned but
//! not linked. A generated project has a caller and a helper; each is placed
//! at random under a noise directory / noise file name or a normal one. The
//! cross-file pass must report a finding iff neither file is noise, no
//! cross-file Finding or trace step may sit in a noise file, and the per-file
//! phase must still report the `sink(src())` planted in every file.
//!
//! **Validates: Requirements 2.1, 2.2**
use bellu_scan_config::Settings;
use bellu_scan_core::{
    ArtifactStore, Budget, BufferSink, Engine, Interest, NetPolicy, RawFinding, ScanContext,
};
use bellu_scan_finding::{Details, RelPath};
use bellu_scan_rules::{LoadOptions, RulePack};
use bellu_scan_sast::SastEngine;
use bellu_scan_walker::{FileInput, FileMeta};
use proptest::prelude::*;
use std::collections::BTreeSet;
use std::fs;
use std::path::PathBuf;
use std::sync::Arc;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::time::Duration;

const LANGS: &str = "[python, javascript]";

fn rule() -> String {
    format!(
        "id: code.test.cross\ntitle: cross\nlanguages: {LANGS}\nmessage: tainted value reaches sink\nseverity: high\ncwe: [CWE-78]\nowasp: [A03:2021]\nauthor: t\nsource: bellu-code-team\ntaint:\n  sources: [ {{ call: src }} ]\n  sinks: [ {{ call: sink, arg: 0 }} ]\n  sanitizers: [ {{ call: clean }} ]\nexamples:\n  positive: [\"sink(src())\\n\"]\n  negative: [\"sink('a')\\n\"]\n"
    )
}

fn temp_dir(tag: &str) -> PathBuf {
    static N: AtomicUsize = AtomicUsize::new(0);
    let dir = std::env::temp_dir().join(format!(
        "bellu-scan-noise-{tag}-{}-{}",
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

struct Run {
    per_file: Vec<RawFinding>,
    cross: Vec<RawFinding>,
}

fn run(files: &[(String, String)]) -> Run {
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
    bellu_scan_sast::test_hooks::finish_with(&engine, &ctx, &mut sink, 2, &std::time::Instant::now);
    let _ = fs::remove_dir_all(&root);
    Run {
        per_file: per.findings,
        cross: sink.findings,
    }
}

const NOISE_DIRS: &[&str] = &[
    "test",
    "tests",
    "spec",
    "specs",
    "__tests__",
    "__mocks__",
    "__fixtures__",
    "__snapshots__",
    "fixtures",
    "mocks",
    "testdata",
    "e2e",
    "vendor",
    "third_party",
    "node_modules",
    "dist",
    "build",
];
const NORMAL_DIRS: &[&str] = &["app", "lib", "core", "src", "services"];

/// Independent statement of the noise rule (spec glossary, Req 2.1).
fn is_noise(path: &str) -> bool {
    let (dirs, name) = path.rsplit_once('/').unwrap_or(("", path));
    dirs.split('/').any(|d| NOISE_DIRS.contains(&d))
        || [
            ".test.",
            ".spec.",
            ".story.",
            ".stories.",
            ".min.",
            "_test.",
            "_spec.",
        ]
        .iter()
        .any(|m| name.contains(m))
}

/// A directory: normal or noise, chosen by index.
fn dir_strategy() -> impl Strategy<Value = String> {
    prop_oneof![
        proptest::sample::select(NORMAL_DIRS).prop_map(str::to_owned),
        proptest::sample::select(NOISE_DIRS).prop_map(str::to_owned),
    ]
}

fn names(plain: &'static str, ext: &'static str) -> impl Strategy<Value = String> {
    prop_oneof![
        3 => Just(format!("{plain}.{ext}")),
        1 => Just(format!("{plain}.test.{ext}")),
        1 => Just(format!("{plain}.spec.{ext}")),
        1 => Just(format!("{plain}.min.{ext}")),
        1 => Just(format!("{plain}_test.{ext}")),
    ]
}

#[derive(Debug, Clone)]
struct Case {
    files: Vec<(String, String)>,
    caller: String,
    helper: String,
}

fn python_case() -> impl Strategy<Value = Case> {
    (
        dir_strategy(),
        names("views", "py"),
        dir_strategy(),
        names("helpers", "py"),
    )
        .prop_filter("distinct dirs", |(cd, _, hd, _)| cd != hd)
        .prop_map(|(cd, cn, hd, hn)| {
            let module = hn.trim_end_matches(".py").to_owned();
            // Dots in the module part would read as package separators.
            let module = module.replace('.', "_");
            let hn = format!("{module}.py");
            let caller = format!("{cd}/{cn}");
            let helper = format!("{hd}/{hn}");
            let call = format!(
                "from {hd}.{module} import run\n\ndef handle():\n    v = src()\n    run(v)\n\ndef local():\n    sink(src())\n"
            );
            let help = "def run(cmd):\n    sink(cmd)\n\ndef local():\n    sink(src())\n".to_owned();
            Case {
                files: vec![(caller.clone(), call), (helper.clone(), help)],
                caller,
                helper,
            }
        })
}

fn js_case() -> impl Strategy<Value = Case> {
    (
        dir_strategy(),
        names("a", "js"),
        dir_strategy(),
        names("h", "js"),
    )
        .prop_map(|(cd, cn, hd, hn)| {
            let caller = format!("{cd}/{cn}");
            let helper = format!("{cd}/{hd}/{hn}");
            let stem = hn.trim_end_matches(".js");
            let call = format!(
                "const {{ run }} = require('./{hd}/{stem}');\nrun(src());\nfunction local() {{ sink(src()); }}\n"
            );
            let help = "function run(cmd) {\n  sink(cmd);\n}\nmodule.exports = { run };\nfunction local() { sink(src()); }\n".to_owned();
            Case {
                files: vec![(caller.clone(), call), (helper.clone(), help)],
                caller,
                helper,
            }
        })
}

fn check(case: &Case) -> Result<(), TestCaseError> {
    let r = run(&case.files);
    let noisy = is_noise(&case.caller) || is_noise(&case.helper);
    // Req 2.1: no cross-file Finding or trace step lies in a noise file.
    for f in &r.cross {
        prop_assert!(
            !is_noise(f.finding.file().as_str()),
            "finding in noise file {}",
            f.finding.file().as_str()
        );
        if let Details::Code(d) = f.finding.details() {
            for step in &d.trace {
                prop_assert!(
                    !is_noise(step.file.as_str()),
                    "trace step in noise file {}",
                    step.file.as_str()
                );
            }
        }
    }
    // The helper is linked only when neither file is noise.
    prop_assert_eq!(
        !r.cross.is_empty(),
        !noisy,
        "caller {} helper {}",
        case.caller,
        case.helper
    );
    // Req 2.2: per-file findings are still reported in every file, noise or not.
    let per: BTreeSet<&str> = r
        .per_file
        .iter()
        .map(|f| f.finding.file().as_str())
        .collect();
    for (path, _) in &case.files {
        prop_assert!(per.contains(path.as_str()), "no per-file finding in {path}");
    }
    Ok(())
}

proptest! {
    // Each case writes and scans two small files; 128 cases stay fast.
    #![proptest_config(ProptestConfig::with_cases(128))]

    /// **Validates: Requirements 2.1, 2.2**
    #[test]
    fn python_noise_files_are_scanned_but_not_linked(case in python_case()) {
        check(&case)?;
    }

    /// **Validates: Requirements 2.1, 2.2**
    #[test]
    fn javascript_noise_files_are_scanned_but_not_linked(case in js_case()) {
        check(&case)?;
    }
}
