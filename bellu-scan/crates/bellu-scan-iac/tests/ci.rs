//! CI pipeline loaders and rules (Requirement 24.5 to 24.9, task 21.20):
//! detection by name and by content, line spans, and the findings the
//! built-in pack gives on whole files.
use std::collections::BTreeSet;
use std::path::PathBuf;
use std::sync::Arc;
use std::time::Duration;

use bellu_scan_config::Settings;
use bellu_scan_core::{ArtifactStore, Budget, BufferSink, Engine, NetPolicy, ScanContext};
use bellu_scan_finding::{Finding, RelPath};
use bellu_scan_iac::{IacEngine, IacFormat, ci, detect, load_file};
use bellu_scan_rules::RulePack;
use bellu_scan_walker::{FileInput, FileMeta};

const SHA: &str = "b4ffde65f46336ab88eb53be808477a3936bae11";

fn format_of(name: &str, text: &str) -> Option<IacFormat> {
    let out = load_file(name, text);
    assert!(out.warnings.is_empty(), "{name}: {:?}", out.warnings);
    out.docs.first().map(|d| d.format)
}

const GHA: &str =
    "on: push\njobs:\n  b:\n    runs-on: ubuntu-latest\n    steps:\n      - run: make\n";
const GITLAB: &str = "stages: [build]\nbuild:\n  script:\n    - make\n";
const AZURE: &str = "trigger: [main]\nsteps:\n  - script: make\n";
const CIRCLE: &str = "version: 2.1\njobs:\n  b:\n    docker:\n      - image: cimg/base:2024.01\n    steps:\n      - checkout\n";
const BITBUCKET: &str = "pipelines:\n  default:\n    - step:\n        script:\n          - make\n";

#[test]
fn names_pick_the_format() {
    // The name decides even when the content alone would be ambiguous.
    let cases = [
        (".github/workflows/ci.yml", GHA, IacFormat::GithubActions),
        (
            "repo/.github/workflows/x.yaml",
            GHA,
            IacFormat::GithubActions,
        ),
        (".gitlab-ci.yml", GITLAB, IacFormat::GitlabCi),
        ("azure-pipelines.yml", AZURE, IacFormat::AzurePipelines),
        (
            "ci/azure-pipelines-pr.yml",
            AZURE,
            IacFormat::AzurePipelines,
        ),
        (".circleci/config.yml", CIRCLE, IacFormat::CircleCi),
        (
            "bitbucket-pipelines.yml",
            BITBUCKET,
            IacFormat::BitbucketPipelines,
        ),
    ];
    for (name, text, want) in cases {
        assert_eq!(format_of(name, text), Some(want), "{name}");
        assert!(
            detect(name, text.as_bytes()).contains(&want),
            "detect {name}"
        );
    }
}

#[test]
fn content_picks_the_format_for_other_names() {
    let cases = [
        (GHA, IacFormat::GithubActions),
        (GITLAB, IacFormat::GitlabCi),
        (AZURE, IacFormat::AzurePipelines),
        (CIRCLE, IacFormat::CircleCi),
        (BITBUCKET, IacFormat::BitbucketPipelines),
    ];
    for (text, want) in cases {
        assert_eq!(format_of("pipeline.yml", text), Some(want));
    }
}

#[test]
fn other_yaml_is_not_a_pipeline() {
    for text in [
        "name: x\nversion: 1.0.0\ndependencies:\n  a: 1\n",
        "key: value\n",
    ] {
        assert_eq!(format_of("config.yml", text), None, "{text}");
    }
}

