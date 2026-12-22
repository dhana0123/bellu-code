//! The clap definition of the command line (design "CLI"). Value parsers
//! reuse the validators of `bellu-scan-core`, so every invalid value exits
//! with code 2 and names the valid values (Req 1.3, 1.10, 6.4, 7.2).
use std::collections::BTreeSet;
use std::num::NonZeroUsize;
use std::path::PathBuf;

use bellu_scan_core::{parse_engines, parse_severity, parse_threads};
use bellu_scan_finding::{Engine, Severity};
use bellu_scan_output::Format;
use clap::{Args, Parser, Subcommand};

fn engines(v: &str) -> Result<BTreeSet<Engine>, String> {
    parse_engines(v).map_err(|e| e.to_string())
}
fn severity(v: &str) -> Result<Severity, String> {
    parse_severity("--severity", v).map_err(|e| e.to_string())
}
fn cross_file_budget(v: &str) -> Result<std::time::Duration, String> {
    bellu_scan_config::ConfigDuration::parse(v)
        .map(|d| d.0)
        .map_err(|e| format!("limits.cross_file_budget: {e}"))
}
fn cross_file_engine(v: &str) -> Result<bellu_scan_config::CrossEngine, String> {
    bellu_scan_config::CrossEngine::parse(v)
}
fn fail_on(v: &str) -> Result<Severity, String> {
    parse_severity("--fail-on", v).map_err(|e| e.to_string())
}
fn threads(v: &str) -> Result<NonZeroUsize, String> {
    parse_threads(v).map_err(|e| e.to_string())
}
fn format(v: &str) -> Result<Format, String> {
    v.parse::<Format>().map_err(|e| e.to_string())
}

/// `bellu-scan`: scan a directory for secrets, dependencies, vulnerabilities,
/// infrastructure misconfigurations and code issues.
#[derive(Debug, Parser)]
#[command(
    name = "bellu-scan",
    about = "Scan a directory for secrets, dependencies, vulnerabilities, misconfigurations and code issues",
    disable_version_flag = true,
    args_conflicts_with_subcommands = true
)]
pub struct Cli {
    /// Print the version and the rule pack version, then exit.
    #[arg(long, short = 'V')]
    pub version: bool,
    #[command(flatten)]
    pub scan: ScanArgs,
    #[command(subcommand)]
    pub command: Option<Command>,
}

#[derive(Debug, Subcommand)]
pub enum Command {
    /// Scan a directory (the default when no subcommand is given).
    Scan(Box<ScanArgs>),
    /// Work with rules.
    Rules {
        #[command(subcommand)]
        command: RulesCommand,
    },
    /// Print machine-readable JSON for documentation generation.
    Meta {
        #[command(subcommand)]
        command: MetaCommand,
    },
}

#[derive(Debug, Subcommand)]
pub enum RulesCommand {
    /// Run the examples of every rule in a directory.
    Test {
        /// Directory with rule files.
        dir: PathBuf,
        /// List every example, not only the failures.
        #[arg(long)]
        verbose: bool,
    },
}

#[derive(Debug, Clone, Copy, Subcommand)]
pub enum MetaCommand {
    /// The CLI definition (flags and subcommands).
    Cli,
    /// Metadata of every built-in rule.
    Rules,
    /// The JSON Schema of the scan output.
    Schema,
}

