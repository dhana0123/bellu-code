//! `bellu-scan-bench`: run bellu-scan and any installed reference tools on the
//! hand-written fixtures in `bench/fixtures/<engine>/<project>/` and write
//! per-Engine parity reports (Requirements 39, 43.8).
//!
//! ```text
//! bellu-scan-bench [--root DIR] [--bellu-scan PATH] [--out DIR] [--engines LIST]
//!                  [--check] [--update-thresholds]
//! ```
//!
//! - default: run everything, write `report.md` and `report.json` to
//!   `bench/reports/`, exit 0 even when reference tools are missing (`not_run`).
//! - `--check`: run only bellu-scan, compare recall and precision with
//!   `bench/thresholds.json`, write nothing, exit 1 on a drop.
//! - `--update-thresholds`: record the current scores as the new thresholds.
//!
//! Reference tools are looked up in the folders of `BELLU_BENCH_REF_BIN`
//! (colon-separated) and then in `PATH`. They run as subprocesses only.
use bellu_scan_bench::{
    Key, Label, Score, Threshold, check_threshold, only_in, parse_expected, parse_gitleaks,
    parse_ours, parse_semgrep, parse_syft, parse_trivy_config, score,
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
}

fn parse_args() -> Result<Args, String> {
    let mut a = Args {
        root: None,
        bin: None,
        out: None,
        engines: None,
        check: false,
        update: false,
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
        report_file: Some("gitleaks.json"),
    },
    RefTool {
        name: "syft",
        engines: &["sbom"],
        args: &["scan", "dir:.", "-o", "json", "-q"],
        parse: parse_syft,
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

fn run_ours(bin: &Path, engine: &str, p: &Project) -> Result<Run, String> {
    let args = [
        "scan",
        ".",
        "--engines",
        engine,
        "--format",
        "json",
        "--offline",
        "--no-cache",
    ];
    let (text, seconds) = run_tool(bin, &args, &p.dir, None, &[0, 1])?;
    let keys = parse_ours(&text, engine)?
        .into_iter()
        .map(|k| k.in_project(&p.name))
        .collect();
    Ok(Run { keys, seconds })
}

fn run_ref(tool: &RefTool, prog: &Path, p: &Project, tmp: &Path) -> Result<Run, String> {
    let report = tool.report_file.map(|f| tmp.join(f));
    if let Some(r) = &report {
        let _ = fs::remove_file(r);
    }
    let (text, seconds) = run_tool(prog, tool.args, &p.dir, report.as_deref(), &[0])?;
    let keys = (tool.parse)(&text)?
        .into_iter()
        .map(|k| k.in_project(&p.name))
        .collect();
    Ok(Run { keys, seconds })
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
            let r = run_ours(&bin, engine, p).map_err(|e| format!("{engine}/{}: {e}", p.name))?;
            ours_keys.extend(r.keys);
            ours_secs += r.seconds;
        }
        let ours = score(&labels, &ours_keys);
        let mut refs = Vec::new();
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
                    match run_ref(tool, &prog, p, &tmp) {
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
        engine_reports.push(json!({
            "engine": engine, "status": "ran",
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
