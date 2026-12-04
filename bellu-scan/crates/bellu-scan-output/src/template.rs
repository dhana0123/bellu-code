//! `--template <file>`: render a Report through a user template
//! (Requirement 4.15, 4.16).
//!
//! The template language is Jinja (minijinja). The template sees `report`
//! (the whole Report, same shape as `--format json`), `findings` (shortcut
//! for `report.findings`), and `tool_version`. Extra filters: `escape_xml`
//! (XML text escaping), `escape_html`, `end_with_period`. Rules:
//!
//! * An undefined variable or attribute is an error, not an empty string, so
//!   a typo in a template fails the scan instead of producing silent output.
//! * No loader is configured, so `include`, `import` and `extends` of other
//!   files fail; the template is one self-contained file.
//! * Output is not auto-escaped; the template chooses the escaping.
//! * Rendering only reads the Report, whose secrets are already redacted
//!   (Requirement 4.10).
use std::path::Path;

use bellu_scan_finding::Report;
use minijinja::{Environment, UndefinedBehavior, Value, context};

use crate::OutputError;

fn escape_xml(s: &str) -> String {
    let mut o = String::with_capacity(s.len());
    for c in s.chars() {
        match c {
            '&' => o.push_str("&amp;"),
            '<' => o.push_str("&lt;"),
            '>' => o.push_str("&gt;"),
            '"' => o.push_str("&#34;"),
            '\'' => o.push_str("&#39;"),
            '\t' => o.push_str("&#x9;"),
            '\n' => o.push_str("&#xA;"),
            '\r' => o.push_str("&#xD;"),
            // Characters XML 1.0 cannot carry are dropped.
            c if (c as u32) < 0x20 || c == '\u{FFFE}' || c == '\u{FFFF}' => {}
            c => o.push(c),
        }
    }
    o
}

fn escape_html(s: &str) -> String {
    let mut o = String::with_capacity(s.len());
    for c in s.chars() {
        match c {
            '&' => o.push_str("&amp;"),
            '<' => o.push_str("&lt;"),
            '>' => o.push_str("&gt;"),
            '"' => o.push_str("&#34;"),
            '\'' => o.push_str("&#39;"),
            c => o.push(c),
        }
    }
    o
}

fn end_with_period(s: &str) -> String {
    if s.ends_with('.') {
        s.to_owned()
    } else {
        format!("{s}.")
    }
}

fn describe(e: &minijinja::Error, source: &str) -> String {
    use std::error::Error;
    let mut msg = match e.line() {
        Some(l) => format!("line {l}: {e}"),
        None => e.to_string(),
    };
    if let Some(frag) = e.range().and_then(|r| source.get(r)) {
        msg.push_str(&format!(" (at `{}`)", frag.trim()));
    }
    let mut src = e.source();
    while let Some(s) = src {
        msg.push_str(": ");
        msg.push_str(&s.to_string());
        src = s.source();
    }
    msg
}

/// Renders `report` through the template text `source`. `path` is only used
/// in error messages.
pub fn render_str(
    path: &Path,
    source: &str,
    report: &Report,
    tool_version: &str,
) -> Result<String, OutputError> {
    let fail = |e: minijinja::Error| OutputError::Template {
        path: path.to_path_buf(),
        message: describe(&e, source),
    };
    let mut env = Environment::new();
    env.set_undefined_behavior(UndefinedBehavior::Strict);
    env.set_auto_escape_callback(|_| minijinja::AutoEscape::None);
    env.add_filter("escape_xml", |s: String| escape_xml(&s));
    env.add_filter("escape_html", |s: String| escape_html(&s));
    env.add_filter("end_with_period", |s: String| end_with_period(&s));
    env.add_template("template", source).map_err(fail)?;
    let report_value = Value::from_serialize(report);
    let findings = report_value.get_attr("findings").map_err(fail)?;
    let ctx =
        context! { report => report_value, findings => findings, tool_version => tool_version };
    let tmpl = env.get_template("template").map_err(fail)?;
    tmpl.render(ctx).map_err(fail)
}

fn read(path: &Path) -> Result<String, OutputError> {
    std::fs::read(path)
        .map_err(|e| e.to_string())
        .and_then(|b| String::from_utf8(b).map_err(|_| "file is not valid UTF-8".to_owned()))
        .map_err(|message| OutputError::Template {
            path: path.to_path_buf(),
            message: format!("cannot read template: {message}"),
        })
}

/// Reads and parses the template file without rendering, so a missing file
/// or a syntax error is reported before any Engine runs.
pub fn check_file(path: &Path) -> Result<(), OutputError> {
    let source = read(path)?;
    Environment::new()
        .add_template("template", &source)
        .map_err(|e| OutputError::Template {
            path: path.to_path_buf(),
            message: describe(&e, &source),
        })
}

/// Reads the template file at `path` and renders `report` through it.
pub fn render_file(
    path: &Path,
    report: &Report,
    tool_version: &str,
) -> Result<String, OutputError> {
    let source = read(path)?;
    render_str(path, &source, report, tool_version)
}

#[cfg(test)]
mod tests {
    use super::*;
    use bellu_scan_finding::{Report, Tool};

    fn empty() -> Report {
        Report::new(Tool::new("1.2.3", "2025.1.0"), "proj")
    }

    fn msg(r: Result<String, OutputError>) -> String {
        match r {
            Err(OutputError::Template { path, message }) => {
                assert_eq!(path, Path::new("t.tpl"));
                message
            }
            other => panic!("expected template error, got {other:?}"),
        }
    }

    #[test]
    fn renders_report_fields_and_version() {
        let out = render_str(
            Path::new("t.tpl"),
            "{{ report.target }} {{ findings | length }} {{ tool_version }}",
            &empty(),
            "9.9",
        )
        .unwrap();
        assert_eq!(out, "proj 0 9.9");
    }

    #[test]
    fn syntax_error_names_line() {
        let m = msg(render_str(Path::new("t.tpl"), "a\n{% if %}", &empty(), "1"));
        assert!(m.contains("line 2"), "{m}");
    }

    #[test]
    fn undefined_variable_is_an_error() {
        let m = msg(render_str(Path::new("t.tpl"), "{{ nope }}", &empty(), "1"));
        assert!(m.contains("nope"), "{m}");
        msg(render_str(
            Path::new("t.tpl"),
            "{{ report.nope }}",
            &empty(),
            "1",
        ));
    }

    #[test]
    fn include_is_not_available() {
        msg(render_str(
            Path::new("t.tpl"),
            "{% include 'other' %}",
            &empty(),
            "1",
        ));
    }

    #[test]
    fn filters_escape_and_punctuate() {
        let out = render_str(
            Path::new("t.tpl"),
            "{{ 'a<b>&\"\\'' | escape_xml }}|{{ 'x' | end_with_period }}|{{ 'y.' | end_with_period }}",
            &empty(),
            "1",
        )
        .unwrap();
        assert_eq!(out, "a&lt;b&gt;&amp;&#34;&#39;|x.|y.");
    }

    #[test]
    fn missing_file_names_path() {
        let e = render_file(Path::new("/nonexistent/x.tpl"), &empty(), "1").unwrap_err();
        let s = e.to_string();
        assert!(s.contains("/nonexistent/x.tpl"), "{s}");
    }
}
