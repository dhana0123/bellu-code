//! `bellu-scan-bench`: run bellu-scan and any installed reference tools on the
//! hand-written fixtures in `bench/fixtures/<engine>/<project>/` and write
//! per-Engine parity reports (Requirements 39, 43.8).
//!
//! ```text
//! bellu-scan-bench [--root DIR] [--bellu-scan PATH] [--out DIR] [--engines LIST]
//!                  [--check] [--update-thresholds] [--repos DIR,DIR,...]
//! ```
//!
//! - default: run everything, write `report.md` and `report.json` to
//!   `bench/reports/`, exit 0 even when reference tools are missing (`not_run`).
//! - `--check`: run only bellu-scan, compare recall and precision with
//!   `bench/thresholds.json`, write nothing, exit 1 on a drop.
//! - `--update-thresholds`: record the current scores as the new thresholds.
//!
//! - `--repos` (or `BELLU_BENCH_REPOS`, colon-separated): real project folders
//!   for the SBOM name/version comparison (Requirement 39.7).
//!
//! The vuln corpus runs offline against `bench/advisories/` (Requirement
//! 39.2): the records fill bellu-scan's Advisory_Cache under a private `HOME`
//! and a local database for osv-scanner; grype needs its own database and is
//! `not_run` without one (`GRYPE_DB_CACHE_DIR`).
//!
//! Reference tools are looked up in the folders of `BELLU_BENCH_REF_BIN`
//! (colon-separated) and then in `PATH`. They run as subprocesses only.
use bellu_scan_bench::{
    Key, Label, Score, Threshold, agreement, check_threshold, normalize_pkg, only_in,
    parse_expected, parse_gitleaks, parse_grype, parse_osv_scanner, parse_ours, parse_semgrep,
    parse_syft, parse_trivy_config, parse_trivy_packages, prefill, score, single_tool,
};
use serde_json::{Value, json};
use std::collections::{BTreeMap, BTreeSet};
use std::fs;
use std::path::{Path, PathBuf};
use std::process::{Command, ExitCode};
use std::time::Instant;

const ENGINES: &[&str] = &["secrets", "sbom", "vuln", "iac", "code", "crypto", "ai"];
/// Tools named in the Study_Notes; availability is always reported.
const NAMED_TOOLS: &[&str] = &[
    "gitleaks",
    "trufflehog",
    "syft",
    "grype",
    "trivy",
    "osv-scanner",
    "semgrep",
    "checkov",
    "kics",
];
/// Percentage points a metric may fall below its threshold (Requirement 39.6).
const TOLERANCE_POINTS: f64 = 2.0;

struct Args {
    root: Option<PathBuf>,
    bin: Option<PathBuf>,
    out: Option<PathBuf>,
    engines: Option<Vec<String>>,
    check: bool,
    update: bool,
    repos: Vec<PathBuf>,
}

fn parse_args() -> Result<Args, String> {
    let mut a = Args {
        root: None,
        bin: None,
        out: None,
        engines: None,
        check: false,
        update: false,
        repos: std::env::var_os("BELLU_BENCH_REPOS")
            .map(|v| std::env::split_paths(&v).collect())
            .unwrap_or_default(),
    };
    let mut it = std::env::args().skip(1);
    while let Some(arg) = it.next() {
        let mut val = |name: &str| it.next().ok_or(format!("{name} needs a value"));
        match arg.as_str() {
            "--root" => a.root = Some(val("--root")?.into()),
            "--bellu-scan" => a.bin = Some(val("--bellu-scan")?.into()),
            "--out" => a.out = Some(val("--out")?.into()),
            "--engines" => {
                a.engines = Some(val("--engines")?.split(',').map(str::to_owned).collect())
            }
            "--repos" => a.repos = val("--repos")?.split(',').map(PathBuf::from).collect(),
            "--check" => a.check = true,
            "--update-thresholds" => a.update = true,
            other => return Err(format!("unknown argument `{other}`")),
        }
    }
    Ok(a)
}

