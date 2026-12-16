//! `bellu-scan-rule-tests`: the example harness behind `bellu-scan rules test`
//! (Requirements 10.4–10.7, 22.1, 22.2, 26.2–26.4) and the corpus tests for
//! the rule pack under `rules/`.
//!
//! For each rule the harness runs its examples and reports one result per
//! example:
//!
//! - Secrets rules: every positive example must match and no negative
//!   example may match. The runner is real (see [`secrets`]).
//! - SAST rules (`code.`, `crypto.`, `ai.`): pattern and taint rules run
//!   through the SAST engine (`bellu_scan_sast::run_example`): a positive
//!   example must give a match (for a taint rule, a sink reached by a
//!   source) and a negative one none (Req 17.13, 22.1, 22.2).
//! - Rego rules (`iac.`): `<stem>.fail.*` must give a result and
//!   `<stem>.pass.*` none. (`bellu_scan_iac::CompiledRule` and `run_fixture`).
//!
//! A rule without a positive example (Rego: without a failing or a passing
//! fixture) is `invalid`, whatever the runner. Exit codes: 0 all examples
//! pass or are skipped, 1 a failure or an invalid rule, 2 the directory or
//! a rule file cannot be loaded.

pub mod secrets;

use std::fmt::{self, Write as _};
use std::path::{Path, PathBuf};

use bellu_scan_finding::Engine;
use bellu_scan_rules::{CheckOptions, LoadOptions, LoadedRule, Rule, RuleErrors, RulePack};

/// Exit code when every example passed or was skipped.
pub const EXIT_OK: i32 = 0;
/// Exit code when an example failed or a rule is invalid.
pub const EXIT_FAILED: i32 = 1;
/// Exit code when the directory or a rule file cannot be loaded.
pub const EXIT_LOAD_ERROR: i32 = 2;

/// Which example a result belongs to.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum ExampleKind {
    /// 1-based position in `examples.positive`.
    Positive(usize),
    /// 1-based position in `examples.negative`.
    Negative(usize),
    /// 1-based position in `examples.fixed`.
    Fixed(usize),
    /// Rego fixture that must produce a result.
    FailFixture(PathBuf),
    /// Rego fixture that must produce none.
    PassFixture(PathBuf),
}

impl fmt::Display for ExampleKind {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            ExampleKind::Positive(i) => write!(f, "positive example {i}"),
            ExampleKind::Negative(i) => write!(f, "negative example {i}"),
            ExampleKind::Fixed(i) => write!(f, "fix example {i}"),
            ExampleKind::FailFixture(p) => write!(f, "failing fixture {}", p.display()),
            ExampleKind::PassFixture(p) => write!(f, "passing fixture {}", p.display()),
        }
    }
}

/// What happened when one example ran.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Outcome {
    Passed,
    /// The example did not behave as required; `String` says how.
    Failed(String),
    /// No runner exists yet for this rule format.
    Skipped(String),
}

/// Result of one example.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ExampleResult {
    pub kind: ExampleKind,
    /// The example text, shortened for display.
    pub input: String,
    pub outcome: Outcome,
}

/// Results for one rule.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct RuleReport {
    pub id: String,
    pub engine: Engine,
    pub path: PathBuf,
    /// Problems that make the rule invalid (Req 10.6, 26.3).
    pub invalid: Vec<String>,
    pub results: Vec<ExampleResult>,
}

impl RuleReport {
    pub fn failed(&self) -> bool {
        !self.invalid.is_empty()
            || self
                .results
                .iter()
                .any(|r| matches!(r.outcome, Outcome::Failed(_)))
    }
}

/// Results for a set of rules, sorted by rule ID.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct Report {
    pub rules: Vec<RuleReport>,
}

/// Counts of results.
#[derive(Debug, Clone, Copy, Default, PartialEq, Eq)]
pub struct Totals {
    pub rules: usize,
    pub passed: usize,
    pub failed: usize,
    pub skipped: usize,
    pub invalid: usize,
}

impl Report {
    pub fn totals(&self) -> Totals {
        let mut t = Totals {
            rules: self.rules.len(),
            ..Totals::default()
        };
        for r in &self.rules {
            t.invalid += r.invalid.len();
            for e in &r.results {
                match e.outcome {
                    Outcome::Passed => t.passed += 1,
                    Outcome::Failed(_) => t.failed += 1,
                    Outcome::Skipped(_) => t.skipped += 1,
                }
            }
        }
        t
    }

    /// 0 when nothing failed and no rule is invalid, else 1.
    pub fn exit_code(&self) -> i32 {
        if self.rules.iter().any(RuleReport::failed) {
            EXIT_FAILED
        } else {
            EXIT_OK
        }
    }