#[test]
fn github_lists_and_spans() {
    let text = format!(
        "on: push\njobs:\n  b:\n    runs-on: ubuntu-latest\n    container: node:20\n    steps:\n      - uses: actions/checkout@{SHA}\n      - uses: ./local\n      - uses: docker://alpine:3.19\n      - run: |\n          echo one\n          echo two\n        env:\n          API_TOKEN: abc\n"
    );
    let out = load_file(".github/workflows/ci.yml", &text);
    let doc = &out.docs[0];
    let images = doc.value["ci_images"].as_array().unwrap();
    let refs: Vec<(&str, &str)> = images
        .iter()
        .map(|i| (i["kind"].as_str().unwrap(), i["ref"].as_str().unwrap()))
        .collect();
    assert_eq!(
        refs,
        [
            ("container", "node:20"),
            ("action", &format!("actions/checkout@{SHA}")[..]),
            ("docker", "alpine:3.19"),
        ]
    );
    let script = &doc.value["ci_scripts"][0];
    assert_eq!(script["text"], "echo one\necho two\n");
    // The span of the `run` value covers the block scalar.
    let tokens: Vec<String> = script["at"]
        .as_array()
        .unwrap()
        .iter()
        .map(|t| t.as_str().map_or_else(|| t.to_string(), str::to_owned))
        .collect();
    let pointer = tokens.iter().fold(String::new(), |p, t| format!("{p}/{t}"));
    let span = doc.spans.resolve(&pointer);
    assert_eq!((span.start, span.end), (10, 12));
    let vars = doc.value["ci_variables"].as_array().unwrap();
    assert_eq!(vars[0]["name"], "API_TOKEN");
}

#[test]
fn gitlab_includes_and_variables() {
    let text = "include:\n  - project: g/t\n    file: /a.yml\n  - remote: http://x.example/a.yml\n  - component: gitlab.example/g/c@~latest\nvariables:\n  PASSWORD: abc\n  OTHER:\n    value: v\n    description: d\ndeploy:\n  image:\n    name: alpine\n  script: [make]\n";
    let out = load_file(".gitlab-ci.yml", text);
    let v = &out.docs[0].value;
    let kinds: Vec<&str> = v["ci_includes"]
        .as_array()
        .unwrap()
        .iter()
        .map(|i| i["kind"].as_str().unwrap())
        .collect();
    assert_eq!(kinds, ["project", "remote", "component"]);
    assert_eq!(v["ci_includes"][2]["ref"], "~latest");
    let mut names: Vec<&str> = v["ci_variables"]
        .as_array()
        .unwrap()
        .iter()
        .map(|i| i["name"].as_str().unwrap())
        .collect();
    names.sort_unstable();
    assert_eq!(names, ["OTHER", "PASSWORD"]);
    assert_eq!(v["ci_images"][0]["ref"], "alpine");
}

#[test]
fn full_sha_reference_check() {
    assert!(ci::is_full_sha_ref(&format!("actions/checkout@{SHA}")));
    assert!(ci::is_full_sha_ref(&format!(
        "o/r/.github/workflows/a.yml@{}",
        SHA.to_uppercase()
    )));
    for bad in [
        "actions/checkout@v4",
        "actions/checkout",
        &format!("actions/checkout@{}", &SHA[..39]),
        &format!("actions/checkout@{SHA}0"),
        "actions/checkout@zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz",
    ] {
        assert!(!ci::is_full_sha_ref(bad), "{bad}");
    }
}

fn context(root: PathBuf) -> ScanContext {
    let pack = RulePack::builtin().unwrap();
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

fn scan(path: &str, text: &str) -> Vec<Finding> {
    let ctx = context(std::env::temp_dir());
    let engine = IacEngine::new();
    engine.prepare(&ctx).unwrap();
    let mut sink = BufferSink::default();
    let file = FileInput {
        meta: FileMeta {
            path: RelPath::parse(path).unwrap(),
            size: text.len() as u64,
            binary: false,
            minified: false,
            vendored: false,
            generated: false,
        },
        abs_path: PathBuf::from(path),
        content: Arc::from(text.as_bytes()),
    };
    engine
        .scan_file(
            &ctx,
            &file,
            &Budget::new(Duration::from_secs(60)),
            &mut sink,
        )
        .unwrap();
    sink.findings.into_iter().map(|f| f.finding).collect()
}

fn hits<'a>(f: &'a [Finding], id: &str) -> Vec<&'a Finding> {
    f.iter().filter(|f| f.rule_id() == id).collect()
}