fn find_root(explicit: Option<PathBuf>) -> Result<PathBuf, String> {
    if let Some(r) = explicit {
        return Ok(r);
    }
    let mut dir = std::env::current_dir().map_err(|e| e.to_string())?;
    loop {
        if dir.join("bench").join("fixtures").is_dir() {
            return Ok(dir);
        }
        if !dir.pop() {
            return Err("no bench/fixtures folder found; use --root".into());
        }
    }
}

fn find_in_dirs(name: &str, dirs: &[PathBuf]) -> Option<PathBuf> {
    dirs.iter()
        .map(|d| d.join(name))
        .find(|p| p.is_file() || p.is_symlink() && p.exists())
}

fn search_dirs() -> Vec<PathBuf> {
    let mut dirs = Vec::new();
    for var in ["BELLU_BENCH_REF_BIN", "PATH"] {
        if let Some(v) = std::env::var_os(var) {
            dirs.extend(std::env::split_paths(&v));
        }
    }
    dirs
}

fn find_bellu_scan(explicit: Option<PathBuf>) -> Option<PathBuf> {
    if let Some(p) = explicit.or_else(|| std::env::var_os("BELLU_SCAN_BIN").map(PathBuf::from)) {
        return Some(p);
    }
    let mut dirs = Vec::new();
    if let Some(d) = std::env::current_exe()
        .ok()
        .and_then(|e| e.parent().map(Path::to_path_buf))
    {
        dirs.push(d);
    }
    dirs.extend(search_dirs());
    find_in_dirs("bellu-scan", &dirs)
}

fn tool_version(path: &Path) -> String {
    Command::new(path)
        .arg("--version")
        .output()
        .ok()
        .map(|o| String::from_utf8_lossy(&[o.stdout, o.stderr].concat()).into_owned())
        .and_then(|s| {
            s.lines()
                .find(|l| !l.trim().is_empty())
                .map(|l| l.trim().to_owned())
        })
        .unwrap_or_else(|| "unknown".into())
}

/// How one reference tool is run on one project and parsed.
struct RefTool {
    name: &'static str,
    engines: &'static [&'static str],
    args: &'static [&'static str],
    parse: fn(&str) -> Result<BTreeSet<Key>, String>,
    /// Exit codes that mean "ran" (osv-scanner exits 1 when it finds something).
    ok_codes: &'static [i32],
    /// The tool writes its report to this file instead of stdout.
    report_file: Option<&'static str>,
}

fn trivy_keys(t: &str) -> Result<BTreeSet<Key>, String> {
    parse_trivy_config(t).map(|(k, _)| k)
}

const REF_TOOLS: &[RefTool] = &[
    RefTool {
        name: "gitleaks",
        engines: &["secrets"],
        args: &[
            "detect",
            "--no-git",
            "--source",
            ".",
            "--report-format",
            "json",
            "--report-path",
            "@REPORT@",
            "--no-banner",
            "--exit-code",
            "0",
        ],
        parse: parse_gitleaks,
        ok_codes: &[0],
        report_file: Some("gitleaks.json"),
    },
    RefTool {
        name: "syft",
        engines: &["sbom"],
        args: &["scan", "dir:.", "-o", "json", "-q"],
        parse: parse_syft,
        ok_codes: &[0],
        report_file: None,
    },
    RefTool {
        name: "trivy",
        engines: &["iac"],
        args: &[
            "config",
            "--format",
            "json",
            "--quiet",
            "--skip-check-update",
            ".",
        ],
        parse: trivy_keys,
        ok_codes: &[0],
        report_file: None,
    },
    RefTool {
        name: "grype",
        engines: &["vuln"],
        args: &["dir:.", "-o", "json"],
        parse: parse_grype,
        ok_codes: &[0],
        report_file: None,
    },
    RefTool {
        name: "osv-scanner",
        engines: &["vuln"],
        args: &[
            "scan",
            "source",
            "--offline",
            "--recursive",
            "--format",
            "json",
            ".",
        ],
        parse: parse_osv_scanner,
        ok_codes: &[0, 1],
        report_file: None,
    },
    RefTool {
        name: "semgrep",
        engines: &["code", "crypto"],
        args: &[
            "scan",
            "--json",
            "--quiet",
            "--metrics=off",
            "--config",
            "auto",
            ".",
        ],
        parse: parse_semgrep,
        ok_codes: &[0],
        report_file: None,
    },
];