    /// Text for the terminal: one line per failure or invalid rule with the
    /// rule ID and the example, then a summary line. Passing and skipped
    /// examples are listed only when `verbose` is set.
    pub fn render(&self, verbose: bool) -> String {
        let mut out = String::new();
        for r in &self.rules {
            for msg in &r.invalid {
                let _ = writeln!(out, "invalid  {} ({}): {msg}", r.id, r.path.display());
            }
            for e in &r.results {
                match &e.outcome {
                    Outcome::Failed(why) => {
                        let _ = writeln!(
                            out,
                            "FAIL     {} ({}): {}: {why}: {}",
                            r.id,
                            r.path.display(),
                            e.kind,
                            e.input
                        );
                    }
                    Outcome::Skipped(why) if verbose => {
                        let _ = writeln!(out, "skipped  {}: {}: {why}", r.id, e.kind);
                    }
                    Outcome::Passed if verbose => {
                        let _ = writeln!(out, "ok       {}: {}", r.id, e.kind);
                    }
                    _ => {}
                }
            }
        }
        let t = self.totals();
        let _ = writeln!(
            out,
            "{} rule(s): {} passed, {} failed, {} skipped, {} invalid",
            t.rules, t.passed, t.failed, t.skipped, t.invalid
        );
        out
    }
}

/// Runs the examples of every rule in the pack.
pub fn run_pack(pack: &RulePack) -> Report {
    let mut rules: Vec<RuleReport> = pack.rules().iter().map(|r| run_rule(r, pack)).collect();
    rules.sort_by(|a, b| a.id.cmp(&b.id));
    Report { rules }
}

/// Loads the rule files in `dir` (built-in rules are not loaded) and runs
/// their examples. Load problems, including a missing directory, come back
/// as `Err`; the CLI prints them and exits with code 2 (Req 10.7, 10.8).
pub fn test_dir(dir: &Path) -> Result<Report, RuleErrors> {
    let pack = RulePack::load(&LoadOptions {
        skip_builtin: true,
        user_dir: Some(dir.to_path_buf()),
        // Missing examples are reported by the harness as `invalid` with
        // exit code 1, not as a load error with exit code 2 (Req 10.6).
        checks: CheckOptions {
            require_examples: false,
        },
    })?;
    Ok(run_pack(&pack))
}

/// Runs the examples of one rule. `pack` supplies the Framework_Models a
/// taint rule lists.
pub fn run_rule(loaded: &LoadedRule, pack: &RulePack) -> RuleReport {
    let mut report = RuleReport {
        id: loaded.meta.id.clone(),
        engine: loaded.meta.engine,
        path: loaded.path.clone(),
        invalid: Vec::new(),
        results: Vec::new(),
    };
    match &loaded.rule {
        Rule::Secrets(rule) => {
            if rule.examples.positive.is_empty() {
                report.invalid.push(NO_POSITIVE.into());
            }
            let run = |text: &str| secrets::matches(rule, text);
            check_examples(
                &mut report,
                &rule.examples.positive,
                &rule.examples.negative,
                run,
            );
        }
        Rule::Sast(rule) => {
            if rule.examples.positive.is_empty() {
                report.invalid.push(NO_POSITIVE.into());
            }
            let expanded = pack.expand(rule);
            let run = |text: &str| bellu_scan_sast::run_example(&expanded, text);
            for (i, text) in rule.examples.positive.iter().enumerate() {
                let outcome = match run(text) {
                    Ok(m) if !m.is_empty() => Outcome::Passed,
                    Ok(_) => Outcome::Failed("positive example does not match".into()),
                    Err(e) => sast_error(e),
                };
                report.results.push(ExampleResult {
                    kind: ExampleKind::Positive(i + 1),
                    input: shorten(text),
                    outcome,
                });
            }
            for (i, text) in rule.examples.negative.iter().enumerate() {
                let outcome = match run(text) {
                    Ok(m) if m.is_empty() => Outcome::Passed,
                    Ok(_) => Outcome::Failed("negative example matches".into()),
                    Err(e) => sast_error(e),
                };
                report.results.push(ExampleResult {
                    kind: ExampleKind::Negative(i + 1),
                    input: shorten(text),
                    outcome,
                });
            }
            if expanded.fix.is_none()
                && expanded.fix_regex.is_none()
                && !rule.examples.fixed.is_empty()
            {
                report
                    .invalid
                    .push("`examples.fixed` needs a `fix` template on the rule".into());
            }
            // A rule with a `fix` shows what the fix does (task 21.51).
            if (expanded.fix.is_some() || expanded.fix_regex.is_some())
                && rule.examples.fixed.is_empty()
            {
                report
                    .invalid
                    .push("a rule with `fix` needs at least one `examples.fixed` entry".into());
            }
            for (i, ex) in rule.examples.fixed.iter().enumerate() {
                report.results.push(ExampleResult {
                    kind: ExampleKind::Fixed(i + 1),
                    input: shorten(&ex.from),
                    outcome: fixed_outcome(&expanded, &ex.from, &ex.to),
                });
            }
        }
        Rule::Rego(rule) => {
            if rule.fail_fixtures.is_empty() {
                report
                    .invalid
                    .push("the rule has no failing fixture (<stem>.fail.<ext>)".into());
            }
            if rule.pass_fixtures.is_empty() {
                report
                    .invalid
                    .push("the rule has no passing fixture (<stem>.pass.<ext>)".into());
            }
            match bellu_scan_iac::CompiledRule::compile(rule, &loaded.path, REGO_BUDGET) {
                Ok(compiled) => {
                    for f in &rule.fail_fixtures {
                        let outcome = fixture_outcome(&compiled, f, true);
                        report.results.push(ExampleResult {
                            kind: ExampleKind::FailFixture(f.path.clone()),
                            input: String::new(),
                            outcome,
                        });
                    }
                    for f in &rule.pass_fixtures {
                        let outcome = fixture_outcome(&compiled, f, false);
                        report.results.push(ExampleResult {
                            kind: ExampleKind::PassFixture(f.path.clone()),
                            input: String::new(),
                            outcome,
                        });
                    }
                }
                Err(e) => report.invalid.push(e),
            }
        }
    }
    report
}

