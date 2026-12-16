//! `--verify-secrets` (Requirements 9.8 to 9.13) through the Engine, with a
//! recording transport in place of the network.
use std::collections::BTreeSet;
use std::fs;
use std::path::PathBuf;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::{Arc, Mutex};
use std::time::Duration;

use bellu_scan_config::Settings;
use bellu_scan_core::{ArtifactStore, Budget, BufferSink, Engine, NetPolicy, ScanContext};
use bellu_scan_finding::{Details, RelPath, Severity, Verification};
use bellu_scan_rules::{LoadOptions, RulePack};
use bellu_scan_secrets::{
    SecretsEngine, VerifyError, VerifyRequest, VerifyTransport, WARN_VERIFICATION_OFFLINE,
};
use bellu_scan_walker::{FileInput, FileMeta};

const TOKEN: &str = "tk_AbCdEfGhIjKl";
const OTHER: &str = "ot_AbCdEfGhIjKl";

/// What the fake network saw: (host, path, authorization).
type Calls = Arc<Mutex<Vec<(String, String, String)>>>;

type Answer = Box<dyn Fn() -> Result<u16, VerifyError> + Send + Sync>;

struct Fake {
    answer: Answer,
    calls: Calls,
}

impl VerifyTransport for Fake {
    fn status(&self, r: &VerifyRequest<'_>) -> Result<u16, VerifyError> {
        self.calls.lock().unwrap().push((
            r.host.to_owned(),
            r.path.to_owned(),
            r.authorization.clone(),
        ));
        assert_eq!(r.timeout, Duration::from_secs(10));
        (self.answer)()
    }
}

fn rule(id: &str, prefix: &str, verify: &str) -> String {
    format!(
        "id: secrets.t.{id}\ntitle: Test {id}\nseverity: high\nauthor: t\nsource: bellu-code-team\n\
         keywords: ['{prefix}']\nregex: '({prefix}[A-Za-z0-9]{{12}})'\nsecret_group: 1\n{verify}\
         examples:\n  positive: ['{prefix}AbCdEfGhIjKl']\n  negative: ['nothing']\n"
    )
}

struct Dir(PathBuf);

impl Drop for Dir {
    fn drop(&mut self) {
        let _ = fs::remove_dir_all(&self.0);
    }
}

fn rules() -> Dir {
    static N: AtomicUsize = AtomicUsize::new(0);
    let dir = std::env::temp_dir().join(format!(
        "bellu-scan-verify-test-{}-{}",
        std::process::id(),
        N.fetch_add(1, Ordering::Relaxed)
    ));
    fs::create_dir_all(&dir).unwrap();
    let a = rule(
        "a",
        "tk_",
        "verify: { host: api.alpha.example, method: GET, path: /v1/me, auth: bearer }\n",
    );
    fs::write(dir.join("a.yml"), a).unwrap();
    // No verify target: `unknown` under --verify-secrets.
    fs::write(dir.join("b.yml"), rule("b", "ot_", "")).unwrap();
    Dir(dir)
}

fn context(dir: &Dir, offline: bool) -> ScanContext {
    let pack = RulePack::load(&LoadOptions {
        skip_builtin: true,
        user_dir: Some(dir.0.clone()),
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
            offline,
            proxy_unix: None,
        },
        target_root: PathBuf::from("."),
    }
}

fn file(name: &str, text: &str) -> FileInput {
    FileInput {
        meta: FileMeta {
            path: RelPath::parse(name).unwrap(),
            size: text.len() as u64,
            binary: false,
            minified: false,
            vendored: false,
            generated: false,
        },
        abs_path: PathBuf::from(name),
        content: Arc::from(text.as_bytes()),
    }
}

fn run(engine: &SecretsEngine, ctx: &ScanContext, files: &[(&str, String)]) -> BufferSink {
    engine.prepare(ctx).unwrap();
    let mut sink = BufferSink::default();
    for (n, t) in files {
        engine
            .scan_file(
                ctx,
                &file(n, t),
                &Budget::new(Duration::from_secs(60)),
                &mut sink,
            )
            .unwrap();
    }
    engine.finish(ctx, &mut sink).unwrap();
    sink
}

fn engine_with(
    calls: &Calls,
    answer: impl Fn() -> Result<u16, VerifyError> + Send + Sync + 'static,
) -> SecretsEngine {
    SecretsEngine::new().with_verify_transport(Box::new(Fake {
        answer: Box::new(answer),
        calls: calls.clone(),
    }))
}

fn verification_of(sink: &BufferSink, rule_suffix: &str) -> (Option<Verification>, Severity) {
    let f = sink
        .findings
        .iter()
        .find(|f| f.finding.rule_id().ends_with(rule_suffix))
        .unwrap_or_else(|| panic!("no finding for {rule_suffix}"));
    let Details::Secret(d) = f.finding.details() else {
        panic!("not a secret finding");
    };
    (d.verification, f.finding.severity())
}

