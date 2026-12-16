//! Orchestrator behavior with stub Engines on real temp directories.

use std::path::{Path, PathBuf};
use std::sync::Arc;
use std::sync::atomic::{AtomicU64, AtomicUsize, Ordering};

use bellu_scan_cache::{Cache, CacheOptions};
use bellu_scan_config::{IgnoreDate, Settings};
use bellu_scan_core::{
    Budget, Engine, EngineError, EngineName, EngineOutcome, ExitCode, Interest, Orchestrator,
    PrepareError, RawFinding, ScanContext, ScanError, ScanRequest, Sink, WARN_PARSER_PANIC,
};
use bellu_scan_finding::{
    CodeDetails, Details, EngineState, Finding, FingerprintSource, LineRange, NewFinding, RelPath,
    Severity,
};
use bellu_scan_rules::RulePack;
use bellu_scan_walker::{FileInput, FileMeta};
use proptest::prelude::*;

static N: AtomicU64 = AtomicU64::new(0);

struct Dir(PathBuf);

impl Dir {
    fn new() -> Self {
        let n = N.fetch_add(1, Ordering::Relaxed);
        let p = std::env::temp_dir().join(format!("bellu-core-{}-{n}", std::process::id()));
        let _ = std::fs::remove_dir_all(&p);
        std::fs::create_dir_all(&p).unwrap();
        Dir(p)
    }
    fn write(&self, rel: &str, text: &str) {
        let p = self.0.join(rel);
        std::fs::create_dir_all(p.parent().unwrap()).unwrap();
        std::fs::write(p, text).unwrap();
    }
}

impl Drop for Dir {
    fn drop(&mut self) {
        let _ = std::fs::remove_dir_all(&self.0);
    }
}

fn finding(file: &str, line: u32, rule: &str, sev: Severity, engine: EngineName) -> Finding {
    let details = Details::Code(CodeDetails {
        language: "text".into(),
        cwe: "CWE-1".into(),
        trace: vec![],
        context: None,
        fix: None,
    });
    Finding::new(NewFinding {
        rule_id: rule.into(),
        title: "t".into(),
        description: "d".into(),
        severity: sev,
        file: RelPath::parse(file).unwrap(),
        lines: LineRange::line(line).unwrap(),
        evidence: format!("{rule}@{line}"),
        fingerprint: FingerprintSource::Snippet(&format!("{rule}@{line}")),
        tags: vec![],
        engines: vec![engine],
        resolution: None,
        details,
    })
    .unwrap()
}

/// Reports one Finding per line that contains `TOKEN`, with a severity
/// taken from the word after it (`TOKEN high`), and counts calls.
struct Stub {
    name: EngineName,
    requires: &'static [EngineName],
    scans: Arc<AtomicUsize>,
    prepare_error: bool,
    finish: fn() -> Result<EngineOutcome, EngineError>,
    /// `(file, line)` of one Finding emitted from `finish`.
    finish_finding: Option<(&'static str, u32)>,
    panic_on_scan: bool,
}

impl Stub {
    fn new(name: EngineName) -> Self {
        Stub {
            name,
            requires: &[],
            scans: Arc::default(),
            prepare_error: false,
            finish: || Ok(EngineOutcome::ran()),
            finish_finding: None,
            panic_on_scan: false,
        }
    }
}

impl Engine for Stub {
    fn name(&self) -> EngineName {
        self.name
    }
    fn version(&self) -> &'static str {
        "1"
    }
    fn requires(&self) -> &'static [EngineName] {
        self.requires
    }
    fn wants(&self, _: &FileMeta) -> Interest {
        Interest::Text
    }
    fn prepare(&self, _: &ScanContext) -> Result<(), PrepareError> {
        if self.prepare_error {
            Err(PrepareError::new("bad rule"))
        } else {
            Ok(())
        }
    }
    fn scan_file(
        &self,
        _: &ScanContext,
        file: &FileInput,
        _: &Budget,
        sink: &mut dyn Sink,
    ) -> Result<(), EngineError> {
        self.scans.fetch_add(1, Ordering::SeqCst);
        assert!(!self.panic_on_scan, "boom");
        let text = String::from_utf8_lossy(&file.content);
        for (i, l) in text.lines().enumerate() {
            if let Some(rest) = l.split("TOKEN ").nth(1) {
                let sev: Severity = rest.split_whitespace().next().unwrap().parse().unwrap();
                let line = u32::try_from(i + 1).unwrap();
                sink.finding(RawFinding::from(finding(
                    file.meta.path.as_str(),
                    line,
                    &format!("{}.rule", self.name),
                    sev,
                    self.name,
                )));
            }
        }
        Ok(())
    }
    fn finish(&self, _: &ScanContext, sink: &mut dyn Sink) -> Result<EngineOutcome, EngineError> {
        if let Some((file, line)) = self.finish_finding {
            let rule = format!("{}.rule", self.name);
            sink.finding(RawFinding::from(finding(
                file,
                line,
                &rule,
                Severity::High,
                self.name,
            )));
        }
        (self.finish)()
    }
}

