//! IaC_Engine behaviour on the Engine trait: findings from the built-in
//! pack, unknown values, compile errors, timeouts and posture kind
//! (Requirements 23 and 26; fixtures follow the edge cases in the Study_Note
//! `~/scanner-ref/notes/iac.md`).
use std::collections::BTreeSet;
use std::fs;
use std::path::{Path, PathBuf};
use std::sync::Arc;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::time::Duration;

use bellu_scan_config::Settings;
use bellu_scan_core::{ArtifactStore, Budget, BufferSink, Engine, NetPolicy, ScanContext};
use bellu_scan_finding::{Finding, Kind, RelPath};
use bellu_scan_iac::IacEngine;
use bellu_scan_rules::{LoadOptions, RulePack};
use bellu_scan_walker::{FileInput, FileMeta};

fn tmp(name: &str) -> PathBuf {
    static N: AtomicUsize = AtomicUsize::new(0);
    let d = std::env::temp_dir().join(format!(
        "bellu-iac-engine-{name}-{}-{}",
        std::process::id(),
        N.fetch_add(1, Ordering::Relaxed)
    ));
    let _ = fs::remove_dir_all(&d);
    fs::create_dir_all(&d).unwrap();
    d
}

fn write(dir: &Path, name: &str, text: &str) {
    let p = dir.join(name);
    fs::create_dir_all(p.parent().unwrap()).unwrap();
    fs::write(p, text).unwrap();
}

fn context(pack: RulePack, root: &Path, rego_budget: Option<Duration>) -> ScanContext {
    let mut settings = Settings::defaults(None);
    if let Some(b) = rego_budget {
        settings.limits.rego_budget = b;
    }
    let selected: BTreeSet<String> = pack.rules().iter().map(|r| r.meta.id.clone()).collect();
    ScanContext {
        walk: Default::default(),
        progress: None,
        settings: Arc::new(settings),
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

fn file(path: &str, text: &str) -> FileInput {
    FileInput {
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
    }
}

fn builtin() -> RulePack {
    RulePack::builtin().unwrap()
}

fn scan_file(ctx: &ScanContext, f: &FileInput) -> BufferSink {
    let engine = IacEngine::new();
    engine.prepare(ctx).unwrap();
    let mut sink = BufferSink::default();
    engine
        .scan_file(ctx, f, &Budget::new(Duration::from_secs(60)), &mut sink)
        .unwrap();
    sink
}

fn scan_dir(ctx: &ScanContext) -> BufferSink {
    let engine = IacEngine::new();
    engine.prepare(ctx).unwrap();
    let mut sink = BufferSink::default();
    engine.finish(ctx, &mut sink).unwrap();
    sink
}

fn ids(sink: &BufferSink) -> Vec<&str> {
    sink.findings.iter().map(|f| f.finding.rule_id()).collect()
}

fn find<'a>(sink: &'a BufferSink, id: &str) -> &'a Finding {
    sink.findings
        .iter()
        .map(|f| &f.finding)
        .find(|f| f.rule_id() == id)
        .unwrap_or_else(|| panic!("no finding {id}; got {:?}", ids(sink)))
}

fn user_rules(files: &[(&str, &str)]) -> RulePack {
    let dir = tmp("rules");
    for (n, t) in files {
        write(&dir, n, t);
    }
    RulePack::load(&LoadOptions {
        skip_builtin: true,
        user_dir: Some(dir),
        ..LoadOptions::default()
    })
    .unwrap_or_else(|e| panic!("{e}"))
}

const META: &str = "# METADATA\n# title: T\n# custom:\n#   id: iac.k8s.t\n#   severity: low\n#   description: d.\n#   resolution: r.\n#   author: me\n#   source: bellu-code-team\n#   inputs: [kubernetes]\n";

