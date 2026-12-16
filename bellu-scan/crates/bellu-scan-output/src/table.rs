//! Text table writer (Requirement 4.4, 4.5, 4.8, 4.9).
use std::ffi::OsStr;
use std::fmt::Write as _;

use bellu_scan_finding::{Report, Severity};

/// Text written when the Report has no Finding.
pub const NO_FINDINGS: &str = "No findings";

const HEADERS: [&str; 5] = ["Severity", "Rule", "File", "Line", "Title"];

/// Whether to print color codes: only when the output is a terminal and
/// `NO_COLOR` is unset or empty (the convention at no-color.org).
pub fn color_enabled(is_terminal: bool, no_color: Option<&OsStr>) -> bool {
    is_terminal && no_color.is_none_or(|v| v.is_empty())
}

fn ansi(severity: Severity) -> &'static str {
    match severity {
        Severity::Critical => "1;31",
        Severity::High => "31",
        Severity::Medium => "33",
        Severity::Low => "36",
        Severity::Info => "2",
    }
}

/// Replaces control characters so a rule title or file name cannot inject
/// terminal escape sequences or break the row layout.
fn cell(s: &str) -> String {
    s.chars()
        .map(|c| if c.is_control() { ' ' } else { c })
        .collect()
}

/// Renders the reported Findings (not the suppressed ones) in Report order.
pub fn render(report: &Report, color: bool) -> String {
    if report.findings.is_empty() {
        return format!("{NO_FINDINGS}\n");
    }
    let rows: Vec<[String; 5]> = report
        .findings
        .iter()
        .map(|f| {
            [
                f.severity().as_str().to_owned(),
                cell(f.rule_id()),
                cell(f.file().as_str()),
                f.start_line().to_string(),
                cell(f.title()),
            ]
        })
        .collect();
    let mut widths = HEADERS.map(|h| h.chars().count());
    for row in &rows {
        for (w, c) in widths.iter_mut().zip(row) {
            *w = (*w).max(c.chars().count());
        }
    }
    let mut out = String::new();
    push_row(&mut out, &HEADERS.map(str::to_owned), &widths, None);
    for (f, row) in report.findings.iter().zip(&rows) {
        push_row(&mut out, row, &widths, color.then(|| ansi(f.severity())));
    }
    out
}

/// Pads every cell but the last; the severity cell is colored after padding
/// so escape codes do not count toward the width.
fn push_row(out: &mut String, row: &[String; 5], widths: &[usize; 5], sgr: Option<&str>) {
    let last = row.len() - 1;
    for (i, c) in row.iter().enumerate() {
        if i == last {
            out.push_str(c);
            break;
        }
        let pad = widths[i] - c.chars().count();
        match (i, sgr) {
            (0, Some(code)) => {
                let _ = write!(out, "\x1b[{code}m{c}\x1b[0m");
            }
            _ => out.push_str(c),
        }
        out.extend(std::iter::repeat_n(' ', pad + 2));
    }
    out.push('\n');
}