/// The built-in pack is slow to build in a debug profile; build it once.
fn builtin_pack() -> Arc<RulePack> {
    static PACK: std::sync::OnceLock<Arc<RulePack>> = std::sync::OnceLock::new();
    PACK.get_or_init(|| Arc::new(RulePack::builtin().unwrap()))
        .clone()
}

fn request(dir: &Path, engines: &[EngineName]) -> ScanRequest {
    let mut settings = Settings::defaults(None);
    settings.engines = engines.iter().copied().collect();
    ScanRequest {
        target: dir.to_path_buf(),
        settings,
        threads: None,
        fail_on: None,
        rules: builtin_pack(),
        ignore_file: None,
        cache: None,
        tool_version: "0.0.0-test".into(),
        today: IgnoreDate::new(2025, 1, 1).unwrap(),
    }
}

fn run(engines: Vec<Stub>, req: ScanRequest) -> Result<bellu_scan_core::ScanOutcome, ScanError> {
    Orchestrator::new(
        engines
            .into_iter()
            .map(|e| Arc::new(e) as Arc<dyn Engine>)
            .collect(),
    )
    .run(req)
}

#[test]
fn selected_engines_are_reported_and_unregistered_ones_are_skipped() {
    let d = Dir::new();
    d.write("a.txt", "TOKEN high\n");
    let out = run(
        vec![Stub::new(EngineName::Secrets), Stub::new(EngineName::Code)],
        request(&d.0, &[EngineName::Secrets, EngineName::Iac]),
    )
    .unwrap();
    let r = &out.report;
    assert_eq!(r.engines.len(), 2);
    assert_eq!(r.engines[0].name, EngineName::Iac);
    assert_eq!(r.engines[0].status, EngineState::Skipped);
    assert!(r.engines[0].reason.is_some());
    assert_eq!(r.engines[1].name, EngineName::Secrets);
    assert_eq!(r.engines[1].status, EngineState::Ran);
    // `code` was registered but not selected: it did not run.
    assert_eq!(r.findings.len(), 1);
    assert_eq!(r.findings[0].rule_id(), "secrets.rule");
    assert_eq!(r.tool.version, "0.0.0-test");
}

#[test]
fn required_engine_runs_silently_and_is_not_reported() {
    let d = Dir::new();
    d.write("a.txt", "TOKEN low\n");
    let sbom = Stub::new(EngineName::Sbom);
    let sbom_scans = Arc::clone(&sbom.scans);
    let mut vuln = Stub::new(EngineName::Vuln);
    vuln.requires = &[EngineName::Sbom];
    let out = run(vec![vuln, sbom], request(&d.0, &[EngineName::Vuln])).unwrap();
    assert_eq!(sbom_scans.load(Ordering::SeqCst), 1);
    let names: Vec<_> = out.report.engines.iter().map(|e| e.name).collect();
    assert_eq!(names, [EngineName::Vuln]);
    // Only vuln's own Finding is reported.
    assert_eq!(out.report.findings.len(), 1);
    assert_eq!(out.report.findings[0].rule_id(), "vuln.rule");
}

