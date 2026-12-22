//! `bellu-scan [scan] <target>`: settings, rules, cache, Orchestrator,
//! output and exit code (Req 1, 6).
use std::io::Write;
use std::path::Path;
use std::sync::{Arc, Mutex, mpsc};

use bellu_scan_cache::{Cache, CacheOptions};
use bellu_scan_config::{
    CliOverrides, EnvOverrides, IgnoreDate, Settings, load_config_layers, load_ignore_file,
};
use bellu_scan_core::image::{
    ImageError, ImageLimits, Unpacked, has_os_release, os_release_warning, unpack_image,
};
use bellu_scan_core::progress::ProgressSink;
use bellu_scan_core::{
    Engine, ExitCode, GitMode, MappedRule, Orchestrator, ScanError, ScanOutcome, ScanRequest,
    compliance_rows, render_compliance,
};
use bellu_scan_finding::Baseline;
use bellu_scan_output::{
    Format, OutputError, RenderOptions, color_enabled, render, template, write_file,
};
use bellu_scan_rules::{Framework, LoadOptions, RulePack, Selection};

use crate::Env;
use crate::cli::ScanArgs;

/// The Engines that exist in this build. An Engine that is not listed is
/// reported `skipped` by the Orchestrator.
fn engines(
    sbom: Arc<dyn Engine>,
    git_history: bool,
    verify_secrets: bool,
    reachability: bool,
) -> Vec<Arc<dyn Engine>> {
    let mut vuln = bellu_scan_vuln::VulnEngine::new();
    if reachability {
        vuln = vuln.with_reachability(bellu_scan_vuln::reach::DEFAULT_BUDGET);
    }
    vec![
        Arc::new(
            bellu_scan_secrets::SecretsEngine::new()
                .with_git_history(git_history)
                .with_verify_secrets(verify_secrets),
        ),
        sbom,
        Arc::new(bellu_scan_license::LicenseEngine),
        Arc::new(vuln),
        Arc::new(bellu_scan_sast::SastEngine::new()),
        Arc::new(bellu_scan_iac::IacEngine::new()),
        Arc::new(bellu_scan_crypto::CryptoEngine::new()),
        Arc::new(bellu_scan_ai::AiEngine::new()),
    ]
}

