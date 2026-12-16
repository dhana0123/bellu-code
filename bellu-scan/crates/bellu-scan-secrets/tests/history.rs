//! `--git-history` tests on real git repositories in temporary directories
//! (task 21.7; Requirements 8.11, 9.5 to 9.7; Property 62).
use std::collections::BTreeSet;
use std::fs;
use std::path::{Path, PathBuf};
use std::process::Command;
use std::sync::Arc;
use std::sync::atomic::{AtomicUsize, Ordering};

use bellu_scan_config::Settings;
use bellu_scan_core::{ArtifactStore, BufferSink, Engine, NetPolicy, ScanContext};
use bellu_scan_finding::Details;
use bellu_scan_rules::{LoadOptions, RulePack};
use bellu_scan_secrets::{SecretsEngine, WARN_HISTORY_INCOMPLETE};
use proptest::prelude::*;

static N: AtomicUsize = AtomicUsize::new(0);

/// A directory removed on drop.
struct Dir(PathBuf);

impl Dir {
    fn new(label: &str) -> Dir {
        let d = std::env::temp_dir().join(format!(
            "bellu-scan-history-{label}-{}-{}",
            std::process::id(),
            N.fetch_add(1, Ordering::Relaxed)
        ));
        fs::create_dir_all(&d).unwrap();
        Dir(d)
    }
}

impl Drop for Dir {
    fn drop(&mut self) {
        let _ = fs::remove_dir_all(&self.0);
    }
}

fn git(dir: &Path, args: &[&str]) -> String {
    let out = Command::new("git")
        .current_dir(dir)
        .env("GIT_CONFIG_GLOBAL", "/dev/null")
        .env("GIT_CONFIG_NOSYSTEM", "1")
        .env("GIT_AUTHOR_NAME", "Ann Author")
        .env("GIT_AUTHOR_EMAIL", "ann@example.com")
        .env("GIT_COMMITTER_NAME", "Cy Committer")
        .env("GIT_COMMITTER_EMAIL", "cy@example.com")
        .env("GIT_COMMITTER_DATE", "2024-03-04T05:06:07+00:00")
        .env("GIT_AUTHOR_DATE", "2020-01-01T00:00:00+00:00")
        .args([
            "-c",
            "commit.gpgsign=false",
            "-c",
            "init.defaultBranch=main",
        ])
        .args(args)
        .output()
        .expect("git runs");
    assert!(
        out.status.success(),
        "git {args:?}: {}",
        String::from_utf8_lossy(&out.stderr)
    );
    String::from_utf8_lossy(&out.stdout).trim().to_owned()
}

fn init(label: &str) -> Dir {
    let d = Dir::new(label);
    git(&d.0, &["init", "-q"]);
    d
}

/// Writes `text` to `rel` and commits it; returns the commit ID.
fn commit_file(dir: &Path, rel: &str, text: &str) -> String {
    let p = dir.join(rel);
    fs::create_dir_all(p.parent().unwrap()).unwrap();
    fs::write(&p, text).unwrap();
    git(dir, &["add", "-A"]);
    git(dir, &["commit", "-q", "-m", "c"]);
    git(dir, &["rev-parse", "HEAD"])
}

fn rule_text(extra: &str) -> String {
    format!(
        "id: secrets.t.tok\ntitle: Test token\nseverity: high\nauthor: t\nsource: bellu-code-team\n\
         keywords: [tk_]\nregex: '(tk_[A-Za-z0-9]{{8,16}})'\nsecret_group: 1\n{extra}\
         examples:\n  positive: ['tk_abcdefghijkl']\n  negative: ['nothing']\n"
    )
}

fn context(target: &Path, rule_extra: &str) -> (Dir, ScanContext) {
    let rules = Dir::new("rules");
    fs::write(rules.0.join("t.yml"), rule_text(rule_extra)).unwrap();
    let pack = RulePack::load(&LoadOptions {
        skip_builtin: true,
        user_dir: Some(rules.0.clone()),
        ..LoadOptions::default()
    })
    .unwrap_or_else(|e| panic!("{e}"));
    let selected: BTreeSet<String> = pack.rules().iter().map(|r| r.meta.id.clone()).collect();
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
        target_root: target.to_path_buf(),
    };
    (rules, ctx)
}