struct Run {
    keys: BTreeSet<Key>,
    seconds: f64,
}

/// Run `prog` in `dir`; returns stdout (or the report file) and the seconds.
fn run_tool(
    prog: &Path,
    args: &[&str],
    dir: &Path,
    report: Option<&Path>,
    ok_codes: &[i32],
    envs: &[(String, String)],
) -> Result<(String, f64), String> {
    let args: Vec<String> = args
        .iter()
        .map(|a| match (*a, report) {
            ("@REPORT@", Some(r)) => r.display().to_string(),
            _ => (*a).to_owned(),
        })
        .collect();
    let start = Instant::now();
    let out = Command::new(prog)
        .args(&args)
        .current_dir(dir)
        .env("SYFT_CHECK_FOR_APP_UPDATE", "false")
        .env("GRYPE_CHECK_FOR_APP_UPDATE", "false")
        .env("GRYPE_DB_AUTO_UPDATE", "false")
        .envs(envs.iter().map(|(k, v)| (k, v)))
        .output()
        .map_err(|e| format!("cannot start: {e}"))?;
    let seconds = start.elapsed().as_secs_f64();
    let code = out.status.code().unwrap_or(-1);
    if !ok_codes.contains(&code) {
        let err = String::from_utf8_lossy(&out.stderr);
        let first = err
            .lines()
            .rev()
            .find(|l| !l.trim().is_empty())
            .unwrap_or("");
        return Err(format!("exit code {code}: {}", first.trim()));
    }
    let text = match report {
        Some(r) => fs::read_to_string(r).map_err(|e| format!("no report: {e}"))?,
        None => String::from_utf8_lossy(&out.stdout).into_owned(),
    };
    Ok((text, seconds))
}

/// One fixture project of an engine.
struct Project {
    name: String,
    dir: PathBuf,
    labels: Vec<Label>,
}

fn load_projects(root: &Path, engine: &str) -> Result<Vec<Project>, String> {
    let base = root.join("bench").join("fixtures").join(engine);
    let Ok(rd) = fs::read_dir(&base) else {
        return Ok(Vec::new());
    };
    let mut dirs: Vec<PathBuf> = rd.filter_map(|e| e.ok().map(|e| e.path())).collect();
    dirs.retain(|d| d.is_dir());
    dirs.sort();
    let mut out = Vec::new();
    for dir in dirs {
        let name = dir
            .file_name()
            .unwrap_or_default()
            .to_string_lossy()
            .into_owned();
        let exp = dir.join("expected.json");
        let text = fs::read_to_string(&exp).map_err(|e| format!("{}: {e}", exp.display()))?;
        let labels = parse_expected(&text, &name).map_err(|e| format!("{}: {e}", exp.display()))?;
        out.push(Project { name, dir, labels });
    }
    Ok(out)
}

/// Environment shared by the runs of one benchmark invocation.
struct Ctx {
    /// `HOME` of bellu-scan runs on the vuln corpus; its cache is pre-filled.
    home: PathBuf,
    /// `OSV_SCANNER_LOCAL_DB_CACHE_DIRECTORY` of osv-scanner runs.
    osv_db: PathBuf,
}

fn run_ours(bin: &Path, engine: &str, p: &Project, ctx: &Ctx) -> Result<Run, String> {
    let mut args = vec![
        "scan",
        ".",
        "--engines",
        engine,
        "--format",
        "json",
        "--offline",
    ];
    let mut envs = Vec::new();
    if engine == "vuln" {
        // Read the pre-filled Advisory_Cache; nothing else is cached.
        envs.push(("HOME".to_owned(), ctx.home.display().to_string()));
    } else {
        args.push("--no-cache");
    }
    let (text, seconds) = run_tool(bin, &args, &p.dir, None, &[0, 1], &envs)?;
    let keys = parse_ours(&text, engine)?
        .into_iter()
        .map(|k| k.in_project(&p.name))
        .collect();
    Ok(Run { keys, seconds })
}