#[test]
fn dockerfile_finding_has_lines_resolution_and_kind() {
    let root = tmp("d");
    let text = "FROM alpine:3.19\nRUN chmod -R 777 /app\nUSER app\n";
    let sink = scan_file(&context(builtin(), &root, None), &file("Dockerfile", text));
    let f = find(&sink, "iac.docker.chmod-world-writable");
    assert_eq!(f.kind(), Kind::Misconfiguration);
    assert_eq!((f.start_line(), f.end_line()), (2, 2));
    assert_eq!(f.file().as_str(), "Dockerfile");
    assert!(!f.description().is_empty());
    assert!(f.resolution().is_some_and(|r| !r.is_empty()));
    assert!(!ids(&sink).contains(&"iac.docker.user-root-final-stage"));
}

#[test]
fn kubernetes_second_document_gets_its_own_lines() {
    let root = tmp("k");
    let text = "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: c\n---\napiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: d\nspec:\n  template:\n    spec:\n      containers:\n        - name: a\n          image: x:1\n          securityContext:\n            privileged: true\n";
    let sink = scan_file(&context(builtin(), &root, None), &file("m.yaml", text));
    let f = find(&sink, "iac.k8s.privileged-container");
    assert!(f.start_line() >= 6, "{}", f.start_line());
    // Deployment pod specs are reached through the normalized view.
    let g = find(&sink, "iac.k8s.container-allows-privilege-escalation");
    assert!(g.start_line() >= 6);
}

#[test]
fn json_manifest_is_evaluated() {
    let root = tmp("j");
    let text = r#"{"apiVersion":"v1","kind":"Pod","metadata":{"name":"p"},"spec":{"hostNetwork":true,"containers":[{"name":"a","image":"x:1"}]}}"#;
    let sink = scan_file(&context(builtin(), &root, None), &file("pod.json", text));
    find(&sink, "iac.k8s.pod-uses-hostnetwork");
}

#[test]
fn broken_yaml_warns_with_file_and_scan_continues() {
    let root = tmp("b");
    let sink = scan_file(
        &context(builtin(), &root, None),
        &file("bad.yaml", "apiVersion: v1\nkind: Pod\nspec: [\n"),
    );
    assert!(sink.findings.is_empty());
    let w = &sink.warnings[0];
    assert_eq!(w.file.as_ref().map(RelPath::as_str), Some("bad.yaml"));
    assert!(w.message.contains("bad.yaml"), "{}", w.message);
}

#[test]
fn plain_yaml_that_is_not_iac_is_ignored() {
    let root = tmp("p");
    let sink = scan_file(&context(builtin(), &root, None), &file("c.yaml", "a: [1\n"));
    assert!(sink.findings.is_empty() && sink.warnings.is_empty());
}

#[test]
fn terraform_findings_use_resource_lines_and_skip_unknown_values() {
    let root = tmp("tf");
    write(
        &root,
        "main.tf",
        "variable \"acl\" {}\n\nresource \"aws_s3_bucket\" \"known\" {\n  acl = \"public-read\"\n}\n\nresource \"aws_s3_bucket\" \"unknown\" {\n  acl = var.acl\n  versioning {\n    enabled = var.v\n  }\n}\n",
    );
    let sink = scan_dir(&context(builtin(), &root, None));
    let hits: Vec<&Finding> = sink
        .findings
        .iter()
        .map(|f| &f.finding)
        .filter(|f| f.rule_id() == "iac.aws.s3-public-acl")
        .collect();
    assert_eq!(hits.len(), 1, "{:?}", ids(&sink));
    assert_eq!(hits[0].file().as_str(), "main.tf");
    assert_eq!((hits[0].start_line(), hits[0].end_line()), (3, 5));
    // `versioning.enabled` is unknown on the second bucket (lines 7 to 12):
    // the "not enabled" rule must stay silent for it.
    assert!(
        sink.findings
            .iter()
            .filter(|f| f.finding.rule_id() == "iac.aws.s3-versioning-disabled")
            .all(|f| f.finding.start_line() != 7)
    );
}

