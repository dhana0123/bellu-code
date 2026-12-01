//! `provenance-check names|copied|all [ROOT] [--reference DIR] [--min-run N]`.
//!
//! `names` fails on a reference tool name outside the allow-listed paths.
//! `copied` compares sources and rules with the reference corpus and fails on
//! a copied run; it is skipped with a notice when the corpus is absent.
//! Exit codes: 0 ok or skipped, 1 violations, 2 usage or I/O error.
use bellu_scan_provenance_check as pc;
use std::path::PathBuf;
use std::process::ExitCode;

const USAGE: &str =
    "usage: provenance-check names|copied|all [ROOT] [--reference DIR] [--min-run N]";

fn main() -> ExitCode {
    let mut args = std::env::args().skip(1);
    let Some(cmd) = args.next() else {
        eprintln!("{USAGE}");
        return ExitCode::from(2);
    };
    let mut root: Option<PathBuf> = None;
    let mut reference: Option<PathBuf> = None;
    let mut opts = pc::CopyOptions::default();
    while let Some(a) = args.next() {
        match a.as_str() {
            "--reference" => reference = args.next().map(PathBuf::from),
            "--min-run" => match args.next().and_then(|v| v.parse().ok()) {
                Some(n) if n > 0 => opts.min_line_run = n,
                _ => {
                    eprintln!("{USAGE}");
                    return ExitCode::from(2);
                }
            },
            _ if root.is_none() && !a.starts_with("--") => root = Some(PathBuf::from(a)),
            _ => {
                eprintln!("{USAGE}");
                return ExitCode::from(2);
            }
        }
    }
    if !matches!(cmd.as_str(), "names" | "copied" | "all") {
        eprintln!("{USAGE}");
        return ExitCode::from(2);
    }
    let root = root.unwrap_or_else(|| ".".into());
    let mut failed = false;
    if cmd != "copied" {
        match pc::check_names(&root) {
            Ok(r) => {
                for v in &r.violations {
                    eprintln!("{v}");
                }
                if r.violations.is_empty() {
                    println!("provenance-check names: ok, scanned {} file(s)", r.files);
                } else {
                    eprintln!(
                        "provenance-check names: {} forbidden name(s)",
                        r.violations.len()
                    );
                    failed = true;
                }
            }
            Err(e) => {
                eprintln!("provenance-check names: {e}");
                return ExitCode::from(2);
            }
        }
    }
    if cmd != "names" {
        let reference = reference.or_else(pc::default_reference);
        match reference.filter(|p| p.is_dir()) {
            None => println!(
                "provenance-check copied: SKIPPED, reference corpus not found (set --reference or BELLU_SCAN_REFERENCE)"
            ),
            Some(dir) => match pc::check_copied(&root, &dir, &opts) {
                Ok(r) => {
                    for v in &r.findings {
                        eprintln!("{v}");
                    }
                    if r.findings.is_empty() {
                        println!(
                            "provenance-check copied: ok, compared {} file(s) with {} reference file(s)",
                            r.files, r.reference_files
                        );
                    } else {
                        eprintln!(
                            "provenance-check copied: {} copied run(s)",
                            r.findings.len()
                        );
                        failed = true;
                    }
                }
                Err(e) => {
                    eprintln!("provenance-check copied: {e}");
                    return ExitCode::from(2);
                }
            },
        }
    }
    if failed {
        ExitCode::FAILURE
    } else {
        ExitCode::SUCCESS
    }
}
