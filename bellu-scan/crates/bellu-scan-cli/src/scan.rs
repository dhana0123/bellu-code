//! `bellu-scan [scan] <target>`: settings, rules, cache, Orchestrator,
//! output and exit code (Req 1, 6).
use std::io::Write;
use std::path::Path;
use std::sync::{Arc, Mutex, mpsc};

use bellu_scan_cache::{Cache, CacheOptions};
use bellu_scan_config::{
    CliOverrides, EnvOverrides, IgnoreDate, Settings, load_config_layers, load_ignore_file,
};
use bellu_scan_core::{
    Engine, ExitCode, GitMode, Orchestrator, ScanError, ScanOutcome, ScanRequest,
};
use bellu_scan_finding::Baseline;
use bellu_scan_output::{RenderOptions, color_enabled, render, write_file};
use bellu_scan_rules::{LoadOptions, RulePack};

use crate::Env;
use crate::cli::ScanArgs;

/// The Engines that exist in this build. An Engine that is not listed is
/// reported `skipped` by the Orchestrator.
fn engines(sbom: Arc<dyn Engine>, git_history: bool) -> Vec<Arc<dyn Engine>> {
    vec![
        Arc::new(bellu_scan_secrets::SecretsEngine::new().with_git_history(git_history)),
        sbom,
        Arc::new(bellu_scan_vuln::VulnEngine::new()),
        Arc::new(bellu_scan_sast::SastEngine::new()),
        Arc::new(bellu_scan_iac::IacEngine::new()),
        Arc::new(bellu_scan_crypto::CryptoEngine::new()),
        Arc::new(bellu_scan_ai::AiEngine::new()),
    ]
}

fn fail(err: &mut dyn Write, msg: impl std::fmt::Display, code: ExitCode) -> i32 {
    let _ = writeln!(err, "error: {msg}");
    code.code()
}

/// Runs one scan and returns the exit code.
pub fn run(
    args: &ScanArgs,
    env: &Env,
    out: &mut dyn Write,
    err: &mut dyn Write,
    tool_version: &str,
) -> i32 {
    // `--sbom` without a target reads no file of the file system (Req 12.10).
    let sbom_only = args.sbom.is_some() && args.target.is_none();
    let target = match args.target.clone() {
        Some(t) => t,
        None if args.sbom.is_some() => std::path::PathBuf::from("."),
        None => return fail(err, "missing <target> directory", ExitCode::Usage),
    };
    let sbom_engine: Arc<dyn Engine> = match &args.sbom {
        None => Arc::new(bellu_scan_sbom::SbomEngine),
        Some(path) => match load_sbom(path) {
            Ok(imported) => Arc::new(bellu_scan_sbom::SbomImportEngine::new(
                imported,
                args.sbom_merge,
            )),
            Err(e) => return fail(err, e, ExitCode::Usage),
        },
    };
    let baseline = match &args.baseline {
        Some(path) => match load_baseline(path) {
            Ok(b) => Some(b),
            Err(e) => return fail(err, e, ExitCode::Usage),
        },
        None => None,
    };
    let vex = match &args.vex {
        Some(path) => match bellu_scan_vuln::VexDocument::load(path) {
            Ok(d) => Some(Arc::new(d)),
            Err(e) => {
                return fail(
                    err,
                    format!("invalid VEX file {}: {e}", path.display()),
                    ExitCode::Usage,
                );
            }
        },
        None => None,
    };
    let env_overrides = match EnvOverrides::from_lookup(|k| env.var(k)) {
        Ok(e) => e,
        Err(e) => return fail(err, e, ExitCode::Usage),
    };
    let file = match load_config_layers(&target, env.home.as_deref()) {
        Ok(f) => f,
        Err(e) => return fail(err, e, ExitCode::Usage),
    };
    let flags = CliOverrides {
        engines: args.engines.clone().or_else(|| {
            sbom_only.then(|| {
                [
                    bellu_scan_finding::Engine::Sbom,
                    bellu_scan_finding::Engine::Vuln,
                ]
                .into_iter()
                .collect()
            })
        }),
        severity: args.severity,
        rules_enable: args.rules.clone(),
        rules_disable: args.exclude_rules.clone(),
        rules_dir: args.rules_dir.clone(),
        offline: args.offline.then_some(true),
        osv_fallback: args.no_osv_fallback.then_some(false),
    };
    let settings = Settings::resolve(
        Settings::defaults(env.home.as_deref()),
        &file,
        &env_overrides,
        &flags,
    );
    let ignore_file = match load_ignore_file(&target) {
        Ok(f) => f,
        Err(e) => return fail(err, e, ExitCode::Usage),
    };
    let mut pack = match RulePack::load(&LoadOptions {
        user_dir: settings.rules.dir.clone(),
        ..LoadOptions::default()
    }) {
        Ok(p) => p,
        Err(errors) => {
            for e in errors.iter() {
                let _ = writeln!(err, "error: {e}");
            }
            return ExitCode::Usage.code();
        }
    };
    // Checks that run in code, without a rule file, take part in --rules
    // and --exclude-rules.
    let checks = bellu_scan_crypto::builtin_checks()
        .into_iter()
        .chain(bellu_scan_ai::builtin_checks());
    if let Err(e) = pack.register_checks(checks) {
        return fail(err, e, ExitCode::Internal);
    }
    let cache = (!args.no_cache).then(|| {
        let mut opts = CacheOptions::new(settings.cache_dir.clone());
        opts.advisory_ttl = settings.vuln.cache_ttl;
        opts.advisory_max_bytes = settings.vuln.cache_max_mb.saturating_mul(1024 * 1024);
        Arc::new(Cache::open(opts))
    });
    let request = ScanRequest {
        target,
        settings,
        threads: args.threads,
        fail_on: args.fail_on,
        rules: Arc::new(pack),
        ignore_file,
        cache,
        tool_version: tool_version.to_owned(),
        today: IgnoreDate::today_utc(),
    };
    let mut orchestrator = Orchestrator::new(engines(sbom_engine, args.git_history));
    if sbom_only {
        orchestrator = orchestrator.no_walk();
    }
    if let Some(b) = baseline {
        orchestrator = orchestrator.baseline(b);
    }
    if args.write_baseline.is_some() {
        orchestrator = orchestrator.capture_baseline();
    }
    if let Some(v) = vex {
        orchestrator = orchestrator.vex(v);
    }
    if let Some(r) = &args.diff {
        orchestrator = orchestrator.git_selection(GitMode::Diff(r.clone()));
    } else if args.staged {
        orchestrator = orchestrator.git_selection(GitMode::Staged);
    }
    if args.incremental {
        orchestrator = orchestrator.incremental();
    }
    let result = if args.stream {
        run_streaming(orchestrator, request, out)
    } else {
        orchestrator.run(request)
    };
    let outcome = match result {
        Ok(o) => o,
        Err(e) => return fail(err, &e, e.exit_code()),
    };
    if let (Some(path), Some(b)) = (&args.write_baseline, &outcome.baseline)
        && let Err(e) = write_file(path, &b.to_json())
    {
        return fail(err, e, ExitCode::Usage);
    }
    if let Some(i) = &outcome.incremental {
        let _ = writeln!(
            err,
            "note: incremental scan: {} file(s) rescanned, {} reused{}",
            i.rescanned,
            i.reused,
            if i.first_run {
                " (no earlier scan of this target)"
            } else {
                ""
            }
        );
    }
    // With --stream, standard output carries only the finding lines.
    if args.stream && args.output.is_none() {
        for m in &outcome.internal_errors {
            let _ = writeln!(err, "error: {m}");
        }
        return outcome.exit.code();
    }
    let color = color_enabled(
        env.stdout_is_terminal && args.output.is_none(),
        env.no_color.as_deref(),
    );
    let text = match render(args.format, &outcome.report, &RenderOptions { color }) {
        Ok(t) => t,
        Err(e) => return fail(err, e, ExitCode::Internal),
    };
    match &args.output {
        Some(path) => {
            if let Err(e) = write_file(path, &text) {
                return fail(err, e, ExitCode::Usage);
            }
        }
        None => {
            if let Err(e) = out.write_all(text.as_bytes()).and_then(|()| out.flush()) {
                return fail(
                    err,
                    format!("cannot write to standard output: {e}"),
                    ExitCode::Internal,
                );
            }
        }
    }
    for m in &outcome.internal_errors {
        let _ = writeln!(err, "error: {m}");
    }
    outcome.exit.code()
}

