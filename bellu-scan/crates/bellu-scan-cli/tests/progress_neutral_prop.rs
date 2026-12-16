//! Property 13: Progress is output-neutral.
//!
//! Running `bellu-scan` with `--progress` (fd 3 open) yields the same stdout and
//! exit code as running it without `--progress`.
//!
//! **Validates: Requirements 5.7, 5.8**

use proptest::prelude::*;
use std::path::{Path, PathBuf};
use std::process::Command;
use std::sync::atomic::{AtomicU64, Ordering};

static COUNTER: AtomicU64 = AtomicU64::new(0);

fn scratch() -> PathBuf {
    let n = COUNTER.fetch_add(1, Ordering::SeqCst);
    let dir =
        std::env::temp_dir().join(format!("bellu-progress-neutral-{}-{n}", std::process::id()));
    let _ = std::fs::remove_dir_all(&dir);
    std::fs::create_dir_all(&dir).unwrap();
    dir
}

#[derive(Debug, Clone)]
struct Fixture {
    with_secret: bool,
    with_lockfile: bool,
    clean: Vec<(String, String)>,
}

fn fixture() -> impl Strategy<Value = Fixture> {
    (
        any::<bool>(),
        any::<bool>(),
        prop::collection::vec(("[a-z]{1,8}", "[a-z ]{0,40}"), 0..4),
    )
        .prop_map(|(with_secret, with_lockfile, clean)| Fixture {
            with_secret,
            with_lockfile,
            clean,
        })
}

fn write_fixture(root: &Path, f: &Fixture) {
    if f.with_secret {
        std::fs::write(
            root.join("config.env"),
            "AWS_ACCESS_KEY_ID=AKIAIOSFODNN7EXAMPLE\nAWS_SECRET_ACCESS_KEY=wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY\n",
        )
        .unwrap();
    }
    if f.with_lockfile {
        std::fs::write(
            root.join("package-lock.json"),
            r#"{"name":"x","version":"1.0.0","lockfileVersion":3,"packages":{"":{"name":"x","version":"1.0.0"},"node_modules/left-pad":{"version":"1.3.0"}}}"#,
        )
        .unwrap();
    }
    for (i, (name, body)) in f.clean.iter().enumerate() {
        std::fs::write(root.join(format!("{name}{i}.txt")), body).unwrap();
    }
}

/// Runs the binary through `sh` so fd 3 can be redirected without unsafe code.
fn run(target: &Path, progress_file: Option<&Path>) -> (Vec<u8>, Option<i32>) {
    let mut script = String::from("exec \"$0\" \"$@\"");
    let mut cmd = Command::new("sh");
    if let Some(p) = progress_file {
        script.push_str(" 3>\"$PROGRESS\"");
        cmd.env("PROGRESS", p);
    }
    cmd.arg("-c")
        .arg(script)
        .arg(env!("CARGO_BIN_EXE_bellu-scan"))
        .arg(target)
        .args([
            "--format",
            "json",
            "--no-cache",
            "--offline",
            "--threads",
            "1",
        ]);
    if progress_file.is_some() {
        cmd.arg("--progress");
    }
    let out = cmd.output().expect("spawn bellu-scan");
    (out.stdout, out.status.code())
}

proptest! {
    // Each case spawns the CLI twice, which is slow; keep the case count small.
    #![proptest_config(ProptestConfig { cases: 8, ..ProptestConfig::default() })]

    #[test]
    fn progress_is_output_neutral(f in fixture()) {
        let dir = scratch();
        let target = dir.join("target");
        std::fs::create_dir_all(&target).unwrap();
        write_fixture(&target, &f);
        let progress = dir.join("progress.ndjson");

        let (plain_out, plain_code) = run(&target, None);
        let (prog_out, prog_code) = run(&target, Some(&progress));

        prop_assert_eq!(plain_code, prog_code);
        prop_assert_eq!(
            String::from_utf8_lossy(&plain_out).into_owned(),
            String::from_utf8_lossy(&prog_out).into_owned()
        );
        prop_assert_ne!(plain_code, Some(2), "scan must not fail with a usage error");

        let text = std::fs::read_to_string(&progress).unwrap();
        prop_assert!(!text.trim().is_empty(), "progress file is empty");
        for line in text.lines() {
            let v: serde_json::Value = serde_json::from_str(line)
                .map_err(|e| TestCaseError::fail(format!("non-JSON progress line {line:?}: {e}")))?;
            prop_assert!(v.is_object());
        }
        let _ = std::fs::remove_dir_all(&dir);
    }
}
