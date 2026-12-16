//! Properties 41 and 42 of the bellu-scan design (IaC_Engine).
use std::collections::BTreeSet;
use std::fs;
use std::path::{Path, PathBuf};
use std::sync::Arc;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::time::Duration;

use bellu_scan_config::Settings;
use bellu_scan_core::{ArtifactStore, Budget, BufferSink, Engine, NetPolicy, ScanContext};
use bellu_scan_finding::{Kind, RelPath, Severity};
use bellu_scan_iac::IacEngine;
use bellu_scan_rules::{LoadOptions, RulePack};
use bellu_scan_walker::{FileInput, FileMeta};
use proptest::prelude::*;

fn tmp(name: &str) -> PathBuf {
    static N: AtomicUsize = AtomicUsize::new(0);
    let d = std::env::temp_dir().join(format!(
        "bellu-iac-prop-{name}-{}-{}",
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

fn context(pack: RulePack, root: &Path) -> ScanContext {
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

fn scan_dir(ctx: &ScanContext) -> BufferSink {
    let engine = IacEngine::new();
    engine.prepare(ctx).unwrap();
    let mut sink = BufferSink::default();
    engine.finish(ctx, &mut sink).unwrap();
    sink
}

fn scan_file(ctx: &ScanContext, path: &str, text: &str) -> BufferSink {
    let f = FileInput {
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
    let engine = IacEngine::new();
    engine.prepare(ctx).unwrap();
    let mut sink = BufferSink::default();
    engine
        .scan_file(ctx, &f, &Budget::new(Duration::from_secs(60)), &mut sink)
        .unwrap();
    sink
}

/// A pack holding only the built-in EBS rule, which keeps each case fast.
fn ebs_pack() -> RulePack {
    let src = Path::new(env!("CARGO_MANIFEST_DIR"))
        .join("../../rules/iac/terraform/aws/ebs-volume-unencrypted.rego");
    let dir = tmp("ebs-rule");
    write(&dir, "ebs.rego", &fs::read_to_string(src).unwrap());
    RulePack::load(&LoadOptions {
        skip_builtin: true,
        user_dir: Some(dir),
        ..LoadOptions::default()
    })
    .unwrap_or_else(|e| panic!("{e}"))
}

fn ebs_lines(sink: &BufferSink) -> Vec<(u32, u32)> {
    sink.findings
        .iter()
        .filter(|f| f.finding.rule_id() == "iac.aws.ebs-volume-unencrypted")
        .map(|f| (f.finding.start_line(), f.finding.end_line()))
        .collect()
}

proptest! {
    #![proptest_config(ProptestConfig::with_cases(24))]

    /// Property 41: Terraform unknowns produce no dependent findings.
    ///
    /// **Validates: Requirements 23.3, 23.5, 23.6**
    #[test]
    fn prop41_unknown_values_are_silent_and_resolved_values_report(
        name in "[a-z][a-z0-9_]{0,8}",
        res in "[a-z][a-z0-9_]{0,8}",
        pad in 0usize..4,
        unknown in prop_oneof![
            Just("var.{N}"),
            Just("module.remote.out"),
            Just("lookup(var.{N}, \"k\", false)"),
            Just("!var.{N}"),
        ],
    ) {
        let expr = unknown.replace("{N}", &name);
        let padding = "\n".repeat(pad);
        let head = format!(
            "variable \"{name}\" {{}}\nmodule \"remote\" {{\n  source = \"hashicorp/consul/aws\"\n}}\n{padding}"
        );

        // Unresolvable: no finding may depend on the attribute.
        let root = tmp("u");
        write(&root, "main.tf", &format!(
            "{head}resource \"aws_ebs_volume\" \"{res}\" {{\n  encrypted = {expr}\n}}\n"));
        let sink = scan_dir(&context(ebs_pack(), &root));
        prop_assert!(ebs_lines(&sink).is_empty(), "reported for `{expr}`: {:?}", ebs_lines(&sink));

        // Resolved to a violating constant (variable default or literal): reported.
        let resolved = tmp("r");
        write(&resolved, "main.tf", &format!(
            "variable \"{name}\" {{\n  default = false\n}}\n{padding}resource \"aws_ebs_volume\" \"{res}\" {{\n  encrypted = var.{name}\n}}\n"));
        let lit = tmp("l");
        write(&lit, "main.tf", &format!(
            "{head}resource \"aws_ebs_volume\" \"{res}\" {{\n  encrypted = false\n}}\n"));
        for dir in [&resolved, &lit] {
            let sink = scan_dir(&context(ebs_pack(), dir));
            prop_assert_eq!(ebs_lines(&sink).len(), 1);
        }
        for d in [root, resolved, lit] {
            let _ = fs::remove_dir_all(d);
        }
    }

    /// Property 42: IaC finding metadata and Kind.
    ///
    /// **Validates: Requirements 23.8, 23.12, 23.13**
    #[test]
    fn prop42_finding_carries_rule_metadata_and_kind(
        sev in 0usize..4,
        posture in any::<bool>(),
        id_tail in "[a-z]{3,8}",
        desc in "[A-Z][a-z]{2,10} [a-z]{2,10}\\.",
        resolution in "[A-Z][a-z]{2,10} [a-z]{2,10}\\.",
        before in 0usize..3,
        after in 0usize..3,
    ) {
        let sev_name = ["low", "medium", "high", "critical"][sev];
        let want_sev = [Severity::Low, Severity::Medium, Severity::High, Severity::Critical][sev];
        let id = format!("iac.cfg.{id_tail}");
        let kind_line = if posture { "#   kind: posture\n" } else { "" };
        let rule = format!(
            "# METADATA\n# title: T\n# custom:\n#   id: {id}\n#   severity: {sev_name}\n#   description: {desc}\n#   resolution: {resolution}\n#   author: me\n#   source: bellu-code-team\n{kind_line}#   inputs: [kubernetes]\npackage bellu.iac.cfg.{id_tail}\nimport rego.v1\ndeny contains res if {{\n\tinput.kind == \"ConfigMap\"\n\tinput.data.debug == \"true\"\n\tres := {{\"msg\": \"debug\", \"path\": [\"data\", \"debug\"]}}\n}}\n"
        );
        let dir = tmp("rules");
        write(&dir, "r.rego", &rule);
        let pack = RulePack::load(&LoadOptions {
            skip_builtin: true,
            user_dir: Some(dir.clone()),
            ..LoadOptions::default()
        })
        .unwrap_or_else(|e| panic!("{e}"));
        let ctx = context(pack, &tmp("root"));

        // The offending document sits after `before` other documents and
        // before `after` more; every finding must fall inside its lines.
        let other = "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: ok\ndata:\n  debug: \"false\"\n";
        let bad = "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: bad\ndata:\n  debug: \"true\"\n";
        let mut text = String::new();
        for _ in 0..before { text.push_str(other); text.push_str("---\n"); }
        let first = text.lines().count() as u32 + 1;
        text.push_str(bad);
        let last = text.lines().count() as u32;
        for _ in 0..after { text.push_str("---\n"); text.push_str(other); }

        let sink = scan_file(&ctx, "c.yaml", &text);
        prop_assert_eq!(sink.findings.len(), 1, "{:?}", sink.findings.len());
        let f = &sink.findings[0].finding;
        prop_assert_eq!(f.rule_id(), id.as_str());
        prop_assert_eq!(f.severity(), want_sev);
        prop_assert!(f.description().starts_with(&desc), "{}", f.description());
        prop_assert_eq!(f.resolution(), Some(resolution.as_str()));
        prop_assert_eq!(f.file().as_str(), "c.yaml");
        prop_assert!(f.start_line() >= first && f.end_line() <= last && f.start_line() <= f.end_line(),
            "lines {}-{} outside {first}-{last}", f.start_line(), f.end_line());
        prop_assert_eq!(f.kind(), if posture { Kind::Posture } else { Kind::Misconfiguration });
        let _ = fs::remove_dir_all(dir);
    }
}