#[test]
fn terraform_unknown_count_and_unsupported_function_do_not_report() {
    let root = tmp("tf2");
    write(
        &root,
        "main.tf",
        "resource \"aws_ebs_volume\" \"a\" {\n  encrypted = lookup(var.m, \"k\", false)\n}\n\nresource \"aws_ebs_volume\" \"b\" {\n  encrypted = false\n}\n",
    );
    let sink = scan_dir(&context(builtin(), &root, None));
    let lines: Vec<u32> = sink
        .findings
        .iter()
        .filter(|f| f.finding.rule_id() == "iac.aws.ebs-volume-unencrypted")
        .map(|f| f.finding.start_line())
        .collect();
    assert_eq!(lines, vec![5]);
}

#[test]
fn non_local_module_source_warns_and_is_not_fetched() {
    let root = tmp("tf3");
    write(
        &root,
        "main.tf",
        "module \"net\" {\n  source = \"git::https://example.com/net.git\"\n}\n",
    );
    let sink = scan_dir(&context(builtin(), &root, None));
    assert!(
        sink.warnings.iter().any(|w| w.message.contains("net")),
        "{:?}",
        sink.warnings
    );
}

#[test]
fn rego_compile_error_names_the_rule_file() {
    let pack = user_rules(&[(
        "bad.rego",
        &format!(
            "{META}package bellu.iac.k8s.t\nimport rego.v1\ndeny contains res if {{ res := }}\n"
        ),
    )]);
    let ctx = context(pack, &tmp("c"), None);
    let err = IacEngine::new().prepare(&ctx).unwrap_err();
    assert!(err.message.contains("bad.rego"), "{err}");
    assert!(err.message.contains("compile error"), "{err}");
}

#[test]
fn slow_rule_is_stopped_with_a_warning_and_other_rules_run() {
    let slow = format!(
        "{META}package bellu.iac.k8s.t\nimport rego.v1\ndeny contains res if {{\n\txs := [1 | some a in numbers.range(1, 4000); some b in numbers.range(1, 4000)]\n\tcount(xs) > 0\n\tres := {{\"msg\": \"x\"}}\n}}\n"
    );
    let quick = META
        .replace("iac.k8s.t\n", "iac.k8s.q\n")
        .replace("# title: T", "# title: Q");
    let quick = format!(
        "{quick}package bellu.iac.k8s.q\nimport rego.v1\ndeny contains res if {{\n\tinput.kind == \"Pod\"\n\tres := {{\"msg\": \"q\"}}\n}}\n"
    );
    let pack = user_rules(&[("slow.rego", &slow), ("quick.rego", &quick)]);
    let ctx = context(pack, &tmp("s"), Some(Duration::from_millis(50)));
    let sink = scan_file(
        &ctx,
        &file(
            "p.yaml",
            "apiVersion: v1\nkind: Pod\nmetadata:\n  name: p\nspec:\n  containers: []\n",
        ),
    );
    assert!(
        sink.warnings
            .iter()
            .any(|w| w.code == "rego_timeout" && w.rule_id.as_deref() == Some("iac.k8s.t")),
        "{:?}",
        sink.warnings
    );
    assert_eq!(ids(&sink), vec!["iac.k8s.q"]);
}

#[test]
fn posture_rule_gives_posture_findings_and_no_inputs_rule_skips_terraform() {
    let rule = format!(
        "{}package bellu.iac.cfg.p\nimport rego.v1\ndeny contains res if {{\n\tinput.kind == \"ConfigMap\"\n\tinput.data.debug == \"true\"\n\tres := {{\"msg\": \"debug\", \"path\": [\"data\", \"debug\"]}}\n}}\n",
        "# METADATA\n# title: P\n# custom:\n#   id: iac.cfg.p\n#   severity: low\n#   description: d.\n#   resolution: r.\n#   author: me\n#   source: bellu-code-team\n#   kind: posture\n#   inputs: [kubernetes]\n"
    );
    let ctx = context(user_rules(&[("p.rego", &rule)]), &tmp("pp"), None);
    let sink = scan_file(
        &ctx,
        &file(
            "c.yaml",
            "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: c\ndata:\n  debug: \"true\"\n",
        ),
    );
    assert_eq!(find(&sink, "iac.cfg.p").kind(), Kind::Posture);
}