/// Reads an SBOM document for `--sbom`; the error names the path (Req 12.11,
/// 12.12).
fn load_sbom(path: &Path) -> Result<bellu_scan_sbom::Imported, String> {
    let source = bellu_scan_sbom::source_label(path).map_err(|e| e.to_string())?;
    bellu_scan_sbom::import_file(path, &source).map_err(|e| e.to_string())
}
/// Reads and validates a Baseline_File; the error names the path (Req 6.8).
fn load_baseline(path: &Path) -> Result<Baseline, String> {
    let text = std::fs::read_to_string(path)
        .map_err(|e| format!("cannot read baseline file {}: {e}", path.display()))?;
    Baseline::parse(&text).map_err(|e| format!("invalid baseline file {}: {e}", path.display()))
}

/// Runs the scan on a worker thread and writes one JSON line per Finding to
/// `out` as the Engines produce them (Req 1.16). A failed write stops further
/// output but not the scan.
fn run_streaming(
    orchestrator: Orchestrator,
    request: ScanRequest,
    out: &mut dyn Write,
) -> Result<ScanOutcome, ScanError> {
    let (tx, rx) = mpsc::channel::<String>();
    let tx = Mutex::new(tx);
    let orchestrator = orchestrator.stream(Arc::new(move |f| {
        if let Ok(line) = serde_json::to_string(f) {
            let _ = tx.lock().unwrap_or_else(|p| p.into_inner()).send(line);
        }
    }));
    std::thread::scope(|scope| {
        let worker = scope.spawn(move || orchestrator.run(request));
        let mut open = true;
        // Ends when the Orchestrator, and with it the sender, is dropped.
        for line in rx {
            if open {
                open = writeln!(out, "{line}").and_then(|()| out.flush()).is_ok();
            }
        }
        worker
            .join()
            .unwrap_or_else(|p| std::panic::resume_unwind(p))
    })
}