/// Time limit for one Rego evaluation while testing (the scan default).
const REGO_BUDGET: std::time::Duration = std::time::Duration::from_secs(5);

/// A failing fixture must give at least one result, a passing one none.
fn fixture_outcome(
    rule: &bellu_scan_iac::CompiledRule,
    fixture: &bellu_scan_rules::Fixture,
    must_fail: bool,
) -> Outcome {
    let name = fixture.path.to_string_lossy();
    match bellu_scan_iac::run_fixture(rule, &name, &fixture.text) {
        Ok(n) if must_fail && n == 0 => Outcome::Failed("failing fixture gives no result".into()),
        Ok(n) if !must_fail && n > 0 => {
            Outcome::Failed(format!("passing fixture gives {n} result(s)"))
        }
        Ok(_) => Outcome::Passed,
        Err(e) => Outcome::Failed(format!("fixture could not be run: {e}")),
    }
}

/// Applies the fixes of the rule's matches in `from` and compares the result
/// with `to`. Overlapping fixes of one rule apply neither, as `--apply-fixes`
/// does.
fn fixed_outcome(rule: &bellu_scan_rules::SastRule, from: &str, to: &str) -> Outcome {
    let matches = match bellu_scan_sast::run_example(rule, from) {
        Ok(m) => m,
        Err(e) => return sast_error(e),
    };
    let fixes: Vec<bellu_scan_sast::FixEditText> = matches
        .iter()
        .filter_map(|m| bellu_scan_sast::render_fix(rule, m))
        .collect();
    if fixes.is_empty() {
        return Outcome::Failed("fix example: the rule gives no fix for `from`".into());
    }
    let edits: Vec<bellu_scan_finding::FixEdit<'_>> = fixes
        .iter()
        .map(|f| bellu_scan_finding::FixEdit {
            rule_id: &rule.id,
            start: f.start,
            end: f.end,
            replacement: &f.replacement,
        })
        .collect();
    let applied = bellu_scan_finding::apply_edits(from, &edits);
    if applied.text == to {
        Outcome::Passed
    } else {
        Outcome::Failed(format!(
            "fix gives {:?}, expected {to:?}",
            shorten(&applied.text)
        ))
    }
}
/// Outcome when a SAST example could not be run.
fn sast_error(e: bellu_scan_sast::ExampleError) -> Outcome {
    match e {
        bellu_scan_sast::ExampleError::NoPattern => {
            Outcome::Failed("the rule has neither `pattern` nor `taint`".into())
        }
        bellu_scan_sast::ExampleError::Failed(why) => {
            Outcome::Failed(format!("example could not be run: {why}"))
        }
    }
}
const NO_POSITIVE: &str = "the rule has no positive example";

/// Applies `matches` to each example: positives must match, negatives must not.
fn check_examples(
    report: &mut RuleReport,
    positive: &[String],
    negative: &[String],
    matches: impl Fn(&str) -> bool,
) {
    for (i, text) in positive.iter().enumerate() {
        let outcome = if matches(text) {
            Outcome::Passed
        } else {
            Outcome::Failed("positive example does not match".into())
        };
        report.results.push(ExampleResult {
            kind: ExampleKind::Positive(i + 1),
            input: shorten(text),
            outcome,
        });
    }
    for (i, text) in negative.iter().enumerate() {
        let outcome = if matches(text) {
            Outcome::Failed("negative example matches".into())
        } else {
            Outcome::Passed
        };
        report.results.push(ExampleResult {
            kind: ExampleKind::Negative(i + 1),
            input: shorten(text),
            outcome,
        });
    }
}

/// Longest example text printed, in characters.
const MAX_SHOWN: usize = 120;

/// One line of at most `MAX_SHOWN` characters; examples are test data, but
/// a positive secrets example can hold a realistic value, so the text is
/// cut short rather than echoed whole.
fn shorten(text: &str) -> String {
    let one_line = text.replace('\n', "\\n");
    if one_line.chars().count() <= MAX_SHOWN {
        one_line
    } else {
        let cut: String = one_line.chars().take(MAX_SHOWN).collect();
        format!("{cut}...")
    }
}

#[cfg(test)]
mod tests;