#[test]
fn bad_target_rule_id_and_prepare_error_run_no_engine() {
    let d = Dir::new();
    d.write("a.txt", "TOKEN high\n");

    let e = Stub::new(EngineName::Code);
    let scans = Arc::clone(&e.scans);
    let missing = d.0.join("nope");
    let err = run(vec![e], request(&missing, &[EngineName::Code])).unwrap_err();
    assert!(matches!(err, ScanError::Target { .. }));
    assert!(err.to_string().contains("nope"));
    assert_eq!(err.exit_code(), ExitCode::Usage);

    let mut req = request(&d.0, &[EngineName::Code]);
    req.settings.rules.enable = vec!["no.such.rule".into()];
    let err = run(vec![Stub::new(EngineName::Code)], req).unwrap_err();
    assert!(matches!(err, ScanError::Rules(_)));
    assert!(err.to_string().contains("no.such.rule"));

    let mut bad = Stub::new(EngineName::Code);
    bad.prepare_error = true;
    let bad_scans = Arc::clone(&bad.scans);
    let err = run(vec![bad], request(&d.0, &[EngineName::Code])).unwrap_err();
    assert!(matches!(err, ScanError::Prepare { .. }));
    assert_eq!(
        scans.load(Ordering::SeqCst) + bad_scans.load(Ordering::SeqCst),
        0
    );
}

#[test]
fn fail_on_gives_exit_1_after_a_complete_report() {
    let d = Dir::new();
    d.write("a.txt", "TOKEN medium\n");
    let mut req = request(&d.0, &[EngineName::Code]);
    let out = run(vec![Stub::new(EngineName::Code)], req).unwrap();
    assert_eq!(out.exit, ExitCode::Success);
    assert_eq!(out.report.findings.len(), 1);

    req = request(&d.0, &[EngineName::Code]);
    req.fail_on = Some(Severity::Medium);
    let out = run(vec![Stub::new(EngineName::Code)], req).unwrap();
    assert_eq!(out.exit, ExitCode::FindingsAtThreshold);

    req = request(&d.0, &[EngineName::Code]);
    req.fail_on = Some(Severity::High);
    let out = run(vec![Stub::new(EngineName::Code)], req).unwrap();
    assert_eq!(out.exit, ExitCode::Success);
}

#[test]
fn suppressed_findings_do_not_trigger_fail_on() {
    let d = Dir::new();
    d.write(
        "a.txt",
        "# bellu-scan:ignore code.rule accepted\nTOKEN critical\n",
    );
    let mut req = request(&d.0, &[EngineName::Code]);
    req.fail_on = Some(Severity::Info);
    let out = run(vec![Stub::new(EngineName::Code)], req).unwrap();
    assert_eq!(out.exit, ExitCode::Success);
    assert!(out.report.findings.is_empty());
    assert_eq!(out.report.suppressed.len(), 1);
}