/// What a history scan reports: (commit, file, line) for each Finding.
fn history(target: &Path, rule_extra: &str) -> (Vec<(String, String, u32)>, BufferSink) {
    let (_rules, ctx) = context(target, rule_extra);
    let engine = SecretsEngine::new().with_git_history(true);
    engine.prepare(&ctx).unwrap_or_else(|e| panic!("{e}"));
    let mut sink = BufferSink::default();
    engine.finish(&ctx, &mut sink).unwrap();
    let mut got: Vec<_> = sink
        .findings
        .iter()
        .map(|f| {
            let Details::Secret(d) = f.finding.details() else {
                panic!("not a secret");
            };
            (
                d.commit.clone().expect("commit is set"),
                f.finding.file().as_str().to_owned(),
                f.finding.start_line(),
            )
        })
        .collect();
    got.sort();
    (got, sink)
}

#[test]
fn removed_secret_is_found_once_at_the_adding_commit() {
    let repo = init("removed");
    commit_file(&repo.0, "readme.md", "hello\n");
    let add = commit_file(&repo.0, "app.env", "a=1\nb=2\nkey = tk_a1b2c3d4e5f6\n");
    commit_file(&repo.0, "app.env", "a=1\nb=2\n");
    commit_file(&repo.0, "other.txt", "unrelated\n");
    let (got, sink) = history(&repo.0, "");
    assert_eq!(got, vec![(add, "app.env".to_owned(), 3)]);
    let Details::Secret(d) = sink.findings[0].finding.details() else {
        panic!()
    };
    assert_eq!(d.author.as_deref(), Some("Ann Author"));
    assert_eq!(d.date.as_deref(), Some("2024-03-04T05:06:07Z"));
    assert_eq!(d.redacted, "tk_a****");
}

#[test]
fn kept_secret_is_reported_once_not_once_per_commit() {
    let repo = init("kept");
    let add = commit_file(&repo.0, "a.env", "key = tk_a1b2c3d4e5f6\n");
    commit_file(&repo.0, "b.txt", "x\n");
    commit_file(&repo.0, "a.env", "key = tk_a1b2c3d4e5f6\nmore = 1\n");
    let (got, _) = history(&repo.0, "");
    assert_eq!(got, vec![(add, "a.env".to_owned(), 1)]);
}

#[test]
fn rename_does_not_report_the_secret_again() {
    let repo = init("rename");
    let add = commit_file(&repo.0, "old.env", "key = tk_a1b2c3d4e5f6\nline2\n");
    git(&repo.0, &["mv", "old.env", "new.env"]);
    git(&repo.0, &["commit", "-q", "-m", "mv"]);
    let (got, _) = history(&repo.0, "");
    assert_eq!(got, vec![(add, "old.env".to_owned(), 1)]);
}

#[test]
fn commit_allowlist_drops_findings_of_listed_commits() {
    let repo = init("allow");
    let first = commit_file(&repo.0, "a.env", "key = tk_a1b2c3d4e5f6\n");
    let second = commit_file(&repo.0, "b.env", "key = tk_z9y8x7w6v5u4\n");
    // A full ID and an abbreviated ID both work.
    let extra = format!("allowlist:\n  commits: ['{}']\n", &first[..10]);
    let (got, _) = history(&repo.0, &extra);
    assert_eq!(got, vec![(second.clone(), "b.env".to_owned(), 1)]);
    let extra = format!("allowlist:\n  commits: ['{first}', '{second}']\n");
    assert!(history(&repo.0, &extra).0.is_empty());
}

#[test]
fn only_the_target_directory_is_scanned_with_target_relative_paths() {
    let repo = init("sub");
    commit_file(&repo.0, "top.env", "key = tk_a1b2c3d4e5f6\n");
    let inside = commit_file(&repo.0, "svc/conf/app.env", "x\nkey = tk_z9y8x7w6v5u4\n");
    let (got, _) = history(&repo.0.join("svc"), "");
    assert_eq!(got, vec![(inside, "conf/app.env".to_owned(), 2)]);
}

#[test]
fn shallow_clone_adds_history_incomplete() {
    let repo = init("deep");
    commit_file(&repo.0, "a.env", "key = tk_a1b2c3d4e5f6\n");
    let tip = commit_file(&repo.0, "b.env", "key = tk_z9y8x7w6v5u4\n");
    let clones = Dir::new("shallow");
    let url = format!("file://{}", repo.0.display());
    let dest = clones.0.join("c");
    git(
        &clones.0,
        &["clone", "-q", "--depth", "1", &url, dest.to_str().unwrap()],
    );
    let (got, sink) = history(&dest, "");
    // The shallow tip holds both files as added lines.
    assert_eq!(got.len(), 2, "{got:?}");
    assert!(got.iter().all(|(c, _, _)| *c == tip));
    let codes: Vec<&str> = sink.warnings.iter().map(|w| w.code.as_str()).collect();
    assert_eq!(codes, vec![WARN_HISTORY_INCOMPLETE]);
    // A full repository has no such warning.
    let (_, sink) = history(&repo.0, "");
    assert!(sink.warnings.is_empty());
}