fn run_ref(tool: &RefTool, prog: &Path, p: &Project, tmp: &Path, ctx: &Ctx) -> Result<Run, String> {
    let envs = match tool.name {
        "osv-scanner" => vec![(
            "OSV_SCANNER_LOCAL_DB_CACHE_DIRECTORY".to_owned(),
            ctx.osv_db.display().to_string(),
        )],
        _ => Vec::new(),
    };
    let report = tool.report_file.map(|f| tmp.join(f));
    if let Some(r) = &report {
        let _ = fs::remove_file(r);
    }
    let (text, seconds) = run_tool(
        prog,
        tool.args,
        &p.dir,
        report.as_deref(),
        tool.ok_codes,
        &envs,
    )?;
    let keys = (tool.parse)(&text)?
        .into_iter()
        .map(|k| k.in_project(&p.name))
        .collect();
    Ok(Run { keys, seconds })
}

/// A tool that lists the packages of a project folder.
struct SbomTool {
    name: &'static str,
    args: &'static [&'static str],
    parse: fn(&str) -> Result<BTreeSet<Key>, String>,
}

const SBOM_TOOLS: &[SbomTool] = &[
    SbomTool {
        name: "syft",
        args: &["scan", "dir:.", "-o", "json", "-q"],
        parse: parse_syft,
    },
    SbomTool {
        name: "trivy",
        args: &[
            "fs",
            "--format",
            "json",
            "--list-all-pkgs",
            "--scanners",
            "license",
            "--skip-db-update",
            "--quiet",
            ".",
        ],
        parse: parse_trivy_packages,
    },
];

/// Longest list of differing packages kept per repository and tool.
const MAX_LISTED: usize = 25;

/// Package name and version agreement with the reference tools on real
/// projects (Requirement 39.7): the share of pairs both tools report, out of
/// the pairs either reports, exactly and after spelling normalization.
fn sbom_comparison(bin: &Path, dirs: &[PathBuf], repos: &[PathBuf]) -> Value {
    if repos.is_empty() {
        return json!({"status": "no_repos", "reason": "pass --repos or set BELLU_BENCH_REPOS"});
    }
    let tools: Vec<(&SbomTool, Option<PathBuf>)> = SBOM_TOOLS
        .iter()
        .map(|t| (t, find_in_dirs(t.name, dirs)))
        .collect();
    let mut per_tool: BTreeMap<&str, Vec<Value>> = BTreeMap::new();
    let mut failures: BTreeMap<&str, Vec<String>> = BTreeMap::new();
    let ours_args = [
        "scan",
        ".",
        "--engines",
        "sbom",
        "--format",
        "json",
        "--offline",
        "--no-cache",
    ];
    for repo in repos {
        let name = repo
            .file_name()
            .unwrap_or_default()
            .to_string_lossy()
            .into_owned();
        let ours = run_tool(bin, &ours_args, repo, None, &[0, 1], &[])
            .and_then(|(t, secs)| parse_ours(&t, "sbom").map(|k| (k, secs)));
        let (ours, ours_secs) = match ours {
            Ok(r) => r,
            Err(e) => {
                for (t, _) in &tools {
                    failures
                        .entry(t.name)
                        .or_default()
                        .push(format!("{name}: bellu-scan: {e}"));
                }
                continue;
            }
        };
        for (tool, prog) in &tools {
            let Some(prog) = prog else { continue };
            let theirs = run_tool(prog, tool.args, repo, None, &[0], &[])
                .and_then(|(t, secs)| (tool.parse)(&t).map(|k| (k, secs)));
            let (theirs, secs) = match theirs {
                Ok(r) => r,
                Err(e) => {
                    failures
                        .entry(tool.name)
                        .or_default()
                        .push(format!("{name}: {e}"));
                    continue;
                }
            };
            let exact = agreement(&ours, &theirs);
            let norm = agreement(
                &ours.iter().map(normalize_pkg).collect(),
                &theirs.iter().map(normalize_pkg).collect(),
            );
            per_tool.entry(tool.name).or_default().push(json!({
                "repo": name,
                "bellu_scan_packages": ours.len(),
                "reference_packages": theirs.len(),
                "common": exact.common,
                "agreement_percent": exact.percent,
                "agreement_percent_normalized": norm.percent,
                "bellu_scan_seconds": round3(ours_secs),
                "reference_seconds": round3(secs),
                "only_bellu_scan": exact.only_a.iter().take(MAX_LISTED).collect::<Vec<_>>(),
                "only_reference": exact.only_b.iter().take(MAX_LISTED).collect::<Vec<_>>(),
            }));
        }
    }
    let mut out = Vec::new();
    for (tool, prog) in &tools {
        if prog.is_none() {
            out.push(json!({"tool": tool.name, "status": "not_run", "reason": "not installed"}));
            continue;
        }
        let rows = per_tool.remove(tool.name).unwrap_or_default();
        let fails = failures.remove(tool.name).unwrap_or_default();
        if rows.is_empty() {
            out.push(json!({"tool": tool.name, "status": "not_run", "reason": fails.join("; ")}));
            continue;
        }
        let mean = |key: &str| {
            let sum: f64 = rows.iter().filter_map(|r| r[key].as_f64()).sum();
            round3(sum / rows.len() as f64)
        };
        out.push(json!({
            "tool": tool.name, "status": "ran",
            "repos_compared": rows.len(),
            "meets_minimum_10_repos": rows.len() >= 10,
            "mean_agreement_percent": mean("agreement_percent"),
            "mean_agreement_percent_normalized": mean("agreement_percent_normalized"),
            "repos": rows,
            "failures": fails,
        }));
    }
    json!({"status": "ran", "repos_requested": repos.len(), "tools": out})
}