#[test]
fn finding_from_finish_is_suppressed_by_an_inline_comment() {
    let d = Dir::new();
    d.write(
        "main.tf",
        "# bellu-scan:ignore code.rule accepted\nresource \"x\" \"y\" {}\n",
    );
    d.write("other.tf", "resource \"x\" \"z\" {}\n");
    let mut stub = Stub::new(EngineName::Code);
    stub.finish_finding = Some(("main.tf", 2));
    let out = run(vec![stub], request(&d.0, &[EngineName::Code])).unwrap();
    assert!(out.report.findings.is_empty(), "{:?}", out.report.findings);
    assert_eq!(out.report.suppressed.len(), 1);
    // Without the comment the same finding stays reported.
    let mut stub = Stub::new(EngineName::Code);
    stub.finish_finding = Some(("other.tf", 1));
    let out = run(vec![stub], request(&d.0, &[EngineName::Code])).unwrap();
    assert_eq!(out.report.findings.len(), 1);
    assert!(out.report.suppressed.is_empty());
}
#[test]
fn engine_error_in_finish_exits_3_even_with_a_threshold_match() {
    let d = Dir::new();
    d.write("a.txt", "TOKEN critical\n");
    let mut e = Stub::new(EngineName::Code);
    e.finish = || Err(EngineError::new("disk gone"));
    let mut req = request(&d.0, &[EngineName::Code]);
    req.fail_on = Some(Severity::Low);
    let out = run(vec![e], req).unwrap();
    assert_eq!(out.exit, ExitCode::Internal);
    assert_eq!(out.report.engines[0].status, EngineState::Failed);
    assert!(out.internal_errors[0].contains("disk gone"));
    assert_eq!(out.report.findings.len(), 1);
}

#[test]
fn engine_reported_failure_does_not_change_the_exit_code() {
    let d = Dir::new();
    d.write("a.txt", "nothing\n");
    let mut e = Stub::new(EngineName::Vuln);
    e.finish = || Ok(EngineOutcome::failed("both sources failed"));
    let out = run(vec![e], request(&d.0, &[EngineName::Vuln])).unwrap();
    assert_eq!(out.exit, ExitCode::Success);
    assert_eq!(out.report.engines[0].status, EngineState::Failed);
    assert_eq!(
        out.report.engines[0].reason.as_deref(),
        Some("both sources failed")
    );
}

#[test]
fn dependent_of_a_failed_engine_is_skipped() {
    let d = Dir::new();
    d.write("a.txt", "x\n");
    let mut sbom = Stub::new(EngineName::Sbom);
    sbom.finish = || Err(EngineError::new("x"));
    let mut vuln = Stub::new(EngineName::Vuln);
    vuln.requires = &[EngineName::Sbom];
    let out = run(
        vec![sbom, vuln],
        request(&d.0, &[EngineName::Sbom, EngineName::Vuln]),
    )
    .unwrap();
    let vuln = out
        .report
        .engines
        .iter()
        .find(|e| e.name == EngineName::Vuln);
    assert_eq!(vuln.unwrap().status, EngineState::Skipped);
    assert_eq!(out.exit, ExitCode::Internal);
}

#[test]
fn a_panic_becomes_a_parser_panic_warning_and_the_scan_continues() {
    let d = Dir::new();
    d.write("a.txt", "TOKEN high\n");
    let mut p = Stub::new(EngineName::Crypto);
    p.panic_on_scan = true;
    let ok = Stub::new(EngineName::Code);
    let out = run(
        vec![p, ok],
        request(&d.0, &[EngineName::Crypto, EngineName::Code]),
    )
    .unwrap();
    assert_eq!(out.exit, ExitCode::Success);
    assert_eq!(out.report.findings.len(), 1);
    let w = &out.report.warnings;
    assert_eq!(w.len(), 1);
    assert_eq!(w[0].code, WARN_PARSER_PANIC);
    assert_eq!(w[0].file.as_ref().unwrap().as_str(), "a.txt");
}

#[test]
fn second_run_is_served_from_the_file_cache() {
    let d = Dir::new();
    let c = Dir::new();
    d.write("a.txt", "TOKEN high\n");
    d.write("b.txt", "none\n");
    let cache = Arc::new(Cache::open(CacheOptions::new(&c.0)));
    let mut ids = Vec::new();
    let mut counts = Vec::new();
    for _ in 0..2 {
        let e = Stub::new(EngineName::Secrets);
        counts.push(Arc::clone(&e.scans));
        let mut req = request(&d.0, &[EngineName::Secrets]);
        req.cache = Some(Arc::clone(&cache));
        let out = run(vec![e], req).unwrap();
        ids.push(out.report.findings[0].stable_id().to_owned());
    }
    assert_eq!(counts[0].load(Ordering::SeqCst), 2);
    assert_eq!(counts[1].load(Ordering::SeqCst), 0);
    assert_eq!(ids[0], ids[1]);
}

