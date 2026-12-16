//! `--diff`, `--staged` and `--incremental` through the Orchestrator, with a
//! stub Engine on real temp directories and real git repositories
//! (Requirements 6.11 to 6.16, 7.17).
use std::collections::BTreeMap;
use std::path::{Path, PathBuf};
use std::process::Command;
use std::sync::atomic::{AtomicU64, AtomicUsize, Ordering};
use std::sync::{Arc, OnceLock};

use bellu_scan_cache::{Cache, CacheOptions};
use bellu_scan_config::{IgnoreDate, Settings};
use bellu_scan_core::{
    Budget, Engine, EngineError, EngineName, EngineOutcome, ExitCode, GitMode, Interest,
    Orchestrator, PrepareError, RawFinding, ScanContext, ScanError, ScanOutcome, ScanRequest, Sink,
};
use bellu_scan_finding::{
    CodeDetails, Details, Finding, FingerprintSource, LineRange, NewFinding, RelPath, Severity,
};
use bellu_scan_rules::RulePack;
use bellu_scan_walker::{FileInput, FileMeta, GitError};
use proptest::prelude::*;

static N: AtomicU64 = AtomicU64::new(0);

struct Dir(PathBuf);

impl Dir {
    fn new() -> Self {
        let n = N.fetch_add(1, Ordering::Relaxed);
        let p = std::env::temp_dir().join(format!("bellu-gi-{}-{n}", std::process::id()));
        let _ = std::fs::remove_dir_all(&p);
        std::fs::create_dir_all(&p).unwrap();
        Dir(p)
    }
    fn write(&self, rel: &str, text: &str) {
        let p = self.0.join(rel);
        std::fs::create_dir_all(p.parent().unwrap()).unwrap();
        std::fs::write(p, text).unwrap();
    }
    fn git(&self, args: &[&str]) {
        let out = Command::new("git")
            .args(["-c", "user.name=t", "-c", "user.email=t@example.com"])
            .args(args)
            .current_dir(&self.0)
            .output()
            .unwrap();
        assert!(
            out.status.success(),
            "{}",
            String::from_utf8_lossy(&out.stderr)
        );
    }
}

impl Drop for Dir {
    fn drop(&mut self) {
        let _ = std::fs::remove_dir_all(&self.0);
    }
}

/// One Finding per line holding `TOKEN`; counts its `scan_file` calls.
struct Stub {
    scans: Arc<AtomicUsize>,
}

impl Engine for Stub {
    fn name(&self) -> EngineName {
        EngineName::Secrets
    }
    fn version(&self) -> &'static str {
        "1"
    }
    fn wants(&self, _: &FileMeta) -> Interest {
        Interest::Text
    }
    fn prepare(&self, _: &ScanContext) -> Result<(), PrepareError> {
        Ok(())
    }
    fn scan_file(
        &self,
        _: &ScanContext,
        file: &FileInput,
        _: &Budget,
        sink: &mut dyn Sink,
    ) -> Result<(), EngineError> {
        self.scans.fetch_add(1, Ordering::SeqCst);
        let text = String::from_utf8_lossy(&file.content);
        for (i, l) in text
            .lines()
            .enumerate()
            .filter(|(_, l)| l.contains("TOKEN"))
        {
            let n = u32::try_from(i + 1).unwrap();
            let details = Details::Code(CodeDetails {
                language: "text".into(),
                cwe: "CWE-1".into(),
                trace: vec![],
                context: None,
                fix: None,
            });
            let f = Finding::new(NewFinding {
                rule_id: "stub.rule".into(),
                title: "t".into(),
                description: "d".into(),
                severity: Severity::High,
                file: RelPath::parse(file.meta.path.as_str()).unwrap(),
                lines: LineRange::line(n).unwrap(),
                evidence: l.to_owned(),
                fingerprint: FingerprintSource::Snippet(l),
                tags: vec![],
                engines: vec![EngineName::Secrets],
                resolution: None,
                details,
            })
            .unwrap();
            sink.finding(RawFinding::from(f));
        }
        Ok(())
    }
    fn finish(&self, _: &ScanContext, _: &mut dyn Sink) -> Result<EngineOutcome, EngineError> {
        Ok(EngineOutcome::ran())
    }
}