fn show<'a>(it: impl IntoIterator<Item = &'a Label>) -> Vec<String> {
    it.into_iter().map(Label::describe).collect()
}

fn pct(x: f64) -> String {
    format!("{:.1}%", x * 100.0)
}

fn main() -> ExitCode {
    match real_main() {
        Ok(code) => code,
        Err(e) => {
            eprintln!("bellu-scan-bench: {e}");
            ExitCode::from(2)
        }
    }
}

fn real_main() -> Result<ExitCode, String> {
    let args = parse_args()?;
    let root = find_root(args.root.clone())?;
    let bin = find_bellu_scan(args.bin.clone())
        .ok_or("bellu-scan binary not found (build it, or use --bellu-scan / BELLU_SCAN_BIN)")?;
    let engines: Vec<&str> = match &args.engines {
        Some(l) => l.iter().map(String::as_str).collect(),
        None => ENGINES.to_vec(),
    };
    let ref_only = !args.check && !args.update;
    let dirs = search_dirs();
    let tmp = std::env::temp_dir().join(format!("bellu-scan-bench-{}", std::process::id()));
    fs::create_dir_all(&tmp).map_err(|e| e.to_string())?;
    let ctx = Ctx {
        home: tmp.join("home"),
        osv_db: tmp.join("osv-db"),
    };
    if engines.contains(&"vuln") {
        let entries = prefill::load_entries(&root.join("bench").join("advisories"))?;
        prefill::fill_cache(&ctx.home, &entries)?;
        prefill::write_osv_db(&ctx.osv_db, &entries)?;
    }

    let mut tools = BTreeMap::new();
    for name in NAMED_TOOLS {
        let v = match find_in_dirs(name, &dirs) {
            Some(p) if ref_only => json!({"status": "available", "version": tool_version(&p)}),
            Some(_) => json!({"status": "available"}),
            None => json!({"status": "not_available"}),
        };
        tools.insert((*name).to_owned(), v);
    }

    let mut engine_reports = Vec::new();
    let mut scores: BTreeMap<String, Score> = BTreeMap::new();
    for engine in engines {
        let projects = load_projects(&root, engine)?;
        if projects.is_empty() {
            engine_reports.push(json!({"engine": engine, "status": "no_corpus"}));
            continue;
        }
        let labels: Vec<Label> = projects.iter().flat_map(|p| p.labels.clone()).collect();
        let mut ours_keys = BTreeSet::new();
        let mut ours_secs = 0.0;
        for p in &projects {
            let r =
                run_ours(&bin, engine, p, &ctx).map_err(|e| format!("{engine}/{}: {e}", p.name))?;
            ours_keys.extend(r.keys);
            ours_secs += r.seconds;
        }
        let ours = score(&labels, &ours_keys);
        let mut refs = Vec::new();
        let mut by_tool: Vec<(String, BTreeSet<Key>)> = vec![("bellu-scan".into(), ours_keys)];
        if ref_only {
            for tool in REF_TOOLS.iter().filter(|t| t.engines.contains(&engine)) {
                let Some(prog) = find_in_dirs(tool.name, &dirs) else {
                    refs.push(
                        json!({"tool": tool.name, "status": "not_run", "reason": "not installed"}),
                    );
                    continue;
                };
                let (mut keys, mut secs, mut failure) = (BTreeSet::new(), 0.0, None);
                for p in &projects {
                    match run_ref(tool, &prog, p, &tmp, &ctx) {
                        Ok(r) => {
                            keys.extend(r.keys);
                            secs += r.seconds;
                        }
                        Err(e) => failure = Some(format!("{}: {e}", p.name)),
                    }
                }
                if let Some(reason) = failure {
                    refs.push(json!({"tool": tool.name, "status": "not_run", "reason": reason}));
                    continue;
                }
                let s = score(&labels, &keys);
                by_tool.push((tool.name.to_owned(), keys));
                refs.push(json!({
                    "tool": tool.name, "status": "ran", "seconds": round3(secs),
                    "score": s,
                    "found_only_by_ours": show(only_in(&labels, &ours, &s)),
                    "found_only_by_reference": show(only_in(&labels, &s, &ours)),
                    "reference_unlabelled": s.extra.iter().map(Key::to_string).collect::<Vec<_>>(),
                }));
            }
            if refs.is_empty() {
                refs.push(json!({"status": "no_reference_tool", "reason": "no named tool covers this engine"}));
            }
        }
        // Findings reported by one tool only, for manual review (Requirement 39.8).
        let single: Vec<Value> = if engine == "vuln" && by_tool.len() > 1 {
            single_tool(&by_tool)
                .into_iter()
                .map(|(t, k)| json!({"tool": t, "finding": k.to_string()}))
                .collect()
        } else {
            Vec::new()
        };
        engine_reports.push(json!({
            "engine": engine, "status": "ran",
            "single_tool_findings": single,
            "projects": projects.iter().map(|p| p.name.clone()).collect::<Vec<_>>(),
            "bellu_scan": {
                "seconds": round3(ours_secs), "score": ours,
                "missed": show(labels.iter().enumerate()
                    .filter(|(i, _)| !ours.matched_labels.contains(i)).map(|(_, l)| l)),
                "unlabelled": ours.extra.iter().map(Key::to_string).collect::<Vec<_>>(),
            },
            "references": refs,
        }));
        scores.insert(engine.to_owned(), ours);
    }
    let sbom = if ref_only {
        sbom_comparison(&bin, &dirs, &args.repos)
    } else {
        json!({"status": "skipped"})
    };
    let _ = fs::remove_dir_all(&tmp);

    let thr_path = root.join("bench").join("thresholds.json");
    if args.update {
        let map: BTreeMap<&String, Threshold> = scores
            .iter()
            .map(|(e, s)| {
                (
                    e,
                    Threshold {
                        min_recall: s.recall,
                        min_precision: s.precision,
                    },
                )
            })
            .collect();
        let doc = json!({"tolerance_points": TOLERANCE_POINTS, "engines": map});
        write(&thr_path, &doc)?;
        println!(
            "recorded thresholds for {} engines in {}",
            scores.len(),
            thr_path.display()
        );
        return Ok(ExitCode::SUCCESS);
    }
    if args.check {
        return check(&thr_path, &scores);
    }

    let report = json!({
        "schema": "bellu-scan-bench-1",
        "bellu_scan": tool_version(&bin),
        "tools": tools,
        "engines": engine_reports,
        "sbom_comparison": sbom,
    });
    let out = args
        .out
        .unwrap_or_else(|| root.join("bench").join("reports"));
    fs::create_dir_all(&out).map_err(|e| e.to_string())?;
    write(&out.join("report.json"), &report)?;
    fs::write(out.join("report.md"), markdown(&report)).map_err(|e| e.to_string())?;
    println!("wrote {}", out.join("report.md").display());
    Ok(ExitCode::SUCCESS)
}

