//! `boundary-check [ROOT]`: fail when anything under ROOT (default: the
//! current folder) refers to a path outside ROOT. Prints one
//! `file:line: reason: "path"` line per violation and exits 1.

use std::path::PathBuf;
use std::process::ExitCode;

fn main() -> ExitCode {
    let mut args = std::env::args_os().skip(1);
    let root = PathBuf::from(args.next().unwrap_or_else(|| ".".into()));
    if args.next().is_some() {
        eprintln!("usage: boundary-check [ROOT]");
        return ExitCode::from(2);
    }
    let report = match bellu_scan_boundary_check::check(&root) {
        Ok(r) => r,
        Err(e) => {
            eprintln!("boundary-check: cannot scan {}: {e}", root.display());
            return ExitCode::from(2);
        }
    };
    for v in &report.violations {
        eprintln!("{v}");
    }
    let (m, r) = (report.manifests, report.rust_files);
    let shown = root.display();
    let summary = format!("{m} manifest(s) and {r} Rust file(s) under {shown}");
    if report.violations.is_empty() {
        println!("boundary-check: ok, scanned {summary}");
        ExitCode::SUCCESS
    } else {
        let count = report.violations.len();
        eprintln!("boundary-check: {count} reference(s) outside the root in {summary}");
        ExitCode::FAILURE
    }
}