#[test]
fn walker_skips_and_exclude_globs_reach_the_report() {
    let d = Dir::new();
    d.write("a.txt", "TOKEN high\n");
    d.write("skip/b.txt", "TOKEN high\n");
    let mut req = request(&d.0, &[EngineName::Code]);
    req.settings.limits.file_size = 5;
    let out = run(vec![Stub::new(EngineName::Code)], req).unwrap();
    assert!(out.report.findings.is_empty());
    assert_eq!(out.report.skipped.len(), 2);

    let mut req = request(&d.0, &[EngineName::Code]);
    req.settings.exclude = vec!["skip/".into()];
    let out = run(vec![Stub::new(EngineName::Code)], req).unwrap();
    assert_eq!(out.report.findings.len(), 1);
}

fn sev() -> impl Strategy<Value = Severity> {
    prop::sample::select(Severity::ALL.to_vec())
}

proptest! {
    #![proptest_config(ProptestConfig::with_cases(24))]

    /// **Validates: Requirements 1.9** (Property 12): every reported Finding
    /// has severity at least the threshold, and every produced Finding at or
    /// above it is reported.
    #[test]
    fn severity_threshold_filter(
        sevs in prop::collection::vec(sev(), 1..8),
        threshold in sev(),
    ) {
        let d = Dir::new();
        let text: String = sevs.iter().map(|s| format!("TOKEN {s}\n")).collect();
        d.write("a.txt", &text);
        let mut req = request(&d.0, &[EngineName::Code]);
        req.settings.severity = threshold;
        let out = run(vec![Stub::new(EngineName::Code)], req).unwrap();
        let want = sevs.iter().filter(|s| **s >= threshold).count();
        prop_assert_eq!(out.report.findings.len(), want);
        prop_assert!(out.report.findings.iter().all(|f| f.severity() >= threshold));
    }

    /// **Validates: Requirements 1.2, 6.1, 6.2, 6.3** (Property 22 through
    /// the Orchestrator): exit 1 exactly when a reported Finding is at or
    /// above `fail_on`; 0 without it.
    #[test]
    fn exit_code_matches_reported_findings(
        sevs in prop::collection::vec(sev(), 0..6),
        fail_on in prop::option::of(sev()),
    ) {
        let d = Dir::new();
        let mut text: String = sevs.iter().map(|s| format!("TOKEN {s}\n")).collect();
        text.push_str("end\n");
        d.write("a.txt", &text);
        let mut req = request(&d.0, &[EngineName::Code]);
        req.fail_on = fail_on;
        let out = run(vec![Stub::new(EngineName::Code)], req).unwrap();
        let hit = fail_on.is_some_and(|t| sevs.iter().any(|s| *s >= t));
        let want = if hit { ExitCode::FindingsAtThreshold } else { ExitCode::Success };
        prop_assert_eq!(out.exit, want);
    }
}

