//! Test helpers: a temp directory removed on drop, and Finding builders.

use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicU64, Ordering};

use bellu_scan_finding::{
    CodeDetails, Details, Engine, Finding, FingerprintSource, LineRange, NewFinding, RelPath,
    SecretDetails, Severity,
};

static N: AtomicU64 = AtomicU64::new(0);

pub(crate) struct TempDir(PathBuf);

impl TempDir {
    pub(crate) fn new(tag: &str) -> Self {
        let n = N.fetch_add(1, Ordering::Relaxed);
        let p =
            std::env::temp_dir().join(format!("bellu-scan-cache-{tag}-{}-{n}", std::process::id()));
        let _ = std::fs::remove_dir_all(&p);
        std::fs::create_dir_all(&p).unwrap();
        TempDir(p)
    }
    pub(crate) fn path(&self) -> &Path {
        &self.0
    }
}

impl Drop for TempDir {
    fn drop(&mut self) {
        let _ = std::fs::remove_dir_all(&self.0);
    }
}

pub(crate) fn code_finding(file: &str, line: u32, snippet: &str) -> Finding {
    Finding::new(NewFinding {
        rule_id: "code.test".into(),
        title: "t".into(),
        description: "d".into(),
        severity: Severity::Medium,
        file: RelPath::parse(file).unwrap(),
        lines: LineRange::line(line).unwrap(),
        evidence: snippet.into(),
        fingerprint: FingerprintSource::Snippet(snippet),
        tags: vec!["CWE-327".into()],
        engines: vec![Engine::Code],
        resolution: None,
        details: Details::Code(CodeDetails {
            language: "python".into(),
            cwe: "CWE-327".into(),
            trace: vec![],
            context: None,
            fix: None,
        }),
    })
    .unwrap()
}

pub(crate) fn secret_finding(file: &str, value: &str) -> Finding {
    Finding::new(NewFinding {
        rule_id: "secrets.test".into(),
        title: "t".into(),
        description: "d".into(),
        severity: Severity::High,
        file: RelPath::parse(file).unwrap(),
        lines: LineRange::line(1).unwrap(),
        evidence: format!("KEY={value}"),
        fingerprint: FingerprintSource::Secret(value),
        tags: vec![],
        engines: vec![Engine::Secrets],
        resolution: None,
        details: Details::Secret(SecretDetails {
            redacted: String::new(),
            verification: None,
            ..Default::default()
        }),
    })
    .unwrap()
}
