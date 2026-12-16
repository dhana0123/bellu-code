//! Non_Data_File handling: PII classification is skipped, Secret_Rules are not.
use std::collections::BTreeSet;
use std::path::PathBuf;
use std::sync::Arc;
use std::time::Duration;

use bellu_scan_config::Settings;
use bellu_scan_core::{ArtifactStore, Budget, BufferSink, Engine, NetPolicy, ScanContext};
use bellu_scan_finding::RelPath;
use bellu_scan_rules::RulePack;
use bellu_scan_secrets::{SecretsEngine, WARN_DATA_CLASSIFICATION_TRUNCATED};
use bellu_scan_walker::{FileInput, FileMeta};
use proptest::prelude::*;

const PII_PREFIX: &str = "secrets.data-classification.";
const AWS_KEY: &str = "AKIAUJGBIHHF64QKOJDG";

fn context() -> ScanContext {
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
        target_root: PathBuf::from("."),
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

fn scan(engine: &SecretsEngine, ctx: &ScanContext, path: &str, text: &str) -> BufferSink {
    let mut sink = BufferSink::default();
    engine
        .scan_file(
            ctx,
            &file(path, text),
            &Budget::new(Duration::from_secs(60)),
            &mut sink,
        )
        .unwrap();
    sink
}

/// (rule ID, start line, end line, evidence) of Secret_Rule findings.
fn secret_set(sink: &BufferSink) -> BTreeSet<(String, u32, u32, String)> {
    sink.findings
        .iter()
        .map(|f| &f.finding)
        .filter(|f| !f.rule_id().starts_with(PII_PREFIX))
        .map(|f| {
            (
                f.rule_id().to_string(),
                f.start_line(),
                f.end_line(),
                f.evidence().to_string(),
            )
        })
        .collect()
}

fn line() -> impl Strategy<Value = String> {
    prop_oneof![
        // Email detection is off, so card numbers stand in as the second
        // PII category next to phones.
        Just("card 4111 1111 1111 1111".to_owned()),
        (1u32..99, 100u32..999, 1000u32..9999)
            .prop_map(|(cc, a, b)| format!("call +{cc} {a} {b} {a}")),
        Just(format!("aws_access_key_id = \"{AWS_KEY}\"")),
        "[a-z ]{0,40}".prop_map(|s| format!("note {s}")),
    ]
}

fn non_data_path() -> impl Strategy<Value = &'static str> {
    prop::sample::select(vec![
        "package.json",
        "LICENSE",
        "x.svg",
        "legal/terms.md",
        "docs/privacy-policy.html",
        "LICENSE-MIT.txt",
    ])
}

proptest! {
    #![proptest_config(ProptestConfig::with_cases(100))]

    // Feature: scan-noise-and-bom, Property 3: Non_Data_File path removes only PII findings
    /// **Validates: Requirements 2.1, 2.2, 2.6**
    #[test]
    fn non_data_path_removes_only_pii(
        lines in prop::collection::vec(line(), 1..20),
        p in non_data_path(),
    ) {
        let ctx = context();
        let engine = SecretsEngine::new();
        engine.prepare(&ctx).unwrap();
        let text = lines.join("\n") + "\n";
        let at_p = scan(&engine, &ctx, p, &text);
        let at_q = scan(&engine, &ctx, "src/data.txt", &text);

        let pii: Vec<&str> = at_p
            .findings
            .iter()
            .map(|f| f.finding.rule_id())
            .filter(|id| id.starts_with(PII_PREFIX))
            .collect();
        prop_assert!(pii.is_empty(), "PII at {p}: {pii:?}");
        prop_assert!(
            !at_p.warnings.iter().any(|w| w.code == WARN_DATA_CLASSIFICATION_TRUNCATED),
            "truncation warning at {p}"
        );
        prop_assert_eq!(secret_set(&at_p), secret_set(&at_q), "path {}", p);
    }
}

const PHONE_RULE: &str = "secrets.data-classification.phone";

fn sprite_text() -> String {
    let p = PathBuf::from(env!("CARGO_MANIFEST_DIR"))
        .join("../../../packages/ui/src/components/provider-icons/sprite.svg");
    std::fs::read_to_string(&p).unwrap_or_else(|e| panic!("read {}: {e}", p.display()))
}

fn phone_hits(sink: &BufferSink) -> Vec<(u32, String)> {
    sink.findings
        .iter()
        .map(|f| &f.finding)
        .filter(|f| f.rule_id() == PHONE_RULE)
        .map(|f| (f.start_line(), f.evidence().to_string()))
        .collect()
}

/// **Validates: Requirements 3.5, 3.10**
#[test]
fn sprite_as_svg_has_no_phone_findings() {
    let ctx = context();
    let engine = SecretsEngine::new();
    engine.prepare(&ctx).unwrap();
    let sink = scan(&engine, &ctx, "provider-icons/sprite.svg", &sprite_text());
    let hits = phone_hits(&sink);
    assert!(hits.is_empty(), "phone findings in sprite.svg: {hits:?}");
}

/// **Validates: Requirements 3.5, 3.10**
#[test]
fn sprite_as_txt_has_no_phone_findings() {
    let ctx = context();
    let engine = SecretsEngine::new();
    engine.prepare(&ctx).unwrap();
    let sink = scan(&engine, &ctx, "provider-icons/sprite.txt", &sprite_text());
    let hits = phone_hits(&sink);
    assert!(hits.is_empty(), "phone findings in sprite.txt: {hits:?}");
}