proptest! {
    #![proptest_config(ProptestConfig::with_cases(12))]

    // Feature: bellu-scan, Property 1: Engine selection and argument validation
    /// **Validates: Requirements 1.2, 1.3**
    ///
    /// A valid `--engines` list reaches the Report: its `engines` list holds
    /// exactly the named Engines. Rejection of bad lists is checked in
    /// `args.rs` (`engine_list_with_a_bad_item_is_rejected`).
    #[test]
    fn report_engines_equal_the_selected_list(
        idx in prop::collection::vec(0usize..7, 1..10),
    ) {
        use bellu_scan_core::{SELECTABLE_ENGINES, parse_engines};
        let names: Vec<&str> = idx.iter().map(|i| SELECTABLE_ENGINES[*i].as_str()).collect();
        let selected = parse_engines(&names.join(",")).unwrap();
        let d = Dir::new();
        d.write("a.txt", "none\n");
        let mut req = request(&d.0, &[]);
        req.settings.engines = selected.clone();
        let stubs = SELECTABLE_ENGINES.into_iter().map(Stub::new).collect();
        let out = run(stubs, req).unwrap();
        let got: std::collections::BTreeSet<EngineName> =
            out.report.engines.iter().map(|e| e.name).collect();
        prop_assert_eq!(got, selected);
        prop_assert_eq!(out.report.engines.len(), names.iter().collect::<std::collections::BTreeSet<_>>().len());
    }
}

proptest! {
    // Feature: bellu-scan, Property 1: Engine selection and argument validation
    /// **Validates: Requirements 1.10, 6.4, 7.2**
    ///
    /// `--severity` / `--fail-on` accept exactly the five level names; any
    /// other value is rejected with a message naming the flag, the value and
    /// every valid value.
    #[test]
    fn severity_values_are_validated(
        value in prop_oneof![
            prop::sample::select(vec!["critical", "high", "medium", "low", "info"]).prop_map(String::from),
            "[a-zA-Z ]{0,10}",
        ],
        fail_on in any::<bool>(),
    ) {
        use bellu_scan_core::parse_severity;
        let flag = if fail_on { "--fail-on" } else { "--severity" };
        let valid = Severity::ALL.iter().any(|s| s.as_str() == value);
        match parse_severity(flag, &value) {
            Ok(s) => {
                prop_assert!(valid);
                prop_assert_eq!(s.as_str(), value.as_str());
            }
            Err(e) => {
                prop_assert!(!valid);
                let msg = e.to_string();
                let quoted = format!("`{value}`");
                prop_assert!(msg.contains(flag) && msg.contains(&quoted), "{}", msg);
                for s in Severity::ALL {
                    prop_assert!(msg.contains(s.as_str()), "{}", msg);
                }
            }
        }
    }

    // Feature: bellu-scan, Property 1: Engine selection and argument validation
    /// **Validates: Requirements 7.2**
    ///
    /// `--threads` accepts exactly decimal integers of at least 1 (that fit
    /// in `usize`); anything else is rejected naming the value.
    #[test]
    fn threads_values_are_validated(
        value in prop_oneof![
            (1usize..100_000).prop_map(|n| n.to_string()),
            "[0-9]{0,3}",
            "[-+ .a-z0-9]{0,6}",
        ],
    ) {
        use bellu_scan_core::parse_threads;
        let valid = !value.is_empty()
            && value.bytes().all(|b| b.is_ascii_digit())
            && value.parse::<usize>().is_ok_and(|n| n >= 1);
        match parse_threads(&value) {
            Ok(n) => {
                prop_assert!(valid, "{} accepted", value);
                prop_assert_eq!(n.get(), value.parse::<usize>().unwrap());
            }
            Err(e) => {
                prop_assert!(!valid, "{} rejected", value);
                let quoted = format!("`{value}`");
                prop_assert!(e.to_string().contains(&quoted));
            }
        }
    }
}

fn with_lines(d: &Dir, lines: &[(&str, &str)]) {
    for (f, sev) in lines {
        d.write(f, &format!("TOKEN {sev}\n"));
    }
}

fn ids(out: &bellu_scan_core::ScanOutcome) -> Vec<String> {
    out.report
        .findings
        .iter()
        .map(|f| f.stable_id().to_owned())
        .collect()
}