/// The built-in pack, loaded once: loading it is the slowest part of a run.
fn pack() -> Arc<RulePack> {
    static PACK: OnceLock<Arc<RulePack>> = OnceLock::new();
    Arc::clone(PACK.get_or_init(|| Arc::new(RulePack::builtin().unwrap())))
}

fn request(dir: &Path, cache: Option<Arc<Cache>>) -> ScanRequest {
    let mut settings = Settings::defaults(None);
    settings.engines = [EngineName::Secrets].into_iter().collect();
    ScanRequest {
        target: dir.to_path_buf(),
        settings,
        threads: None,
        fail_on: None,
        rules: pack(),
        ignore_file: None,
        cache,
        tool_version: "0.0.0-test".into(),
        today: IgnoreDate::new(2025, 1, 1).unwrap(),
    }
}

fn orchestrator() -> (Orchestrator, Arc<AtomicUsize>) {
    let scans = Arc::new(AtomicUsize::new(0));
    let stub = Stub {
        scans: Arc::clone(&scans),
    };
    (Orchestrator::new(vec![Arc::new(stub)]), scans)
}

fn files(out: &ScanOutcome) -> Vec<String> {
    let mut v: Vec<String> = out
        .report
        .findings
        .iter()
        .map(|f| f.file().as_str().to_owned())
        .collect();
    v.dedup();
    v
}

/// A cache in its own directory, kept outside the scanned tree.
fn cache() -> (Dir, Arc<Cache>) {
    let dir = Dir::new();
    let c = Arc::new(Cache::open(CacheOptions::new(&dir.0)));
    (dir, c)
}

fn repo() -> Dir {
    let d = Dir::new();
    d.git(&["init", "-q", "-b", "main"]);
    d.write("a.txt", "TOKEN a\n");
    d.write("b.txt", "TOKEN b\n");
    d.write("c.txt", "clean\n");
    d.git(&["add", "-A"]);
    d.git(&["commit", "-q", "-m", "base"]);
    d
}

#[test]
fn diff_scans_only_changed_files() {
    let d = repo();
    d.write("b.txt", "TOKEN b2\n");
    d.write("new.txt", "TOKEN new\n");
    let (o, scans) = orchestrator();
    let out = o
        .git_selection(GitMode::Diff("HEAD".into()))
        .run(request(&d.0, None))
        .unwrap();
    assert_eq!(files(&out), ["b.txt", "new.txt"]);
    assert_eq!(scans.load(Ordering::SeqCst), 2);
}

#[test]
fn staged_scans_the_index_content() {
    let d = repo();
    d.write("a.txt", "clean now\n");
    d.write("c.txt", "TOKEN staged\n");
    d.git(&["add", "c.txt"]);
    d.write("c.txt", "clean in the working tree\n");
    let (o, scans) = orchestrator();
    let out = o
        .git_selection(GitMode::Staged)
        .run(request(&d.0, None))
        .unwrap();
    assert_eq!(files(&out), ["c.txt"]);
    assert_eq!(scans.load(Ordering::SeqCst), 1);
}

#[test]
fn git_errors_run_no_engine_and_exit_2() {
    let plain = Dir::new();
    plain.write("a.txt", "TOKEN\n");
    let d = repo();
    for (dir, mode) in [
        (&plain, GitMode::Staged),
        (&plain, GitMode::Diff("HEAD".into())),
        (&d, GitMode::Diff("nope".into())),
        (&d, GitMode::Diff("--output=x".into())),
    ] {
        let (o, scans) = orchestrator();
        let err = o
            .git_selection(mode)
            .run(request(&dir.0, None))
            .unwrap_err();
        assert!(matches!(err, ScanError::Git(_)), "{err}");
        assert_eq!(err.exit_code(), ExitCode::Usage);
        assert_eq!(scans.load(Ordering::SeqCst), 0);
    }
    let (o, _) = orchestrator();
    let err = o
        .git_selection(GitMode::Diff("nope".into()))
        .run(request(&d.0, None))
        .unwrap_err();
    assert!(matches!(err, ScanError::Git(GitError::UnknownRef(ref r)) if r == "nope"));
    assert!(err.to_string().contains("nope"));
}

