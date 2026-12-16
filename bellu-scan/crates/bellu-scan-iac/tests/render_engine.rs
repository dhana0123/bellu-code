//! Helm and Kustomize through the IaC engine: findings carry template lines,
//! unknown values give no findings, chart templates are not parsed as YAML.
use std::collections::BTreeSet;
use std::fs;
use std::path::{Path, PathBuf};
use std::sync::Arc;
use std::time::Duration;

use bellu_scan_config::Settings;
use bellu_scan_core::{ArtifactStore, Budget, BufferSink, Engine, NetPolicy, ScanContext};
use bellu_scan_finding::RelPath;
use bellu_scan_iac::IacEngine;
use bellu_scan_rules::RulePack;
use bellu_scan_walker::{FileInput, FileMeta};

fn copy_dir(from: &Path, to: &Path) {
    fs::create_dir_all(to).unwrap();
    for e in fs::read_dir(from).unwrap() {
        let e = e.unwrap();
        let t = to.join(e.file_name());
        if e.file_type().unwrap().is_dir() {
            copy_dir(&e.path(), &t);
        } else {
            fs::copy(e.path(), t).unwrap();
        }
    }
}

fn context(root: &Path) -> ScanContext {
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
        target_root: root.to_path_buf(),
    }
}

fn setup(name: &str) -> (PathBuf, ScanContext) {
    let root =
        std::env::temp_dir().join(format!("bellu-iac-rengine-{name}-{}", std::process::id()));
    let _ = fs::remove_dir_all(&root);
    copy_dir(
        &Path::new(env!("CARGO_MANIFEST_DIR"))
            .join("tests/fixtures")
            .join(name),
        &root,
    );
    let ctx = context(&root);
    (root, ctx)
}

#[test]
fn chart_findings_use_template_lines_and_unknown_values_give_none() {
    let (root, ctx) = setup("charts");
    let engine = IacEngine::new();
    engine.prepare(&ctx).unwrap();
    let mut sink = BufferSink::default();
    engine.finish(&ctx, &mut sink).unwrap();
    let hits: Vec<_> = sink
        .findings
        .iter()
        .map(|f| &f.finding)
        .filter(|f| f.rule_id() == "iac.k8s.privileged-container")
        .collect();
    let tpl = fs::read_to_string(root.join("web/templates/deployment.yaml")).unwrap();
    let line = tpl.lines().position(|l| l.contains("privileged:")).unwrap() as u32 + 1;
    assert_eq!(
        hits.len(),
        1,
        "{:?}",
        hits.iter().map(|f| f.file().as_str()).collect::<Vec<_>>()
    );
    assert_eq!(hits[0].file().as_str(), "web/templates/deployment.yaml");
    assert_eq!(hits[0].start_line(), line);
    assert!(sink.warnings.iter().any(|w| w.code == "iac_render_limited"));
    // Nothing is reported from the unknown `privileged` in limited.yaml.
    assert!(sink.findings.iter().all(|f| f.finding.file().as_str()
        != "web/templates/limited.yaml"
        || f.finding.rule_id() != "iac.k8s.privileged-container"));
}

#[test]
fn scan_file_skips_chart_templates() {
    let (root, ctx) = setup("charts");
    let engine = IacEngine::new();
    engine.prepare(&ctx).unwrap();
    let text = fs::read_to_string(root.join("web/templates/deployment.yaml")).unwrap();
    let f = FileInput {
        meta: FileMeta {
            path: RelPath::parse("web/templates/deployment.yaml").unwrap(),
            size: text.len() as u64,
            binary: false,
            minified: false,
            vendored: false,
            generated: false,
        },
        abs_path: PathBuf::from("web/templates/deployment.yaml"),
        content: Arc::from(text.as_bytes()),
    };
    let mut sink = BufferSink::default();
    engine
        .scan_file(&ctx, &f, &Budget::new(Duration::from_secs(60)), &mut sink)
        .unwrap();
    assert!(sink.findings.is_empty() && sink.warnings.is_empty());
}