#[test]
fn github_workflow_findings_have_line_spans() {
    let text = "name: ci\non:\n  pull_request_target:\njobs:\n  b:\n    runs-on: [self-hosted]\n    steps:\n      - uses: actions/checkout@v4\n        with:\n          ref: ${{ github.event.pull_request.head.sha }}\n      - run: echo \"${{ github.event.pull_request.title }}\"\n";
    let f = scan(".github/workflows/ci.yml", text);
    let line = |id: &str| -> Vec<u32> { hits(&f, id).iter().map(|x| x.start_line()).collect() };
    assert_eq!(line("iac.ci.gha-action-not-pinned"), [8]);
    assert_eq!(line("iac.ci.gha-pull-request-target-checkout"), [10]);
    assert_eq!(line("iac.ci.gha-expression-injection"), [11]);
    assert_eq!(line("iac.ci.gha-self-hosted-runner"), [6]);
    assert_eq!(line("iac.ci.gha-no-permissions"), [5]);
    assert!(hits(&f, "iac.ci.gha-write-all-permissions").is_empty());
}

#[test]
fn a_clean_workflow_gives_no_ci_findings() {
    let text = format!(
        "on: push\npermissions:\n  contents: read\njobs:\n  b:\n    runs-on: ubuntu-latest\n    steps:\n      - uses: actions/checkout@{SHA}\n      - run: make\n"
    );
    let f = scan(".github/workflows/ci.yml", &text);
    let ci: Vec<_> = f
        .iter()
        .filter(|f| f.rule_id().starts_with("iac.ci."))
        .collect();
    assert!(ci.is_empty(), "{ci:?}");
}

#[test]
fn other_pipelines_report_through_the_engine() {
    let f = scan(
        ".gitlab-ci.yml",
        "image: node\nbuild:\n  script:\n    - eval \"$CI_COMMIT_MESSAGE\"\n",
    );
    assert_eq!(hits(&f, "iac.ci.image-floating-tag").len(), 1);
    assert_eq!(hits(&f, "iac.ci.gitlab-script-eval-untrusted-var").len(), 1);

    let f = scan(
        "bitbucket-pipelines.yml",
        "pipelines:\n  default:\n    - step:\n        script:\n          - pipe: atlassian/x:latest\n",
    );
    let h = hits(&f, "iac.ci.bitbucket-pipe-unpinned");
    assert_eq!(h.len(), 1);
    assert_eq!(h[0].start_line(), 5);

    let f = scan(
        ".circleci/config.yml",
        "version: 2.1\norbs:\n  node: circleci/node@5\njobs:\n  b:\n    docker:\n      - image: cimg/base:1.0\n    steps:\n      - run: echo \"<< pipeline.git.branch >>\"\n",
    );
    assert_eq!(hits(&f, "iac.ci.circleci-orb-unpinned").len(), 1);
    assert_eq!(hits(&f, "iac.ci.circleci-script-injection").len(), 1);

    let f = scan(
        "azure-pipelines.yml",
        "trigger: [main]\nresources:\n  containers:\n    - container: c\n      image: ubuntu:22.04\n      options: --privileged\nsteps:\n  - script: echo $(Build.SourceBranchName)\n",
    );
    assert_eq!(hits(&f, "iac.ci.azure-container-privileged").len(), 1);
    assert_eq!(hits(&f, "iac.ci.azure-script-macro-injection").len(), 1);
}

#[test]
fn rule_ids_are_in_the_pack() {
    let pack = RulePack::builtin().unwrap();
    let n = pack
        .rules()
        .iter()
        .filter(|l| l.meta.id.starts_with("iac.ci."))
        .count();
    assert!(n >= 20, "{n}");
}