#[derive(Debug, Clone, Args)]
pub struct ScanArgs {
    /// Directory to scan, or a container image archive (`docker save` or OCI layout tarball,
    /// optionally gzip-compressed). An image is unpacked into a private scratch directory that is
    /// removed afterwards; nothing in it is executed.
    pub target: Option<PathBuf>,
    /// Scan this container image instead of a path. It is pulled from a registry (default) or
    /// exported from the local container daemon (--image-source daemon), unpacked like an image
    /// archive and removed afterwards. A registry pull sends no credentials unless they are in
    /// `BELLU_SCAN_REGISTRY_USER` and `BELLU_SCAN_REGISTRY_PASSWORD` or in the Docker config.
    /// With --offline a registry pull fails with exit code 3.
    #[arg(long, value_name = "REF", conflicts_with_all = ["target", "rootfs", "sbom"])]
    pub image: Option<String>,
    /// Where --image comes from: `registry` (default) or `daemon` (the Docker socket; no container
    /// is started).
    #[arg(long, value_name = "SOURCE", value_parser = ["registry", "daemon"])]
    pub image_source: Option<String>,
    /// With --image from a registry: the platform to scan when the image has several (os/arch or
    /// os/arch/variant). Default: linux and the architecture of this machine.
    #[arg(long, value_name = "PLATFORM")]
    pub platform: Option<String>,
    /// With --image: allow plain HTTP to these registries (host or host:port, separated by commas).
    /// Credentials are never sent over plain HTTP.
    #[arg(long, value_delimiter = ',', value_name = "HOSTS")]
    pub insecure_registry: Vec<String>,
    /// Scan the target directory as a root file system (an unpacked image or a host): it does not
    /// follow mounts or symbolic links that leave it, reads no ignore, config or rule file from it
    /// and does not apply suppression comments found in it. The distribution comes from its own
    /// `/etc/os-release`.
    #[arg(long)]
    pub rootfs: bool,
    /// Engines to run, separated by commas: secrets, sbom, vuln, iac, code, crypto, ai.
    #[arg(long, value_parser = engines, value_name = "LIST")]
    pub engines: Option<BTreeSet<Engine>>,
    /// Output format: json, sarif, table, cyclonedx, cyclonedx-xml, spdx-json, spdx-tv, cbom.
    #[arg(long, value_parser = format, value_name = "FORMAT", default_value = "table")]
    pub format: Format,
    /// Render the findings through this Jinja template file instead of --format.
    /// The template sees `report`, `findings` and `tool_version`.
    #[arg(long, value_name = "FILE", conflicts_with = "format")]
    pub template: Option<PathBuf>,
    /// Write the result to this file instead of standard output.
    #[arg(long, short = 'o', value_name = "FILE")]
    pub output: Option<PathBuf>,
    /// Report only findings at or above this severity: critical, high, medium, low, info.
    #[arg(long, value_parser = severity, value_name = "LEVEL")]
    pub severity: Option<Severity>,
    /// Exit with code 1 when a reported finding is at or above this severity.
    #[arg(long, value_parser = fail_on, value_name = "LEVEL")]
    pub fail_on: Option<Severity>,
    /// Run only these rule IDs, separated by commas.
    #[arg(long, value_delimiter = ',', value_name = "IDS")]
    pub rules: Option<Vec<String>>,
    /// Run all rules except these IDs, separated by commas.
    #[arg(long, value_delimiter = ',', value_name = "IDS")]
    pub exclude_rules: Option<Vec<String>>,
    /// Directory with additional user rules.
    #[arg(long, value_name = "DIR")]
    pub rules_dir: Option<PathBuf>,
    /// Time budget of the cross-file analysis, for example 90s or 2m (default 120s).
    #[arg(long, value_parser = cross_file_budget, value_name = "DURATION")]
    pub cross_file_budget: Option<std::time::Duration>,
    /// Cross-file engine: summaries (default) or reference (the previous engine).
    #[arg(long, value_parser = cross_file_engine, value_name = "ENGINE")]
    pub cross_file_engine: Option<bellu_scan_config::CrossEngine>,
    /// Number of worker threads (at least 1).
    #[arg(long, value_parser = threads, value_name = "N")]
    pub threads: Option<NonZeroUsize>,
    /// Do not read or write the file and advisory cache.
    #[arg(long)]
    pub no_cache: bool,
    /// Make no network call.
    #[arg(long)]
    pub offline: bool,
    /// Also scan test and demo code: tests, fixtures, mocks, examples and
    /// benchmarks, which are skipped by default.
    #[arg(long)]
    pub include_tests: bool,
    /// Write each finding to standard output as one JSON line while the scan runs.
    /// The final report is then written only when --output is given.
    #[arg(long)]
    pub stream: bool,
    /// Write NDJSON progress events to file descriptor 3, which the caller must
    /// open. Standard output, standard error and the exit code are unchanged.
    #[arg(long)]
    pub progress: bool,
    /// Write NDJSON progress events to this file instead of file descriptor 3.
    /// It works on every platform, including Windows, which cannot hand a
    /// child process descriptor 3. Each line is flushed when it is written.
    #[arg(long, value_name = "FILE", conflicts_with = "progress")]
    pub progress_file: Option<PathBuf>,
    /// Omit findings whose stable_id is listed in this baseline file.
    #[arg(long, value_name = "FILE")]
    pub baseline: Option<PathBuf>,
    /// Write the stable_ids of all non-suppressed findings to this file.
    #[arg(long, value_name = "FILE")]
    pub write_baseline: Option<PathBuf>,
    /// Suppress vulnerability findings that this OpenVEX or CycloneDX VEX file marks not_affected or fixed.
    /// The file is read locally; no network call is made for it.
    #[arg(long, value_name = "FILE")]
    pub vex: Option<PathBuf>,
    /// After the normal output, print a pass and fail table per control of this framework:
    /// cis, nist-800-53, pci-dss, soc2. Findings carry `<framework>:<control>` tags.
    #[arg(long, value_name = "FRAMEWORK")]
    pub compliance: Option<String>,
    /// Scan only files added, modified or renamed between this git ref and the working tree.
    #[arg(long, value_name = "REF", conflicts_with = "staged")]
    pub diff: Option<String>,
    /// Scan only files staged in git, using the staged content.
    #[arg(long, conflicts_with = "diff")]
    pub staged: bool,
    /// Rescan only files whose content changed since the last scan of this target.
    #[arg(long)]
    pub incremental: bool,
    /// Also scan the lines that every commit reachable from HEAD added, and report the
    /// commit, author and date of each secret. Needs git and a git repository.
    #[arg(long)]
    pub git_history: bool,
    /// Confirm each detected secret with a live call to the API host of its rule and set its
    /// verification to active, inactive or unknown. Active secrets become critical. This is the
    /// only network use of the secrets engine; without the flag no call is made.
    #[arg(long)]
    pub verify_secrets: bool,
    /// Do not fall back to the OSV API when the primary source fails.
    #[arg(long)]
    pub no_osv_fallback: bool,
    /// For Go and Rust advisories that list vulnerable symbols, set `reachable` on each
    /// vulnerability finding from a source-level call graph of the project (true, false or
    /// "unknown"). Reads source files only; runs no project code and no build. Limited to 60 s.
    #[arg(long)]
    pub reachability: bool,
    /// Print the lockfile edit that moves each vulnerable package to its lowest fixed version.
    /// With --format table the edits follow the table; with other formats they go to standard error.
    #[arg(long)]
    pub fix_suggestions: bool,
    /// Write the source-code fixes that code findings suggest (rule `fix` templates) into the files
    /// of the target. Only regular files below the target are written, symbolic links are never
    /// followed, a file that changed since the scan is skipped, each file is replaced atomically,
    /// and when two fixes overlap neither is applied and a warning names both rules. Without this
    /// flag no source file is modified. Not related to --fix-suggestions, which prints lockfile
    /// edits for vulnerable packages and writes nothing.
    #[arg(long)]
    pub apply_fixes: bool,
    /// Use this CycloneDX (JSON, XML) or SPDX 2.x (JSON, tag-value) document as the
    /// package inventory instead of the lockfiles. Without a target directory no file is read.
    #[arg(long, value_name = "FILE")]
    pub sbom: Option<PathBuf>,
    /// With --sbom, also scan the lockfiles of the target and add their packages.
    #[arg(long, requires = "sbom")]
    pub sbom_merge: bool,
    /// Add the SHA-256 digest of every package file to the SBOM as a file inventory.
    /// Needs --format cyclonedx or spdx-json and a target directory.
    #[arg(long)]
    pub hash_files: bool,
}
