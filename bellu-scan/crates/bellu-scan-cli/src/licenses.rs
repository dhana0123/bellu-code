//! Validation of `licenses.allow` and `licenses.deny` before any Engine runs
//! (Req 28.7). The check lives here because the config crate cannot depend on
//! the license crate; the line number comes from the Config_File text.
use std::path::{Path, PathBuf};

use bellu_scan_config::{CONFIG_FILE_NAME, Settings};

/// `None` when every listed license is valid; otherwise the message to print:
/// the value, and the Config_File path and line when it can be found.
pub fn validate(settings: &Settings, target: &Path, home: Option<&Path>) -> Option<String> {
    let l = &settings.licenses;
    let bad = bellu_scan_license::Policy::new(&l.allow, &l.deny).err()?;
    let mut files: Vec<PathBuf> = vec![target.join(CONFIG_FILE_NAME)];
    if let Some(h) = home {
        files.push(bellu_scan_config::user_config_path(h));
    }
    for path in files {
        if let Ok(text) = std::fs::read_to_string(&path)
            && let Some(line) = value_line(&text, &bad)
        {
            return Some(format!(
                "`{bad}` in licenses.allow or licenses.deny is not a valid SPDX license id ({}:{line})",
                path.display()
            ));
        }
    }
    Some(format!(
        "`{bad}` in licenses.allow or licenses.deny is not a valid SPDX license id"
    ))
}

fn unquote(s: &str) -> &str {
    let s = s.trim();
    for q in ['"', '\''] {
        if let Some(inner) = s.strip_prefix(q).and_then(|r| r.strip_suffix(q)) {
            return inner;
        }
    }
    s
}

/// The 1-based line of `value` as an item of a `licenses:` list, in block
/// (`- value`) or flow (`[a, b]`) style.
fn value_line(text: &str, value: &str) -> Option<usize> {
    let mut in_licenses = false;
    let mut in_list = false;
    for (i, raw) in text.lines().enumerate() {
        let line = raw.split(" #").next().unwrap_or(raw);
        let t = line.trim();
        if t.is_empty() || t.starts_with('#') {
            continue;
        }
        let indented = line.starts_with([' ', '\t']);
        if !indented {
            in_licenses = t.starts_with("licenses:");
            in_list = false;
            if !in_licenses {
                continue;
            }
            if let Some(rest) = t.strip_prefix("licenses:")
                && rest.trim().starts_with('{')
                && flow_items(rest).any(|x| x == value)
            {
                return Some(i + 1);
            }
            continue;
        }
        if !in_licenses {
            continue;
        }
        if let Some((key, rest)) = t.split_once(':')
            && matches!(key, "allow" | "deny")
        {
            in_list = true;
            if flow_items(rest).any(|x| x == value) {
                return Some(i + 1);
            }
        } else if in_list
            && let Some(item) = t.strip_prefix('-')
            && unquote(item) == value
        {
            return Some(i + 1);
        }
    }
    None
}

fn flow_items(s: &str) -> impl Iterator<Item = &str> {
    s.trim()
        .trim_start_matches(['{', '['])
        .trim_end_matches(['}', ']'])
        .split(',')
        .map(unquote)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn finds_block_and_flow_items() {
        let t = "engines: [sbom]\nlicenses:\n  allow:\n    - MIT\n    - \"Nope\"\n  deny: [GPL-3.0-only, Bad]\n";
        assert_eq!(value_line(t, "Nope"), Some(5));
        assert_eq!(value_line(t, "Bad"), Some(6));
        assert_eq!(value_line(t, "MIT"), Some(4));
        assert_eq!(value_line(t, "Absent"), None);
    }

    #[test]
    fn ignores_lists_of_other_sections() {
        let t = "rules:\n  enable:\n    - Nope\nlicenses:\n  allow: []\n";
        assert_eq!(value_line(t, "Nope"), None);
    }

    fn run_scan(dir: &Path) -> (i32, String, String) {
        let args: Vec<String> = [
            "--no-cache",
            "--engines",
            "sbom",
            "--fail-on",
            "high",
            "--format",
            "json",
        ]
        .iter()
        .map(|s| (*s).to_owned())
        .chain([dir.to_string_lossy().into_owned()])
        .collect();
        let (mut out, mut err) = (Vec::new(), Vec::new());
        let code = crate::run(&args, &crate::Env::empty(), &mut out, &mut err);
        (
            code,
            String::from_utf8(out).unwrap(),
            String::from_utf8(err).unwrap(),
        )
    }

    fn project(name: &str, config: &str, lock: bool) -> PathBuf {
        let d = std::env::temp_dir().join(format!("bellu-scan-lic-{name}-{}", std::process::id()));
        let _ = std::fs::remove_dir_all(&d);
        std::fs::create_dir_all(&d).unwrap();
        std::fs::write(d.join(CONFIG_FILE_NAME), config).unwrap();
        if lock {
            std::fs::write(
                d.join("package.json"),
                r#"{"name":"app","version":"1.0.0","dependencies":{"a":"1.0.0"}}"#,
            )
            .unwrap();
            std::fs::write(
                d.join("package-lock.json"),
                r#"{"lockfileVersion":3,"packages":{"":{"name":"app","version":"1.0.0","dependencies":{"a":"1.0.0"}},"node_modules/a":{"version":"1.0.0","license":"GPL-3.0"}}}"#,
            )
            .unwrap();
        }
        d
    }

    #[test]
    fn invalid_list_value_exits_2_with_value_and_line_and_no_report() {
        let d = project("bad", "licenses:\n  allow:\n    - MIT\n    - Nope\n", false);
        let (code, out, err) = run_scan(&d);
        assert_eq!(code, 2, "{out}{err}");
        assert!(out.is_empty(), "{out}");
        assert!(err.contains("`Nope`") && err.contains(":4)"), "{err}");
        let _ = std::fs::remove_dir_all(d);
    }

    #[test]
    fn deny_list_reports_a_high_finding_under_engine_sbom() {
        let d = project("deny", "licenses:\n  deny: [GPL-3.0-only]\n", true);
        let (code, out, err) = run_scan(&d);
        assert_eq!(code, 1, "{out}{err}");
        let r: serde_json::Value = serde_json::from_str(&out).unwrap();
        let f = r["findings"]
            .as_array()
            .unwrap()
            .iter()
            .find(|f| f["rule_id"] == "license.denied")
            .unwrap_or_else(|| panic!("{out}"));
        assert_eq!(f["severity"], "high");
        assert_eq!(f["engines"][0], "sbom");
        let _ = std::fs::remove_dir_all(d);
    }
}
