//! The SBOM Engine inside the Orchestrator on a real temp directory.
use std::path::{Path, PathBuf};
use std::sync::Arc;
use std::sync::atomic::{AtomicU64, Ordering};

use bellu_scan_config::{IgnoreDate, Settings};
use bellu_scan_core::{Engine, EngineName, Orchestrator, ScanRequest};
use bellu_scan_finding::{Details, Severity};
use bellu_scan_rules::RulePack;
use bellu_scan_sbom::{SbomEngine, WARN_PARSE};

static N: AtomicU64 = AtomicU64::new(0);

struct Dir(PathBuf);

impl Dir {
    fn new() -> Self {
        let n = N.fetch_add(1, Ordering::Relaxed);
        let p = std::env::temp_dir().join(format!("bellu-sbom-{}-{n}", std::process::id()));
        let _ = std::fs::remove_dir_all(&p);
        std::fs::create_dir_all(&p).unwrap();
        Dir(p)
    }

    fn write(&self, rel: &str, data: &[u8]) {
        let p = self.0.join(rel);
        std::fs::create_dir_all(p.parent().unwrap()).unwrap();
        std::fs::write(p, data).unwrap();
    }
}

impl Drop for Dir {
    fn drop(&mut self) {
        let _ = std::fs::remove_dir_all(&self.0);
    }
}

fn fixture(rel: &str) -> Vec<u8> {
    std::fs::read(
        Path::new(env!("CARGO_MANIFEST_DIR"))
            .join("tests/fixtures")
            .join(rel),
    )
    .unwrap()
}

#[test]
fn packages_edges_and_warnings_reach_the_report() {
    let d = Dir::new();
    d.write(
        "web/package-lock.json",
        br#"{"lockfileVersion":3,"packages":{"":{"dependencies":{"a":"^1"}},
        "node_modules/a":{"version":"1.0.0","dependencies":{"b":"^1"}},
        "node_modules/b":{"version":"1.1.0"}}}"#,
    );
    d.write("py/requirements.txt", b"ok==1.0\nnot a requirement\n");
    d.write("empty/go.sum", b"");
    d.write("bin/tool", &fixture("go_buildinfo/app.bin"));
    d.write("notes.txt", b"nothing here");
    let mut settings = Settings::defaults(None);
    settings.engines = [EngineName::Sbom].into_iter().collect();
    let req = ScanRequest {
        target: d.0.clone(),
        settings,
        threads: None,
        fail_on: None,
        rules: Arc::new(RulePack::builtin().unwrap()),
        ignore_file: None,
        cache: None,
        tool_version: "0.0.0-test".into(),
        today: IgnoreDate::new(2025, 1, 1).unwrap(),
    };
    let out = Orchestrator::new(vec![Arc::new(SbomEngine) as Arc<dyn Engine>])
        .run(req)
        .unwrap();
    let r = &out.report;
    let mut got: Vec<(String, String, String)> = r
        .packages
        .iter()
        .map(|p| (p.source_file.to_string(), p.name.clone(), p.version.clone()))
        .collect();
    got.sort();
    let want = [
        ("bin/tool", "github.com/pkg/errors", "v0.9.1"),
        ("bin/tool", "golang.org/x/text", "v0.3.7"),
        ("py/requirements.txt", "ok", "1.0"),
        ("web/package-lock.json", "a", "1.0.0"),
        ("web/package-lock.json", "b", "1.1.0"),
    ]
    .map(|(a, b, c)| (a.to_owned(), b.to_owned(), c.to_owned()));
    assert_eq!(got, want);
    assert_eq!(r.dependencies.len(), 1);
    let parse_warnings: Vec<_> = r.warnings.iter().filter(|w| w.code == WARN_PARSE).collect();
    assert_eq!(parse_warnings.len(), 1, "{:?}", r.warnings);
    assert_eq!(
        parse_warnings[0].file.as_ref().unwrap().as_str(),
        "py/requirements.txt"
    );
}

/// Req 13: one `sbom.package` info Finding per (source file, purl).
#[test]
fn one_info_finding_per_file_and_purl() {
    let d = Dir::new();
    // `a` twice with the same version in one file, and `a` again in a second file.
    d.write("one/requirements.txt", b"a==1.0\na==1.0\nb==2.0\n");
    d.write("two/requirements.txt", b"a==1.0\n");
    let mut settings = Settings::defaults(None);
    settings.engines = [EngineName::Sbom].into_iter().collect();
    let req = ScanRequest {
        target: d.0.clone(),
        settings,
        threads: None,
        fail_on: None,
        rules: Arc::new(RulePack::builtin().unwrap()),
        ignore_file: None,
        cache: None,
        tool_version: "0.0.0-test".into(),
        today: IgnoreDate::new(2025, 1, 1).unwrap(),
    };
    let out = Orchestrator::new(vec![Arc::new(SbomEngine) as Arc<dyn Engine>])
        .run(req)
        .unwrap();
    let mut got: Vec<(String, String)> = out
        .report
        .findings
        .iter()
        .map(|f| {
            assert_eq!(f.rule_id(), "sbom.package");
            assert_eq!(f.severity(), Severity::Info);
            let Details::Sbom(s) = f.details() else {
                panic!("not an sbom finding");
            };
            assert_eq!(s.source_file, *f.file());
            (f.file().to_string(), s.purl.clone())
        })
        .collect();
    got.sort();
    let want = [
        ("one/requirements.txt", "pkg:pypi/a@1.0"),
        ("one/requirements.txt", "pkg:pypi/b@2.0"),
        ("two/requirements.txt", "pkg:pypi/a@1.0"),
    ]
    .map(|(a, b)| (a.to_owned(), b.to_owned()));
    assert_eq!(got, want);
    // The package list keeps one entry per file too; the CycloneDX writer merges by purl.
    assert_eq!(out.report.packages.len(), 3);
}
