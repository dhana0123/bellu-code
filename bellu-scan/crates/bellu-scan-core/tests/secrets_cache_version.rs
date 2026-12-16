//! Old Secrets cache entries (written under `secrets-4`, before Non_Data_File
//! skipping) are not served to the current engine (Req 2.7).
use std::path::PathBuf;
use std::sync::Arc;
use std::sync::atomic::{AtomicU64, Ordering};

use bellu_scan_cache::{Cache, CacheOptions};
use bellu_scan_config::{IgnoreDate, Settings};
use bellu_scan_core::{
    Budget, Engine, EngineError, EngineName, Interest, Orchestrator, PrepareError, RawFinding,
    ScanContext, ScanRequest, Sink,
};
use bellu_scan_finding::{
    DataClassificationDetails, Details, Finding, FingerprintSource, LineRange, NewFinding,
    Severity,
};
use bellu_scan_rules::RulePack;
use bellu_scan_secrets::SecretsEngine;
use bellu_scan_walker::{FileInput, FileMeta};

static N: AtomicU64 = AtomicU64::new(0);

struct Dir(PathBuf);

impl Dir {
    fn new() -> Self {
        let n = N.fetch_add(1, Ordering::Relaxed);
        let p = std::env::temp_dir().join(format!(
            "bellu-core-secrets-cache-{}-{n}",
            std::process::id()
        ));
        let _ = std::fs::remove_dir_all(&p);
        std::fs::create_dir_all(&p).unwrap();
        Dir(p)
    }
}

impl Drop for Dir {
    fn drop(&mut self) {
        let _ = std::fs::remove_dir_all(&self.0);
    }
}

/// Stands in for the `secrets-4` engine: same name and file interest as the
/// real one, but it reports the email PII finding that `secrets-4` gave for
/// `package.json`. Its output is cached under `secrets-4`.
struct SecretsV4(SecretsEngine);

impl Engine for SecretsV4 {
    fn name(&self) -> EngineName {
        EngineName::Secrets
    }
    fn version(&self) -> &'static str {
        "secrets-4"
    }
    fn wants(&self, meta: &FileMeta) -> Interest {
        self.0.wants(meta)
    }
    fn prepare(&self, ctx: &ScanContext) -> Result<(), PrepareError> {
        self.0.prepare(ctx)
    }
    fn scan_file(
        &self,
        _: &ScanContext,
        file: &FileInput,
        _: &Budget,
        sink: &mut dyn Sink,
    ) -> Result<(), EngineError> {
        let f = Finding::new(NewFinding {
            rule_id: "secrets.data-classification.email".into(),
            title: "Personal data: email".into(),
            description: "A value of category email was found in this file.".into(),
            severity: Severity::Low,
            file: file.meta.path.clone(),
            lines: LineRange::line(2).unwrap(),
            evidence: "email detected".into(),
            fingerprint: FingerprintSource::Snippet("email#1"),
            tags: vec!["pii".into(), "data-classification".into()],
            engines: vec![EngineName::Secrets],
            resolution: None,
            details: Details::DataClassification(DataClassificationDetails {
                category: "email".into(),
            }),
        })
        .unwrap();
        sink.finding(RawFinding::from(f));
        Ok(())
    }
}

fn request(dir: &Dir, cache: &Arc<Cache>, pack: &Arc<RulePack>) -> ScanRequest {
    let mut settings = Settings::defaults(None);
    settings.engines = [EngineName::Secrets].into_iter().collect();
    ScanRequest {
        target: dir.0.clone(),
        settings,
        threads: None,
        fail_on: None,
        rules: Arc::clone(pack),
        ignore_file: None,
        cache: Some(Arc::clone(cache)),
        tool_version: "0.0.0-test".into(),
        today: IgnoreDate::new(2025, 1, 1).unwrap(),
    }
}

fn pii_files(out: &bellu_scan_core::ScanOutcome) -> Vec<String> {
    out.report
        .findings
        .iter()
        .filter(|f| f.rule_id().starts_with("secrets.data-classification."))
        .map(|f| f.file().as_str().to_owned())
        .collect()
}

#[test]
fn secrets_4_cache_entry_for_package_json_is_not_served() {
    let d = Dir::new();
    let c = Dir::new();
    std::fs::write(
        d.0.join("package.json"),
        "{\n  \"author\": \"bob@corp.io\",\n  \"name\": \"demo\"\n}\n",
    )
    .unwrap();
    let cache = Arc::new(Cache::open(CacheOptions::new(&c.0)));
    let pack = Arc::new(RulePack::builtin().unwrap());

    // Seed: a `secrets-4` run stores the old PII finding in the cache.
    let old = Orchestrator::new(vec![Arc::new(SecretsV4(SecretsEngine::new())) as Arc<dyn Engine>])
        .run(request(&d, &cache, &pack))
        .unwrap();
    assert_eq!(pii_files(&old), ["package.json"]);

    // The current engine misses the old entry and reports no PII.
    let new = Orchestrator::new(vec![Arc::new(SecretsEngine::new()) as Arc<dyn Engine>])
        .run(request(&d, &cache, &pack))
        .unwrap();
    assert_eq!(pii_files(&new), Vec::<String>::new());
}
