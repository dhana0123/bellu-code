//! Property tests for `--template` (task 21.55; Property 85). The mapping of
//! the error to exit code 2 is checked through the CLI in `bellu-scan-cli`.
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicUsize, Ordering};

use bellu_scan_finding::{Report, Tool};
use bellu_scan_output::{OutputError, template};
use proptest::prelude::*;

fn report() -> Report {
    Report::new(Tool::new("1.2.3", "2025.1.0"), "proj")
}

/// A temporary template file, removed on drop.
struct TemplateFile(PathBuf);

impl TemplateFile {
    fn new(text: &str) -> Self {
        static N: AtomicUsize = AtomicUsize::new(0);
        let p = std::env::temp_dir().join(format!(
            "bellu-scan-template-{}-{}.tpl",
            std::process::id(),
            N.fetch_add(1, Ordering::Relaxed)
        ));
        std::fs::write(&p, text).unwrap();
        TemplateFile(p)
    }
}

impl Drop for TemplateFile {
    fn drop(&mut self) {
        let _ = std::fs::remove_file(&self.0);
    }
}

/// True for the error that the CLI maps to exit code 2 (Requirement 4.16)
/// and that names `path`.
fn is_template_error<T: std::fmt::Debug>(r: Result<T, OutputError>, path: &Path) -> bool {
    match r {
        Err(e) => match &e {
            OutputError::Template { path: p, .. } => {
                p == path && e.to_string().contains(&path.display().to_string())
            }
            _ => false,
        },
        Ok(_) => false,
    }
}

/// Fragments that do not parse.
const SYNTAX_ERRORS: [&str; 7] = [
    "{% if %}",
    "{{ ",
    "{% for x in %}",
    "{% endfor %}",
    "{% if true %}",
    "{{ 1 + }}",
    "{# open",
];

/// Fragments that parse but fail when rendered.
const RENDER_ERRORS: [&str; 6] = [
    "{{ nope_variable }}",
    "{{ report.nope_attribute }}",
    "{{ findings | no_such_filter }}",
    "{% include 'other' %}",
    "{% extends 'base' %}",
    "{% for f in findings %}{{ f.nope }}{% endfor %}{{ nope.deeper }}",
];

/// Template text with no `{` that renders to itself.
fn plain() -> impl Strategy<Value = String> {
    "[a-zA-Z0-9 ,.:;-]{0,20}"
}

/// A valid fragment and the text it renders to for [`report`].
fn valid_fragment() -> impl Strategy<Value = (String, String)> {
    prop_oneof![
        plain().prop_map(|t| (t.clone(), t)),
        Just(("{{ report.target }}".to_owned(), "proj".to_owned())),
        Just(("{{ findings | length }}".to_owned(), "0".to_owned())),
        Just(("{{ tool_version }}".to_owned(), "9.9".to_owned())),
        Just((
            "{% for f in findings %}{{ f.rule_id }}{% endfor %}".to_owned(),
            String::new()
        )),
        Just((
            "{{ 'a<b>&' | escape_xml }}".to_owned(),
            "a&lt;b&gt;&amp;".to_owned()
        )),
        Just((
            "{{ 'x' | escape_html | end_with_period }}".to_owned(),
            "x.".to_owned()
        )),
    ]
}

proptest! {
    #![proptest_config(ProptestConfig::with_cases(200))]

    // Feature: bellu-scan, Property 85: Template error exits
    /// **Validates: Requirements 4.15, 4.16**
    ///
    /// A template that does not parse, fails when rendered (undefined name,
    /// unknown filter, include, extends), or does not exist gives
    /// `OutputError::Template` that names the file, from `render_str`,
    /// `check_file` (syntax errors and missing files) and `render_file`.
    #[test]
    fn invalid_templates_give_template_errors(
        before in plain(),
        after in plain(),
        syntax in prop::sample::select(SYNTAX_ERRORS.to_vec()),
        render in prop::sample::select(RENDER_ERRORS.to_vec()),
    ) {
        let rep = report();
        let syntax_src = format!("{before}{syntax}{after}");
        let t = TemplateFile::new(&syntax_src);
        prop_assert!(is_template_error(template::check_file(&t.0), &t.0));
        prop_assert!(is_template_error(template::render_file(&t.0, &rep, "1"), &t.0));
        prop_assert!(is_template_error(
            template::render_str(Path::new("t.tpl"), &syntax_src, &rep, "1"),
            Path::new("t.tpl"),
        ));

        let render_src = format!("{before}{render}{after}");
        let t = TemplateFile::new(&render_src);
        prop_assert!(is_template_error(template::render_file(&t.0, &rep, "1"), &t.0));
        prop_assert!(is_template_error(
            template::render_str(Path::new("t.tpl"), &render_src, &rep, "1"),
            Path::new("t.tpl"),
        ));

        let missing = std::env::temp_dir().join(format!("bellu-no-such-{}.tpl", std::process::id()));
        prop_assert!(is_template_error(template::check_file(&missing), &missing));
        prop_assert!(is_template_error(template::render_file(&missing, &rep, "1"), &missing));
    }

    // Feature: bellu-scan, Property 85: Template error exits
    /// **Validates: Requirements 4.15, 4.16**
    ///
    /// A valid template renders to the same text every time, from a string
    /// and from a file, and the text is the concatenation of what its
    /// fragments render to.
    #[test]
    fn valid_templates_render_deterministically(
        fragments in prop::collection::vec(valid_fragment(), 0..6),
    ) {
        let source: String = fragments.iter().map(|(s, _)| s.as_str()).collect();
        let want: String = fragments.iter().map(|(_, o)| o.as_str()).collect();
        let rep = report();
        let a = template::render_str(Path::new("t.tpl"), &source, &rep, "9.9");
        let b = template::render_str(Path::new("t.tpl"), &source, &rep, "9.9");
        prop_assert_eq!(a.as_ref().ok(), Some(&want), "{:?}", a);
        prop_assert_eq!(a.ok(), b.ok());
        let t = TemplateFile::new(&source);
        prop_assert!(template::check_file(&t.0).is_ok());
        let from_file = template::render_file(&t.0, &rep, "9.9");
        prop_assert_eq!(from_file.ok(), Some(want));
    }
}