fn check(path: &Path, scores: &BTreeMap<String, Score>) -> Result<ExitCode, String> {
    let text = fs::read_to_string(path).map_err(|e| format!("{}: {e}", path.display()))?;
    let doc: Value = serde_json::from_str(&text).map_err(|e| e.to_string())?;
    let tol = doc["tolerance_points"].as_f64().unwrap_or(TOLERANCE_POINTS);
    let mut failures = Vec::new();
    for (engine, s) in scores {
        match serde_json::from_value::<Threshold>(doc["engines"][engine].clone()) {
            Ok(t) => failures.extend(check_threshold(engine, s, &t, tol)),
            Err(_) => failures.push(format!("{engine}: no recorded threshold")),
        }
        println!(
            "{engine}: recall {} precision {}",
            pct(s.recall),
            pct(s.precision)
        );
    }
    for f in &failures {
        eprintln!("FAIL {f}");
    }
    Ok(if failures.is_empty() {
        ExitCode::SUCCESS
    } else {
        ExitCode::from(1)
    })
}

fn round3(x: f64) -> f64 {
    (x * 1000.0).round() / 1000.0
}

fn write(path: &Path, v: &Value) -> Result<(), String> {
    let mut s = serde_json::to_string_pretty(v).map_err(|e| e.to_string())?;
    s.push('\n');
    fs::write(path, s).map_err(|e| format!("{}: {e}", path.display()))
}

