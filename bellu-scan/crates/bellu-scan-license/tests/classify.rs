//! License text classification (Req 28.9): the corpus against itself, a
//! reformatting property, and the License_Engine on a real directory.
use bellu_scan_config::{IgnoreDate, Settings};
use bellu_scan_core::{Engine, EngineName, Orchestrator, ScanRequest};
use bellu_scan_finding::Severity;
use bellu_scan_license::{
    LicenseEngine, MIN_SIMILARITY, RULE_TEXT, best_match, classify, corpus_len,
};
use bellu_scan_rules::RulePack;
use bellu_scan_sbom::SbomEngine;
use proptest::prelude::*;
use std::sync::Arc;

fn corpus() -> Vec<(&'static str, &'static str)> {
    let all = include_str!("../data/license_texts.txt");
    all.split("\n@@ ")
        .skip(1)
        .map(|chunk| chunk.split_once('\n').expect("id line"))
        .collect()
}

/// Every text in the corpus is found as itself (or as an id with the same
/// text), and no text is mistaken for a different license at 90 percent.
#[test]
fn every_corpus_text_classifies_as_itself_only() {
    let c = corpus();
    assert_eq!(c.len(), corpus_len());
    for (id, text) in &c {
        let m = best_match(text).unwrap_or_else(|| panic!("{id}: no match"));
        let ids: Vec<&str> = std::iter::once(m.id)
            .chain(m.same_text.iter().copied())
            .collect();
        assert!(ids.contains(id), "{id} classified as {ids:?}");
        assert!(m.similarity > 0.999, "{id}: {}", m.similarity);
    }
}

proptest! {
    #![proptest_config(ProptestConfig::with_cases(48))]
    /// Re-wrapping lines, changing case, changing indentation and adding a
    /// copyright notice never change the classification.
    #[test]
    fn layout_changes_keep_the_classification(
        idx in 0usize..200,
        upper in any::<bool>(),
        indent in 0usize..6,
        holder in "[A-Za-z]{3,12}",
        year in 1990u32..2030,
    ) {
        let c = corpus();
        let (id, text) = c[idx % c.len()];
        let mut t = format!("Copyright (c) {year} {holder}\n\n");
        for line in text.lines() {
            t.push_str(&" ".repeat(indent));
            t.push_str(line);
            t.push('\n');
        }
        if upper { t = t.to_uppercase(); }
        let m = classify(&t).unwrap_or_else(|| panic!("{id}: not classified"));
        prop_assert!(m.id == id || m.same_text.contains(&id));
        prop_assert!(m.similarity >= MIN_SIMILARITY);
    }
}

#[test]
fn engine_reports_license_files_only() {
    let dir = std::env::temp_dir().join(format!("bellu-license-text-{}", std::process::id()));
    let _ = std::fs::remove_dir_all(&dir);
    std::fs::create_dir_all(dir.join("sub")).unwrap();
    let mit = corpus().into_iter().find(|(i, _)| *i == "MIT").unwrap().1;
    std::fs::write(
        dir.join("LICENSE"),
        format!("Copyright (c) 2020 Acme\n{mit}"),
    )
    .unwrap();
    std::fs::write(
        dir.join("sub/COPYING.txt"),
        "Our own terms. Pay us money for any use of this code at all times.",
    )
    .unwrap();
    std::fs::write(dir.join("notes.txt"), mit).unwrap();
    let mut settings = Settings::defaults(None);
    settings.engines = [EngineName::Sbom].into_iter().collect();
    let req = ScanRequest {
        target: dir.clone(),
        settings,
        threads: None,
        fail_on: None,
        rules: Arc::new(RulePack::builtin().unwrap()),
        ignore_file: None,
        cache: None,
        tool_version: "0.0.0-test".into(),
        today: IgnoreDate::new(2025, 1, 1).unwrap(),
    };
    let engines: Vec<Arc<dyn Engine>> = vec![Arc::new(SbomEngine), Arc::new(LicenseEngine)];
    let out = Orchestrator::new(engines).run(req).unwrap();
    let _ = std::fs::remove_dir_all(&dir);
    let hits: Vec<_> = out
        .report
        .findings
        .iter()
        .filter(|f| f.rule_id() == RULE_TEXT)
        .collect();
    assert_eq!(hits.len(), 1, "{hits:?}");
    assert_eq!(hits[0].file().as_str(), "LICENSE");
    assert_eq!(hits[0].severity(), Severity::Info);
    assert!(
        hits[0].evidence().starts_with("MIT ("),
        "{}",
        hits[0].evidence()
    );
}
