//! `bellu-scan` binary: `scan` (default), `rules test` and `meta`
//! subcommands (Req 1, 6, 41).
//!
//! Exit codes: 0 success, 1 findings at or above `--fail-on`, 2 usage,
//! configuration or input error, 3 internal error (Req 6.1).
mod apply_fixes;
mod cli;
mod image_source;
mod licenses;
mod meta;
mod scan;

use std::ffi::OsString;
use std::io::{IsTerminal, Write};
use std::path::{Path, PathBuf};
use std::process::ExitCode;

use bellu_scan_rule_tests::{EXIT_LOAD_ERROR, test_dir};
use bellu_scan_rules::{RulePack, rule_pack_version};
use clap::error::ErrorKind;
use clap::{CommandFactory, Parser};

use cli::{Cli, Command, MetaCommand, RulesCommand};

/// Process facts the command reads, so tests can supply their own.
pub struct Env {
    pub home: Option<PathBuf>,
    pub no_color: Option<OsString>,
    pub stdout_is_terminal: bool,
    vars: Vec<(String, String)>,
}

impl Env {
    /// The real process environment: `HOME`, `NO_COLOR`, `BELLU_SCAN_*`,
    /// `DOCKER_CONFIG`, `DOCKER_HOST` and whether standard output is a terminal.
    pub fn process() -> Self {
        Env {
            home: std::env::var_os("HOME")
                .filter(|h| !h.is_empty())
                .map(PathBuf::from),
            no_color: std::env::var_os("NO_COLOR"),
            stdout_is_terminal: std::io::stdout().is_terminal(),
            vars: std::env::vars()
                .filter(|(k, _)| {
                    k.starts_with("BELLU_SCAN_") || k == "DOCKER_CONFIG" || k == "DOCKER_HOST"
                })
                .collect(),
        }
    }

    /// An environment with nothing set and no terminal.
    #[cfg(test)]
    pub fn empty() -> Self {
        Env {
            home: None,
            no_color: None,
            stdout_is_terminal: false,
            vars: Vec::new(),
        }
    }

    /// An environment with these variables set and nothing else.
    #[cfg(test)]
    pub fn with_vars(vars: &[(&str, &str)]) -> Self {
        Env {
            vars: vars
                .iter()
                .map(|(k, v)| ((*k).to_owned(), (*v).to_owned()))
                .collect(),
            ..Env::empty()
        }
    }
    pub fn var(&self, key: &str) -> Option<String> {
        self.vars
            .iter()
            .find(|(k, _)| k == key)
            .map(|(_, v)| v.clone())
    }
}

/// Version line printed by `--version`: tool and rule pack version
/// (Req 1.15).
fn version_line() -> String {
    format!(
        "bellu-scan {} (rule pack {})",
        env!("CARGO_PKG_VERSION"),
        rule_pack_version()
    )
}

/// Runs the command line `args` (without the program name) and returns the
/// exit code. Output goes to `out` and `err`.
fn run(args: &[String], env: &Env, out: &mut dyn Write, err: &mut dyn Write) -> i32 {
    let argv = std::iter::once("bellu-scan").chain(args.iter().map(String::as_str));
    let cli = match Cli::try_parse_from(argv) {
        Ok(c) => c,
        Err(e) => {
            let code = match e.kind() {
                ErrorKind::DisplayHelp | ErrorKind::DisplayVersion => {
                    let _ = write!(out, "{e}");
                    0
                }
                _ => {
                    let _ = write!(err, "{e}");
                    2
                }
            };
            return code;
        }
    };
    if cli.version {
        let _ = writeln!(out, "{}", version_line());
        return 0;
    }
    match cli.command {
        Some(Command::Scan(a)) => scan::run(&a, env, out, err, env!("CARGO_PKG_VERSION")),
        Some(Command::Rules {
            command: RulesCommand::Test { dir, verbose },
        }) => rules_test(&dir, verbose, out, err),
        Some(Command::Meta { command }) => meta_cmd(command, out, err),
        None if cli.scan.target.is_none()
            && cli.scan.sbom.is_none()
            && cli.scan.image.is_none() =>
        {
            let _ = write!(err, "{}", Cli::command().render_usage());
            let _ = writeln!(err, "\nerror: missing <target> directory; try --help");
            2
        }
        None => scan::run(&cli.scan, env, out, err, env!("CARGO_PKG_VERSION")),
    }
}

/// `bellu-scan rules test <dir>`: exit 0 when every example passes, 1 on a
/// failing example or an invalid rule, 2 when the directory or a rule file
/// cannot be loaded (Requirements 10.4–10.8, 26.2–26.4).
fn rules_test(dir: &Path, verbose: bool, out: &mut dyn Write, err: &mut dyn Write) -> i32 {
    match test_dir(dir) {
        Ok(report) => {
            let _ = write!(out, "{}", report.render(verbose));
            report.exit_code()
        }
        Err(errors) => {
            for e in &errors {
                let _ = writeln!(err, "error: {e}");
            }
            EXIT_LOAD_ERROR
        }
    }
}

/// `bellu-scan meta cli|rules|schema`: JSON on standard output.
fn meta_cmd(which: MetaCommand, out: &mut dyn Write, err: &mut dyn Write) -> i32 {
    let text = match which {
        MetaCommand::Cli => serde_json::to_string_pretty(&meta::command_json(&Cli::command()))
            .map(|mut s| {
                s.push('\n');
                s
            })
            .map_err(|e| e.to_string()),
        MetaCommand::Rules => match RulePack::builtin() {
            Ok(p) => serde_json::to_string_pretty(&meta::rules_json(&p))
                .map(|mut s| {
                    s.push('\n');
                    s
                })
                .map_err(|e| e.to_string()),
            Err(e) => Err(e.to_string()),
        },
        MetaCommand::Schema => Ok(bellu_scan_finding::output_schema_text()),
    };
    match text {
        Ok(t) => {
            let _ = out.write_all(t.as_bytes());
            0
        }
        Err(e) => {
            let _ = writeln!(err, "error: {e}");
            3
        }
    }
}

fn main() -> ExitCode {
    let args: Vec<String> = std::env::args().skip(1).collect();
    let code = run(
        &args,
        &Env::process(),
        &mut std::io::stdout(),
        &mut std::io::stderr(),
    );
    ExitCode::from(u8::try_from(code).unwrap_or(3))
}

#[cfg(all(test, unix))]
mod image_tests;
#[cfg(test)]
mod tests;