/// Opens file descriptor 3 for writing through `/dev/fd/3`, which fails when
/// the descriptor is not open. This avoids `unsafe` (`FromRawFd`); the
/// workspace denies `unsafe_code`.
fn open_progress_fd() -> std::io::Result<Box<dyn Write + Send>> {
    let f = std::fs::OpenOptions::new().write(true).open("/dev/fd/3")?;
    Ok(Box::new(f))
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
    // An unknown framework runs no Engine (Req 25.4).
    let compliance = match args.compliance.as_deref() {
        None => None,
        Some(v) => match Framework::parse_flag(v) {
            Some(f) => Some(f),
            None => {
                return fail(
                    err,
                    format!(
                        "invalid value `{v}` for --compliance; valid values: {}",
                        Framework::flag_values()
                    ),
                    ExitCode::Usage,
                );
            }
        },
    };
    // `--sbom` without a target reads no file of the file system (Req 12.10).
    let sbom_only = args.sbom.is_some() && args.target.is_none();
    let target = match args.target.clone() {
        Some(t) => t,
        None if args.sbom.is_some() || args.image.is_some() => std::path::PathBuf::from("."),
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
    // `--hash-files` edits the finished CycloneDX or SPDX JSON document.
    if args.hash_files {
        let supported = args.template.is_none()
            && matches!(
                args.format,
                bellu_scan_output::Format::Cyclonedx | bellu_scan_output::Format::SpdxJson
            );
        if !supported {
            return fail(
                err,
                "--hash-files needs --format cyclonedx or --format spdx-json",
                ExitCode::Usage,
            );
        }
        if sbom_only || args.stream {
            return fail(
                err,
                "--hash-files needs a target directory and does not work with --stream",
                ExitCode::Usage,
            );
        }
    }
    if args.apply_fixes && sbom_only {
        return fail(
            err,
            "--apply-fixes needs a target directory",
            ExitCode::Usage,
        );
    }
    if args.image.is_none() {
        for (set, flag) in [
            (args.image_source.is_some(), "--image-source"),
            (args.platform.is_some(), "--platform"),
            (!args.insecure_registry.is_empty(), "--insecure-registry"),
        ] {
            if set {
                return fail(err, format!("{flag} needs --image"), ExitCode::Usage);
            }
        }
    }
    // An image archive is unpacked into a private scratch directory that is
    // removed when `image` is dropped, on every return path (Req 27.1, 27.9).
    let mut image: Option<Unpacked> = None;
    let mut root_fs = false;
    if args.image.is_some() {
        // Fetched and unpacked below, once the settings (offline, proxy) are known.
        root_fs = true;
    } else if args.rootfs {
        if args.target.is_none() || !target.is_dir() {
            return fail(
                err,
                format!(
                    "--rootfs needs a directory target, `{}` is not one",
                    target.display()
                ),
                ExitCode::Usage,
            );
        }
        root_fs = true;
    } else if !sbom_only && target.is_file() {
        match unpack_image(&target, &ImageLimits::default()) {
            Ok(u) => {
                image = Some(u);
                root_fs = true;
            }
            // Any other file is scanned as a single file, as before.
            Err(ImageError::NotAnImage) => {}
            Err(e) => return fail(err, &e, e.exit_code()),
        }
    }
    if root_fs
        && let Some(flag) = [
            (args.apply_fixes, "--apply-fixes"),
            (args.diff.is_some(), "--diff"),
            (args.staged, "--staged"),
            (args.incremental, "--incremental"),
            (args.git_history, "--git-history"),
        ]
        .into_iter()
        .find_map(|(on, name)| on.then_some(name))
    {
        let what = if args.rootfs {
            "--rootfs"
        } else if args.image.is_some() {
            "--image"
        } else {
            "an image archive"
        };
        return fail(
            err,
            format!(
                "{flag} does not work with {what}; an image or root file system is never modified and has no git history"
            ),
            ExitCode::Usage,
        );
    }
    // Where configuration comes from. A config, ignore or rule file inside an
    // image or root file system is data of the scanned system and never steers
    // the scan; the current directory does.
    let config_root: std::path::PathBuf = if root_fs {
        std::path::PathBuf::from(".")
    } else {
        target.clone()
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
    // A missing or invalid template fails before any Engine runs (Req 4.16).
    if let Some(path) = &args.template
        && let Err(e) = template::check_file(path)
    {
        return fail(err, e, ExitCode::Usage);
    }
    let file = match load_config_layers(&config_root, env.home.as_deref()) {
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
        include_tests: args.include_tests.then_some(true),
        osv_fallback: args.no_osv_fallback.then_some(false),
        cross_file_budget: args.cross_file_budget,
        cross_file_engine: args.cross_file_engine,
    };
    let settings = Settings::resolve(
        Settings::defaults(env.home.as_deref()),
        &file,
        &env_overrides,
        &flags,
    );
    // An image from a registry or the daemon (task 21.48).
    let mut image_warnings: Vec<bellu_scan_finding::Warning> = Vec::new();
    if let Some(name) = &args.image {
        match crate::image_source::fetch_and_unpack(args, name, &settings, env, &mut image_warnings)
        {
            Ok(u) => image = Some(u),
            Err((msg, code)) => return fail(err, msg, code),
        }
    }
    // What the Engines read.
    let scan_root: std::path::PathBuf = image
        .as_ref()
        .map_or_else(|| target.clone(), |u| u.root().to_path_buf());
    if let Some(u) = &image {
        image_warnings.extend(u.warnings().iter().cloned());
    }
    if root_fs && !has_os_release(&scan_root) {
        image_warnings.push(os_release_warning());
    }
    // The base image the image declares, and a newer tag of it (Req 27.8).
    let mut base_findings = Vec::new();
    if let Some(base) = image.as_ref().and_then(|u| u.base())
        && settings.engines.contains(&bellu_scan_finding::Engine::Vuln)
    {
        match crate::image_source::check_base(base, &settings, env) {
            crate::image_source::BaseCheck::Newer(f) => base_findings.push(*f),
            crate::image_source::BaseCheck::UpToDate => {}
            crate::image_source::BaseCheck::Unknown(w) => image_warnings.push(w),
        }
    }
    let hash_root = scan_root.clone();
    // An invalid `licenses.allow` or `licenses.deny` value runs no Engine (Req 28.7).
    if let Some(msg) = crate::licenses::validate(&settings, &config_root, env.home.as_deref()) {
        return fail(err, msg, ExitCode::Usage);
    }
    let ignore_file = match load_ignore_file(&config_root) {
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
        .chain(bellu_scan_ai::builtin_checks())
        .chain(bellu_scan_license::builtin_checks());
    if let Err(e) = pack.register_checks(checks) {
        return fail(err, e, ExitCode::Internal);
    }
    let cache = (!args.no_cache).then(|| {
        let mut opts = CacheOptions::new(settings.cache_dir.clone());
        opts.advisory_ttl = settings.vuln.cache_ttl;
        opts.advisory_max_bytes = settings.vuln.cache_max_mb.saturating_mul(1024 * 1024);
        Arc::new(Cache::open(opts))
    });
    // The rules that run, with their control tags, for the --compliance table.
    let mapped: Vec<MappedRule> = if compliance.is_some() {
        let selection = Selection {
            enable: settings.rules.enable.clone(),
            disable: settings.rules.disable.clone(),
            ..Selection::default()
        };
        pack.select(&selection)
            .map(|rules| {
                rules
                    .into_iter()
                    .filter(|r| settings.engines.contains(&r.meta.engine))
                    .map(|r| MappedRule {
                        id: r.meta.id.clone(),
                        tags: r.meta.tags.clone(),
                    })
                    .collect()
            })
            .unwrap_or_default()
    } else {
        Vec::new()
    };
    let request = ScanRequest {
        target: scan_root,
        settings,
        threads: args.threads,
        fail_on: args.fail_on,
        rules: Arc::new(pack),
        ignore_file,
        cache,
        tool_version: tool_version.to_owned(),
        today: IgnoreDate::today_utc(),
    };
    let hash_max_size = request.settings.limits.file_size;
    let progress_sink = if let Some(path) = &args.progress_file {
        match std::fs::File::create(path) {
            Ok(f) => Some(Arc::new(ProgressSink::new(Box::new(f)))),
            Err(e) => {
                return fail(
                    err,
                    format!("--progress-file cannot open {}: {e}", path.display()),
                    ExitCode::Usage,
                );
            }
        }
    } else if args.progress {
        match open_progress_fd() {
            Ok(w) => Some(Arc::new(ProgressSink::new(w))),
            Err(e) => {
                return fail(
                    err,
                    format!("--progress needs file descriptor 3 to be open for writing: {e}"),
                    ExitCode::Usage,
                );
            }
        }
    } else {
        None
    };
    let mut orchestrator = Orchestrator::new(engines(
        sbom_engine,
        args.git_history,
        args.verify_secrets,
        args.reachability,
    ));
    if let Some(sink) = progress_sink {
        orchestrator = orchestrator.stream_progress(sink);
    }
    if sbom_only {
        orchestrator = orchestrator.no_walk();
    }
    if root_fs {
        orchestrator = orchestrator.root_filesystem();
    }
    if !base_findings.is_empty() {
        orchestrator = orchestrator.extra_findings(base_findings);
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
    let mut outcome = match result {
        Ok(o) => o,
        Err(e) => return fail(err, &e, e.exit_code()),
    };
    // Findings of an image name their layer; the report names the archive, not
    // the scratch directory (Req 27.1).
    if let Some(u) = &image {
        for f in &mut outcome.report.findings {
            if let Some(l) = u.layer_of(f.file().as_str()) {
                f.add_tag(format!("image-layer:{}", l.digest));
            }
        }
    }
    if root_fs {
        outcome.report.target = match &args.image {
            Some(name) => name.clone(),
            None => args
                .target
                .as_deref()
                .unwrap_or(Path::new("."))
                .display()
                .to_string(),
        };
    }
    if args.stream {
        for w in &image_warnings {
            let _ = writeln!(err, "warning: {}", w.message);
        }
    } else {
        outcome.report.warnings.extend(image_warnings);
    }
    // Writes into the Target only after the scan finished and only when asked (Req 21.6, 21.7).
    let applied = args.apply_fixes.then(|| {
        let a = crate::apply_fixes::apply(&hash_root, &outcome.report.findings);
        outcome.report.warnings.extend(a.warnings.iter().cloned());
        a
    });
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
    let mut fixes = args.fix_suggestions.then(|| {
        bellu_scan_vuln::render_fix_suggestions(&bellu_scan_vuln::suggest_fixes(
            &outcome.report.findings,
            &outcome.report.packages,
        ))
    });
    // The list of rewritten files follows the same channel as the lockfile edits.
    if let Some(a) = &applied {
        fixes.get_or_insert_with(String::new).push_str(&a.render());
    }
    // With --stream, standard output carries only the finding lines.
    if args.stream && args.output.is_none() {
        if let Some(f) = &fixes {
            let _ = write!(err, "{f}");
        }
        if let Some(f) = compliance {
            let rows = compliance_rows(f, &mapped, &outcome.report.findings);
            let _ = write!(err, "{}", render_compliance(f, &rows));
        }
        for m in &outcome.internal_errors {
            let _ = writeln!(err, "error: {m}");
        }
        return outcome.exit.code();
    }
    let color = color_enabled(
        env.stdout_is_terminal && args.output.is_none(),
        env.no_color.as_deref(),
    );
    let rendered = match &args.template {
        Some(path) => template::render_file(path, &outcome.report, tool_version),
        None => render(args.format, &outcome.report, &RenderOptions { color }),
    };
    let mut text = match rendered {
        Ok(t) => t,
        // A missing or failing template is a usage error (Req 4.16).
        Err(e @ OutputError::Template { .. }) => return fail(err, e, ExitCode::Usage),
        Err(e) => return fail(err, e, ExitCode::Internal),
    };
    if args.hash_files {
        match add_file_inventory(
            &text,
            args.format,
            &outcome.report,
            &hash_root,
            hash_max_size,
            err,
        ) {
            Ok(t) => text = t,
            Err(e) => return fail(err, e, ExitCode::Internal),
        }
    }
    // The table follows the normal output in the same sink (Req 25.3, 25.5).
    if let Some(f) = compliance {
        let rows = compliance_rows(f, &mapped, &outcome.report.findings);
        text.push_str(&render_compliance(f, &rows));
    }
    // The edits follow a table on standard output; with a machine format or a
    // file they go to standard error so the document stays valid.
    if let Some(f) = &fixes {
        if args.template.is_none() && args.output.is_none() && args.format == Format::Table {
            text.push_str(f);
        } else {
            let _ = write!(err, "{f}");
        }
    }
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

/// `--hash-files` (Req 12.13): adds the SHA-256 digest of each package file of
/// the report to the rendered CycloneDX or SPDX JSON text. A file that cannot be
/// read is named on standard error and left out of the inventory.
fn add_file_inventory(
    text: &str,
    format: bellu_scan_output::Format,
    report: &bellu_scan_finding::Report,
    root: &Path,
    max_size: u64,
    err: &mut dyn Write,
) -> Result<String, String> {
    let (files, skipped) = bellu_scan_sbom::hash_files(
        root,
        report.packages.iter().map(|p| p.source_file.as_str()),
        max_size,
    );
    for u in &skipped {
        let _ = writeln!(err, "warning: --hash-files: {}: {}", u.path, u.reason);
    }
    let mut doc: serde_json::Value = serde_json::from_str(text).map_err(|e| e.to_string())?;
    match format {
        bellu_scan_output::Format::SpdxJson => bellu_scan_sbom::add_to_spdx(&mut doc, &files)?,
        _ => bellu_scan_sbom::add_to_cyclonedx(&mut doc, &files)?,
    }
    let mut out = serde_json::to_string_pretty(&doc).map_err(|e| e.to_string())?;
    out.push('\n');
    Ok(out)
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
