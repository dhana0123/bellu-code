//! Every built-in AI rule against its own examples through the AI_Engine
//! itself (task 14.4): a positive example is reported under the rule's ID, a
//! negative one is not (Req 30.1, 30.2). The shared harness is covered in
//! `engine.rs`.
use std::collections::BTreeSet;
use std::path::PathBuf;
use std::sync::Arc;
use std::time::Duration;

use bellu_scan_ai::AiEngine;
use bellu_scan_config::Settings;
use bellu_scan_core::{ArtifactStore, Budget, BufferSink, Engine, NetPolicy, ScanContext};
use bellu_scan_finding::{Engine as EngineName, RelPath};
use bellu_scan_rules::{Language, RulePack};
use bellu_scan_walker::{FileInput, FileMeta};

fn extension(l: Language) -> &'static str {
    match l {
        Language::Apex => "cls",
        Language::Bash => "sh",
        Language::C => "c",
        Language::Cpp => "cpp",
        Language::Csharp => "cs",
        Language::Generic => "txt",
        Language::Go => "go",
        Language::Groovy => "groovy",
        Language::Java => "java",
        Language::Javascript => "js",
        Language::Kotlin => "kt",
        Language::Php => "php",
        Language::Python => "py",
        Language::Ruby => "rb",
        Language::Rust => "rs",
        Language::Scala => "scala",
        Language::Solidity => "sol",
        Language::Swift => "swift",
        Language::Typescript => "ts",
    }
}

fn rule_ids_in(ctx: &ScanContext, language: Language, text: &str) -> Vec<String> {
    let path = format!("example.{}", extension(language));
    let input = FileInput {
        meta: FileMeta {
            path: RelPath::parse(&path).unwrap(),
            size: text.len() as u64,
            binary: false,
            minified: false,
            vendored: false,
            generated: false,
        },
        abs_path: PathBuf::from(&path),
        content: Arc::from(text.as_bytes()),
    };
    let engine = AiEngine::new();
    engine.prepare(ctx).unwrap();
    let mut sink = BufferSink::default();
    engine
        .scan_file(
            ctx,
            &input,
            &Budget::new(Duration::from_secs(60)),
            &mut sink,
        )
        .unwrap();
    sink.findings
        .iter()
        .map(|f| f.finding.rule_id().to_owned())
        .collect()
}

#[test]
fn ai_engine_reports_positive_examples_and_ignores_negative_ones() {
    let pack = RulePack::builtin().unwrap_or_else(|e| panic!("{e}"));
    let selected: BTreeSet<String> = pack.rules().iter().map(|r| r.meta.id.clone()).collect();
    let rules: Vec<_> = pack
        .rules()
        .iter()
        .map(|r| &r.rule)
        .filter(|r| r.engine() == EngineName::Ai)
        .map(|r| {
            let ex = r.examples().expect("AI rules are YAML rules");
            (
                r.meta().id.clone(),
                *r.meta()
                    .languages
                    .first()
                    .expect("AI rules name a language"),
                ex.positive.clone(),
                ex.negative.clone(),
            )
        })
        .collect();
    assert_eq!(rules.len(), 3);
    let ctx = ScanContext {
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
    };
    for (id, lang, positive, negative) in rules {
        assert!(!positive.is_empty() && !negative.is_empty(), "{id}");
        for p in &positive {
            assert!(
                rule_ids_in(&ctx, lang, p).contains(&id),
                "{id} did not fire on positive example {p:?}"
            );
        }
        for n in &negative {
            assert!(
                !rule_ids_in(&ctx, lang, n).contains(&id),
                "{id} fired on negative example {n:?}"
            );
        }
    }
}