#[test]
fn incremental_rescans_only_changed_files_and_matches_a_full_scan() {
    let d = repo();
    let (_cd, c) = cache();
    let run = |scans_expected: usize| {
        let (o, scans) = orchestrator();
        let out = o.incremental().run(request(&d.0, Some(c.clone()))).unwrap();
        assert_eq!(scans.load(Ordering::SeqCst), scans_expected);
        out
    };
    let first = run(3);
    let i = first.incremental.unwrap();
    assert!(i.first_run);
    let second = run(0);
    let i = second.incremental.unwrap();
    assert_eq!((i.rescanned, i.reused, i.first_run), (0, 3, false));
    assert_eq!(first.report.findings, second.report.findings);

    d.write("a.txt", "clean\n");
    d.write("d.txt", "TOKEN d\n");
    std::fs::remove_file(d.0.join("b.txt")).unwrap();
    let third = run(2);
    let i = third.incremental.unwrap();
    assert_eq!((i.rescanned, i.reused), (2, 1));
    let (o, _) = orchestrator();
    let full = o.run(request(&d.0, None)).unwrap();
    assert_eq!(third.report.findings, full.report.findings);
}

#[test]
fn incremental_needs_the_cache() {
    let d = Dir::new();
    d.write("a.txt", "TOKEN\n");
    let (o, scans) = orchestrator();
    let err = o.incremental().run(request(&d.0, None)).unwrap_err();
    assert!(matches!(err, ScanError::IncrementalNeedsCache));
    assert_eq!(err.exit_code(), ExitCode::Usage);
    assert_eq!(scans.load(Ordering::SeqCst), 0);
    let off = Arc::new(Cache::disabled());
    let (o, _) = orchestrator();
    assert!(o.incremental().run(request(&d.0, Some(off))).is_err());
}

#[test]
fn incremental_with_diff_keeps_the_record_of_unselected_files() {
    let d = repo();
    let (_cd, c) = cache();
    let (o, _) = orchestrator();
    o.incremental().run(request(&d.0, Some(c.clone()))).unwrap();
    d.write("a.txt", "TOKEN a changed\n");
    let (o, scans) = orchestrator();
    let out = o
        .incremental()
        .git_selection(GitMode::Diff("HEAD".into()))
        .run(request(&d.0, Some(c.clone())))
        .unwrap();
    assert_eq!(scans.load(Ordering::SeqCst), 1);
    assert_eq!(files(&out), ["a.txt"]);
    // b.txt and c.txt were not selected; a following full run still reuses them.
    let (o, scans) = orchestrator();
    let out = o.incremental().run(request(&d.0, Some(c))).unwrap();
    assert_eq!(scans.load(Ordering::SeqCst), 0);
    assert_eq!(out.incremental.unwrap().reused, 3);
}

proptest! {
    #![proptest_config(ProptestConfig::with_cases(8))]

    /// Feature: bellu-scan, Property 64: Incremental equivalence.
    /// After any sequence of edits, an incremental scan reports the Findings
    /// of a full scan without cache, and every walked file is either
    /// rescanned or reused.
    /// **Validates: Requirements 7.16, 7.17**
    #[test]
    fn incremental_equals_full_scan(
        rounds in proptest::collection::vec(
            proptest::collection::btree_map(0usize..5, proptest::option::of(any::<bool>()), 0..4),
            1..4,
        ),
    ) {
        let d = Dir::new();
        let (_cd, c) = cache();
        let mut state: BTreeMap<usize, bool> = BTreeMap::new();
        let mut written: BTreeMap<usize, String> = BTreeMap::new();
        for (r, edits) in rounds.iter().enumerate() {
            for (&f, edit) in edits {
                match edit {
                    None => {
                        state.remove(&f);
                        written.remove(&f);
                        let _ = std::fs::remove_file(d.0.join(format!("f{f}.txt")));
                    }
                    Some(secret) => {
                        let text = format!("{}round {r}\n", if *secret { "TOKEN " } else { "" });
                        d.write(&format!("f{f}.txt"), &text);
                        state.insert(f, *secret);
                        written.insert(f, text);
                    }
                }
            }
            let (o, _) = orchestrator();
            let inc = o.incremental().run(request(&d.0, Some(c.clone()))).unwrap();
            let (o, _) = orchestrator();
            let full = o.run(request(&d.0, None)).unwrap();
            prop_assert_eq!(&inc.report.findings, &full.report.findings);
            let stats = inc.incremental.unwrap();
            prop_assert_eq!(stats.rescanned + stats.reused, state.len());
        }
    }
}