fn list(v: &Value) -> String {
    let items: Vec<&str> = v
        .as_array()
        .into_iter()
        .flatten()
        .filter_map(Value::as_str)
        .collect();
    if items.is_empty() {
        "none".into()
    } else {
        items.join("; ")
    }
}

fn sbom_markdown(c: &Value) -> String {
    let mut m = String::from("\n## SBOM comparison on real projects\n\n");
    if c["status"] != "ran" {
        m.push_str(&format!(
            "Not run: {}\n",
            c["reason"]
                .as_str()
                .unwrap_or(c["status"].as_str().unwrap_or("skipped"))
        ));
        return m;
    }
    m.push_str("Agreement is common name and version pairs out of all pairs either tool reports.\n\n| Tool | Status | Repos | Mean agreement | Mean agreement, normalized | At least 10 repos |\n|---|---|---|---|---|---|\n");
    for t in c["tools"].as_array().into_iter().flatten() {
        let n = |k: &str| {
            t[k].as_f64()
                .map(|x| format!("{x:.1}%"))
                .unwrap_or_default()
        };
        m.push_str(&format!(
            "| {} | {} | {} | {} | {} | {} |\n",
            t["tool"].as_str().unwrap_or(""),
            t["status"].as_str().unwrap_or(""),
            t["repos_compared"],
            n("mean_agreement_percent"),
            n("mean_agreement_percent_normalized"),
            t["meets_minimum_10_repos"]
        ));
    }
    for t in c["tools"]
        .as_array()
        .into_iter()
        .flatten()
        .filter(|t| t["status"] == "ran")
    {
        let tool = t["tool"].as_str().unwrap_or("");
        m.push_str(&format!("\n### Per repository vs {tool}\n\n| Repository | bellu-scan | {tool} | Common | Agreement | Normalized |\n|---|---|---|---|---|---|\n"));
        for r in t["repos"].as_array().into_iter().flatten() {
            m.push_str(&format!(
                "| {} | {} | {} | {} | {}% | {}% |\n",
                r["repo"].as_str().unwrap_or(""),
                r["bellu_scan_packages"],
                r["reference_packages"],
                r["common"],
                r["agreement_percent"],
                r["agreement_percent_normalized"]
            ));
        }
        for f in t["failures"]
            .as_array()
            .into_iter()
            .flatten()
            .filter_map(Value::as_str)
        {
            m.push_str(&format!("\n- failed: {f}\n"));
        }
    }
    m
}