#[test]
fn baseline_omits_listed_findings_from_report_and_fail_on() {
    let d = Dir::new();
    with_lines(&d, &[("a.txt", "high"), ("b.txt", "low")]);
    let first = run(
        vec![Stub::new(EngineName::Secrets)],
        request(&d.0, &[EngineName::Secrets]),
    )
    .unwrap();
    let all = ids(&first);
    assert_eq!(all.len(), 2);
    let baseline = bellu_scan_finding::Baseline::from_ids([all[0].clone()]);
    let mut req = request(&d.0, &[EngineName::Secrets]);
    req.fail_on = Some(Severity::High);
    let out = Orchestrator::new(vec![Arc::new(Stub::new(EngineName::Secrets))])
        .baseline(baseline)
        .run(req)
        .unwrap();
    assert_eq!(ids(&out), vec![all[1].clone()]);
    assert!(
        out.report
            .warnings
            .iter()
            .any(|w| w.code == bellu_scan_core::WARN_BASELINE_SUPPRESSED)
    );
    // The omitted finding was the only one at or above `--fail-on`.
    assert_eq!(out.exit, ExitCode::Success);
}

#[test]
fn capture_baseline_holds_all_reported_ids_even_when_a_baseline_omits_some() {
    let d = Dir::new();
    with_lines(&d, &[("a.txt", "high"), ("b.txt", "low")]);
    let first = run(
        vec![Stub::new(EngineName::Secrets)],
        request(&d.0, &[EngineName::Secrets]),
    )
    .unwrap();
    let all = ids(&first);
    let out = Orchestrator::new(vec![Arc::new(Stub::new(EngineName::Secrets))])
        .baseline(bellu_scan_finding::Baseline::from_ids([all[0].clone()]))
        .capture_baseline()
        .run(request(&d.0, &[EngineName::Secrets]))
        .unwrap();
    let got: Vec<String> = out.baseline.unwrap().ids().map(str::to_owned).collect();
    let mut want = all;
    want.sort();
    assert_eq!(got, want);
}

#[test]
fn stream_emits_findings_at_or_above_threshold_and_not_in_baseline() {
    let d = Dir::new();
    with_lines(
        &d,
        &[("a.txt", "high"), ("b.txt", "low"), ("c.txt", "high")],
    );
    let first = run(
        vec![Stub::new(EngineName::Secrets)],
        request(&d.0, &[EngineName::Secrets]),
    )
    .unwrap();
    let skip = first
        .report
        .findings
        .iter()
        .find(|f| f.file().as_str() == "c.txt")
        .unwrap()
        .stable_id()
        .to_owned();
    let seen = Arc::new(std::sync::Mutex::new(Vec::<String>::new()));
    let sink = Arc::clone(&seen);
    let mut req = request(&d.0, &[EngineName::Secrets]);
    req.settings.severity = Severity::Medium;
    Orchestrator::new(vec![Arc::new(Stub::new(EngineName::Secrets))])
        .baseline(bellu_scan_finding::Baseline::from_ids([skip]))
        .stream(Arc::new(move |f: &Finding| {
            sink.lock().unwrap().push(f.file().as_str().to_owned());
        }))
        .run(req)
        .unwrap();
    assert_eq!(*seen.lock().unwrap(), vec!["a.txt".to_owned()]);
}

