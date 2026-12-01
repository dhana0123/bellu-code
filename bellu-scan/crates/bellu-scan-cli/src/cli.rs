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
    /// Directory to scan.
    pub target: Option<PathBuf>,
    /// Engines to run, separated by commas: secrets, sbom, vuln, iac, code, crypto, ai.
    #[arg(long, value_parser = engines, value_name = "LIST")]
    pub engines: Option<BTreeSet<Engine>>,
    /// Output format: json, sarif, table, cyclonedx, cyclonedx-xml, spdx-json, spdx-tv, cbom.
    #[arg(long, value_parser = format, value_name = "FORMAT", default_value = "table")]
    pub format: Format,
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
    /// Number of worker threads (at least 1).
    #[arg(long, value_parser = threads, value_name = "N")]
    pub threads: Option<NonZeroUsize>,
    /// Do not read or write the file and advisory cache.
    #[arg(long)]
    pub no_cache: bool,
    /// Make no network call.
    #[arg(long)]
    pub offline: bool,
    /// Write each finding to standard output as one JSON line while the scan runs.
    /// The final report is then written only when --output is given.
    #[arg(long)]
    pub stream: bool,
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
    /// Do not fall back to the OSV API when the primary source fails.
    #[arg(long)]
    pub no_osv_fallback: bool,
    /// Use this CycloneDX (JSON, XML) or SPDX 2.x (JSON, tag-value) document as the
    /// package inventory instead of the lockfiles. Without a target directory no file is read.
    #[arg(long, value_name = "FILE")]
    pub sbom: Option<PathBuf>,
    /// With --sbom, also scan the lockfiles of the target and add their packages.
    #[arg(long, requires = "sbom")]
    pub sbom_merge: bool,
}