fn markdown(r: &Value) -> String {
    let mut m = String::from("# bellu-scan benchmark report\n\n");
    m.push_str(&format!(
        "bellu-scan: `{}`\n\n## Reference tools\n\n| Tool | Status | Version |\n|---|---|---|\n",
        r["bellu_scan"].as_str().unwrap_or("")
    ));
    for (name, t) in r["tools"].as_object().into_iter().flatten() {
        m.push_str(&format!(
            "| {name} | {} | {} |\n",
            t["status"].as_str().unwrap_or(""),
            t["version"].as_str().unwrap_or("")
        ));
    }
    m.push_str("\n## Engines\n\n| Engine | Tool | Status | Recall | Precision | Seconds |\n|---|---|---|---|---|---|\n");
    for e in r["engines"].as_array().into_iter().flatten() {
        let name = e["engine"].as_str().unwrap_or("");
        if e["status"] != "ran" {
            m.push_str(&format!(
                "| {name} | bellu-scan | {} | | | |\n",
                e["status"].as_str().unwrap_or("")
            ));
            continue;
        }
        let row = |m: &mut String, tool: &str, status: &str, s: &Value, secs: &Value| {
            let f = |k: &str| s[k].as_f64().map(pct).unwrap_or_default();
            m.push_str(&format!(
                "| {name} | {tool} | {status} | {} | {} | {} |\n",
                f("recall"),
                f("precision"),
                secs.as_f64().map(|x| format!("{x:.3}")).unwrap_or_default()
            ));
        };
        row(
            &mut m,
            "bellu-scan",
            "ran",
            &e["bellu_scan"]["score"],
            &e["bellu_scan"]["seconds"],
        );
        for t in e["references"].as_array().into_iter().flatten() {
            let tool = t["tool"].as_str().unwrap_or("-");
            row(
                &mut m,
                tool,
                t["status"].as_str().unwrap_or(""),
                &t["score"],
                &t["seconds"],
            );
        }
    }
    m.push_str(&sbom_markdown(&r["sbom_comparison"]));
    m.push_str("\n## Differences\n");
    for e in r["engines"]
        .as_array()
        .into_iter()
        .flatten()
        .filter(|e| e["status"] == "ran")
    {
        m.push_str(&format!("\n### {}\n\n- bellu-scan missed: {}\n- bellu-scan unlabelled findings (false positives): {}\n", e["engine"].as_str().unwrap_or(""), list(&e["bellu_scan"]["missed"]), list(&e["bellu_scan"]["unlabelled"])));
        for t in e["references"]
            .as_array()
            .into_iter()
            .flatten()
            .filter(|t| t["status"] == "ran")
        {
            let tool = t["tool"].as_str().unwrap_or("");
            m.push_str(&format!("- vs {tool}: found only by bellu-scan: {}; found only by {tool}: {}; {tool} unlabelled: {}\n", list(&t["found_only_by_ours"]), list(&t["found_only_by_reference"]), list(&t["reference_unlabelled"])));
        }
        if let Some(list) = e["single_tool_findings"]
            .as_array()
            .filter(|l| !l.is_empty())
        {
            m.push_str("- found by one tool only (manual review):\n");
            for f in list {
                m.push_str(&format!(
                    "  - {}: {}\n",
                    f["tool"].as_str().unwrap_or(""),
                    f["finding"].as_str().unwrap_or("")
                ));
            }
        }
        for t in e["references"]
            .as_array()
            .into_iter()
            .flatten()
            .filter(|t| t["status"] == "not_run")
        {
            m.push_str(&format!(
                "- {}: not_run ({})\n",
                t["tool"].as_str().unwrap_or(""),
                t["reason"].as_str().unwrap_or("")
            ));
        }
    }
    m
}