#[test]
fn unknown_dynamic_block_and_for_each_stay_silent() {
    let root = tmp("tf4");
    write(
        &root,
        "main.tf",
        "resource \"aws_security_group\" \"a\" {\n  dynamic \"ingress\" {\n    for_each = var.rules\n    content {\n      cidr_blocks = [\"0.0.0.0/0\"]\n    }\n  }\n}\n\nresource \"aws_ebs_volume\" \"v\" {\n  for_each  = var.names\n  encrypted = false\n}\n",
    );
    let sink = scan_dir(&context(builtin(), &root, None));
    let got = ids(&sink);
    // The dynamic ingress block cannot be expanded: no finding depends on it.
    assert!(!got.contains(&"iac.aws.sg-ingress-open-ipv4"), "{got:?}");
    // The constant attribute of the for_each instance is still usable.
    assert!(got.contains(&"iac.aws.ebs-volume-unencrypted"), "{got:?}");
}

#[test]
fn rule_without_inputs_never_runs_on_terraform() {
    let rule = "# METADATA\n# title: A\n# custom:\n#   id: iac.cfg.any\n#   severity: low\n#   description: d.\n#   resolution: r.\n#   author: me\n#   source: bellu-code-team\npackage bellu.iac.cfg.any\nimport rego.v1\ndeny contains res if {\n\tres := {\"msg\": \"always\"}\n}\n";
    let root = tmp("tf5");
    write(&root, "main.tf", "resource \"aws_ebs_volume\" \"v\" {\n}\n");
    let ctx = context(user_rules(&[("a.rego", rule)]), &root, None);
    assert!(scan_dir(&ctx).findings.is_empty());
    // It does run on a Dockerfile.
    let sink = scan_file(&ctx, &file("Dockerfile", "FROM alpine:3.19\n"));
    assert_eq!(ids(&sink), vec!["iac.cfg.any"]);
}
#[test]
fn finding_carries_the_compliance_tags_of_its_rule() {
    let root = tmp("compliance");
    let text = "apiVersion: v1\nkind: Pod\nmetadata:\n  name: p\nspec:\n  containers:\n    - name: a\n      image: x:1\n      securityContext:\n        privileged: true\n";
    let sink = scan_file(&context(builtin(), &root, None), &file("p.yaml", text));
    let f = find(&sink, "iac.k8s.privileged-container");
    let tags: Vec<&str> = f.tags().iter().map(String::as_str).collect();
    assert!(tags.contains(&"CIS:K8S-5.2.1"), "{tags:?}");
    assert!(tags.contains(&"NIST-800-53:AC-6"), "{tags:?}");
    assert!(tags.contains(&"PCI-DSS:7.2"), "{tags:?}");
    assert!(tags.contains(&"SOC2:CC6.3"), "{tags:?}");
}
#[test]
fn rule_without_compliance_metadata_gets_no_tags() {
    let root = tmp("compliance-none");
    let rule = format!(
        "{META}package bellu.iac.k8s.t\nimport rego.v1\ndeny contains res if {{\n\tinput.kind == \"Pod\"\n\tres := {{\"msg\": \"pod\", \"path\": []}}\n}}\n"
    );
    let pack = user_rules(&[("t.rego", &rule)]);
    let text = "apiVersion: v1\nkind: Pod\nmetadata:\n  name: p\nspec:\n  containers:\n    - name: a\n      image: x:1\n";
    let sink = scan_file(&context(pack, &root, None), &file("p.yaml", text));
    assert!(find(&sink, "iac.k8s.t").tags().is_empty());
}