#[test]
fn extra_findings_take_the_same_path_as_engine_findings() {
    use bellu_scan_core::image::base::{base_from_config, base_update_finding};
    let d = Dir::new();
    d.write("a.txt", "nothing\n");
    let cfg = serde_json::json!({"config": {"Labels": {"org.opencontainers.image.base.name": "debian:12-slim"}}});
    let f = base_update_finding(&base_from_config(&cfg).unwrap(), "13-slim").unwrap();
    let run_with =
        |severity: Severity, fail_on: Option<Severity>, baseline: Option<Vec<String>>| {
            let mut req = request(&d.0, &[EngineName::Vuln]);
            req.settings.severity = severity;
            req.fail_on = fail_on;
            let mut o = Orchestrator::new(vec![]).extra_findings(vec![f.clone()]);
            if let Some(b) = baseline {
                o = o.baseline(bellu_scan_finding::Baseline::from_ids(b));
            }
            o.run(req).unwrap()
        };
    let out = run_with(Severity::Info, None, None);
    assert_eq!(out.report.findings.len(), 1);
    assert_eq!(out.report.findings[0].rule_id(), "vuln.base-image-update");
    assert_eq!(out.exit, ExitCode::Success);
    // `--fail-on info` counts it; a higher severity filter drops it; a baseline omits it.
    assert_eq!(
        run_with(Severity::Info, Some(Severity::Info), None).exit,
        ExitCode::FindingsAtThreshold
    );
    assert!(
        run_with(Severity::Low, None, None)
            .report
            .findings
            .is_empty()
    );
    let id = f.stable_id().to_owned();
    assert!(
        run_with(Severity::Info, None, Some(vec![id]))
            .report
            .findings
            .is_empty()
    );
}
proptest! {
    #![proptest_config(ProptestConfig::with_cases(16))]
    // Feature: bellu-scan, Property 55: Baseline filtering and write
    /// **Validates: Requirements 6.7, 6.8, 6.9, 6.10**
    #[test]
    fn baseline_filters_exactly_the_listed_ids(
        sevs in proptest::collection::vec(0usize..3, 1..6),
        picks in proptest::collection::vec(any::<bool>(), 6),
    ) {
        let d = Dir::new();
        let names = ["low", "medium", "high"];
        for (i, s) in sevs.iter().enumerate() {
            d.write(&format!("f{i}.txt"), &format!("TOKEN {}\n", names[*s]));
        }
        let all = run(
            vec![Stub::new(EngineName::Secrets)],
            request(&d.0, &[EngineName::Secrets]),
        )
        .unwrap();
        let all_ids = ids(&all);
        let listed: Vec<String> = all_ids
            .iter()
            .zip(&picks)
            .filter(|(_, p)| **p)
            .map(|(i, _)| i.clone())
            .collect();
        let out = Orchestrator::new(vec![Arc::new(Stub::new(EngineName::Secrets))])
            .baseline(bellu_scan_finding::Baseline::from_ids(listed.clone()))
            .capture_baseline()
            .run(request(&d.0, &[EngineName::Secrets]))
            .unwrap();
        let want: Vec<String> = all_ids.iter().filter(|i| !listed.contains(i)).cloned().collect();
        prop_assert_eq!(ids(&out), want);
        let baseline = out.baseline.unwrap();
        let written: Vec<String> = baseline.ids().map(str::to_owned).collect();
        let mut sorted = all_ids.clone();
        sorted.sort();
        sorted.dedup();
        prop_assert_eq!(&written, &sorted);
        // The written file parses back to the same set and holds nothing
        // but the version and the Stable_IDs (no evidence or secret value).
        let text = baseline.to_json();
        prop_assert_eq!(&bellu_scan_finding::Baseline::parse(&text).unwrap(), &baseline);
        prop_assert!(!text.contains("TOKEN"), "{}", text);
        // Scanning again with the written file reports nothing.
        let again = Orchestrator::new(vec![Arc::new(Stub::new(EngineName::Secrets))])
            .baseline(bellu_scan_finding::Baseline::parse(&text).unwrap())
            .run(request(&d.0, &[EngineName::Secrets]))
            .unwrap();
        prop_assert!(ids(&again).is_empty());
    }
}

proptest! {
    #![proptest_config(ProptestConfig::with_cases(128))]
    // Feature: bellu-scan, Property 55: Baseline filtering and write
    /// **Validates: Requirements 6.8**
    #[test]
    fn invalid_baseline_files_are_rejected(text in "\\PC{0,60}") {
        prop_assert!(bellu_scan_finding::Baseline::parse(&text).is_err());
    }
}