fn text() -> Vec<(&'static str, String)> {
    vec![("app.env", format!("A={TOKEN}\nB={OTHER}\n"))]
}

#[test]
fn without_the_flag_no_call_is_made_and_the_field_is_omitted() {
    let d = rules();
    let sink = run(&SecretsEngine::new(), &context(&d, false), &text());
    assert_eq!(sink.findings.len(), 2);
    assert_eq!(verification_of(&sink, ".a").0, None);
    assert_eq!(verification_of(&sink, ".b").0, None);
}

#[test]
fn active_secret_is_critical_and_goes_only_to_the_rule_host() {
    let d = rules();
    let calls = Calls::default();
    let sink = run(
        &engine_with(&calls, || Ok(200)),
        &context(&d, false),
        &text(),
    );
    assert_eq!(
        verification_of(&sink, ".a"),
        (Some(Verification::Active), Severity::Critical)
    );
    // The rule without a verify target is unknown and keeps its severity.
    assert_eq!(
        verification_of(&sink, ".b"),
        (Some(Verification::Unknown), Severity::High)
    );
    let seen = calls.lock().unwrap();
    assert_eq!(seen.len(), 1, "{seen:?}");
    assert_eq!(seen[0].0, "api.alpha.example");
    assert_eq!(seen[0].1, "/v1/me");
    assert_eq!(seen[0].2, format!("Bearer {TOKEN}"));
}

#[test]
fn status_and_failure_mapping() {
    let d = rules();
    let cases: Vec<(Result<u16, VerifyError>, Verification)> = vec![
        (Ok(401), Verification::Inactive),
        (Ok(403), Verification::Inactive),
        (Ok(429), Verification::Unknown),
        (Ok(500), Verification::Unknown),
        (Ok(503), Verification::Unknown),
        (Ok(302), Verification::Unknown),
        (Err(VerifyError::Timeout), Verification::Unknown),
        (Err(VerifyError::Network("x".into())), Verification::Unknown),
        (Err(VerifyError::Refused("x".into())), Verification::Unknown),
    ];
    for (answer, want) in cases {
        let calls = Calls::default();
        let a = answer.clone();
        let sink = run(
            &engine_with(&calls, move || a.clone()),
            &context(&d, false),
            &text(),
        );
        assert_eq!(
            verification_of(&sink, ".a"),
            (Some(want), Severity::High),
            "{answer:?}"
        );
        // The run goes on: the other Finding is still reported.
        assert_eq!(sink.findings.len(), 2);
    }
}

#[test]
fn a_repeated_value_is_verified_once() {
    let d = rules();
    let calls = Calls::default();
    let files = vec![
        ("one.env", format!("A={TOKEN}\n")),
        ("two.env", format!("A={TOKEN}\n")),
        ("three.env", format!("A={TOKEN}\n")),
    ];
    let sink = run(
        &engine_with(&calls, || Ok(200)),
        &context(&d, false),
        &files,
    );
    assert_eq!(sink.findings.len(), 3);
    assert_eq!(calls.lock().unwrap().len(), 1);
}

#[test]
fn offline_makes_no_call_and_warns() {
    let d = rules();
    let calls = Calls::default();
    let sink = run(
        &engine_with(&calls, || Ok(200)),
        &context(&d, true),
        &text(),
    );
    assert!(calls.lock().unwrap().is_empty());
    assert_eq!(verification_of(&sink, ".a").0, Some(Verification::Unknown));
    assert!(
        sink.warnings
            .iter()
            .any(|w| w.code == WARN_VERIFICATION_OFFLINE)
    );
}

#[test]
fn verification_results_are_not_cached() {
    assert!(SecretsEngine::new().cacheable());
    assert!(!SecretsEngine::new().with_verify_secrets(true).cacheable());
    assert_ne!(
        SecretsEngine::new().version(),
        SecretsEngine::new().with_verify_secrets(true).version()
    );
}

#[test]
fn the_secret_value_does_not_reach_the_finding() {
    let d = rules();
    let calls = Calls::default();
    let sink = run(
        &engine_with(&calls, || Ok(200)),
        &context(&d, false),
        &text(),
    );
    for f in &sink.findings {
        let json = serde_json::to_string(&f.finding).unwrap();
        assert!(!json.contains(TOKEN) && !json.contains(OTHER), "{json}");
    }
}

#[test]
fn only_hosts_named_by_selected_rules_are_reachable() {
    // Rule `a` is not selected, so its host is not on the allow-list and
    // its Findings are not produced.
    let d = rules();
    let mut ctx = context(&d, false);
    ctx.selected_rules = Arc::new(["secrets.t.b".to_owned()].into());
    let calls = Calls::default();
    let sink = run(&engine_with(&calls, || Ok(200)), &ctx, &text());
    assert!(calls.lock().unwrap().is_empty());
    assert_eq!(sink.findings.len(), 1);
}