#[test]
fn directory_outside_a_repository_fails_prepare() {
    let d = Dir::new("norepo");
    let (_rules, ctx) = context(&d.0, "");
    let err = SecretsEngine::new()
        .with_git_history(true)
        .prepare(&ctx)
        .unwrap_err();
    assert!(err.message.contains("git repository"), "{}", err.message);
    // Without the flag the same directory prepares fine.
    SecretsEngine::new().prepare(&ctx).unwrap();
}

#[test]
fn repository_without_commits_reports_nothing() {
    let repo = init("empty");
    let (got, sink) = history(&repo.0, "");
    assert!(got.is_empty() && sink.warnings.is_empty());
}

#[test]
fn repository_settings_cannot_run_programs() {
    let repo = init("inject");
    let marker = repo.0.join("PWNED");
    let script = repo.0.join("evil.sh");
    fs::write(
        &script,
        format!("#!/bin/sh\ntouch '{}'\ncat \"$@\"\n", marker.display()),
    )
    .unwrap();
    #[cfg(unix)]
    {
        use std::os::unix::fs::PermissionsExt;
        fs::set_permissions(&script, fs::Permissions::from_mode(0o755)).unwrap();
    }
    let s = script.display().to_string();
    for (k, v) in [
        ("diff.external", s.as_str()),
        ("diff.evil.textconv", s.as_str()),
        ("gpg.program", s.as_str()),
        ("log.showSignature", "true"),
        ("core.pager", s.as_str()),
        ("core.fsmonitor", s.as_str()),
        ("core.hooksPath", repo.0.to_str().unwrap()),
    ] {
        git(&repo.0, &["config", k, v]);
    }
    fs::write(repo.0.join(".gitattributes"), "*.env diff=evil\n").unwrap();
    let add = commit_file(&repo.0, "a.env", "key = tk_a1b2c3d4e5f6\n");
    let _ = fs::remove_file(&marker);
    let (got, _) = history(&repo.0, "");
    assert_eq!(got, vec![(add, "a.env".to_owned(), 1)]);
    assert!(!marker.exists(), "a repository setting ran a program");
}

/// An action of the property test: add a secret to file `f`, or remove the
/// last secret that was added to it.
#[derive(Debug, Clone, Copy)]
enum Op {
    Add(usize),
    Remove(usize),
}

fn arb_ops() -> impl Strategy<Value = Vec<Op>> {
    proptest::collection::vec(
        prop_oneof![
            (0usize..3).prop_map(Op::Add),
            (0usize..3).prop_map(Op::Remove)
        ],
        1..7,
    )
}

proptest! {
    #![proptest_config(ProptestConfig::with_cases(6))]

    // Feature: bellu-scan, Property 62: For any sequence of commits that add
    // and remove secrets, `--git-history` reports exactly one Finding for each
    // added secret, at the commit that added it and at its line, whether or not
    // a later commit removed it.
    //
    // **Validates: Requirements 9.5**
    #[test]
    fn every_added_secret_is_found_once_at_its_adding_commit(ops in arb_ops()) {
        let repo = init("prop");
        let names = ["a.env", "b.env", "c/d.env"];
        let mut lines: [Vec<String>; 3] = Default::default();
        let mut expected = Vec::new();
        for (i, op) in ops.iter().enumerate() {
            let (f, add) = match *op {
                Op::Remove(f) if !lines[f].is_empty() => (f, false),
                Op::Add(f) | Op::Remove(f) => (f, true),
            };
            if add {
                lines[f].push(format!("k{i} = tk_{i:02}a1b2c3d4e5"));
            } else {
                lines[f].pop();
            }
            let mut text = lines[f].join("\n");
            if !text.is_empty() {
                text.push('\n');
            }
            let id = commit_file(&repo.0, names[f], &text);
            if add {
                expected.push((id, names[f].to_owned(), lines[f].len() as u32));
            }
        }
        expected.sort();
        let (got, _) = history(&repo.0, "");
        prop_assert_eq!(got, expected);
    }
}
