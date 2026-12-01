//! Weak credentials that a value regex cannot express (Requirement 31.4).
//!
//! Default pairs such as `admin:admin` are ordinary YAML rules under
//! `rules/secrets/weak-credential/` and go through the shared matcher. An
//! empty password has no value to capture, and the matcher drops empty
//! captures, so it is detected here: a configuration file line that assigns
//! `""`, `''` or nothing to a name whose last identifier component is
//! `password`, `passwd` or `pwd`. A name such as `author` never matches
//! (component matching, Study_Note `secrets.md`). A template placeholder is
//! not an empty value, so `${PASSWORD}` and `{{ password }}` give no hit
//! (Requirement 31.5).
use std::sync::OnceLock;

use regex::Regex;

/// Rule ID of the empty-password finding.
pub const EMPTY_PASSWORD_RULE: &str = "secrets.weak-credential.empty-password";

/// One empty-password assignment: the byte range of its line.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct EmptyPassword {
    pub start: usize,
    pub end: usize,
}

fn assignment() -> &'static Regex {
    static R: OnceLock<Regex> = OnceLock::new();
    R.get_or_init(|| {
        Regex::new(
            r#"(?m)^[ \t]*(?:export[ \t]+)?["']?([A-Za-z][A-Za-z0-9_.\-]*)["']?[ \t]*([=:])[ \t]*(""|'')?[ \t]*,?[ \t]*(?:[#;].*)?\r?$"#,
        )
        .expect("assignment regex")
    })
}

/// True for the files this detector reads: configuration formats.
pub fn is_config_path(path: &str) -> bool {
    let name = path.rsplit('/').next().unwrap_or(path).to_ascii_lowercase();
    if name == ".env" || name.starts_with(".env.") {
        return true;
    }
    name.rsplit_once('.').is_some_and(|(_, ext)| {
        matches!(
            ext,
            "env"
                | "ini"
                | "properties"
                | "conf"
                | "cfg"
                | "cnf"
                | "yml"
                | "yaml"
                | "toml"
                | "json"
        )
    })
}

/// True when the last identifier component of `name` is a password word.
/// Components split on non-alphanumerics and on lower-to-upper case changes.
pub fn is_password_name(name: &str) -> bool {
    let mut last = String::new();
    let mut prev_lower = false;
    for c in name.chars() {
        if !c.is_ascii_alphanumeric() {
            last.clear();
            prev_lower = false;
            continue;
        }
        if c.is_ascii_uppercase() && prev_lower {
            last.clear();
        }
        prev_lower = c.is_ascii_lowercase();
        last.push(c.to_ascii_lowercase());
    }
    matches!(last.as_str(), "password" | "passwd" | "pwd")
}

/// Empty password assignments in `text`, read as a file at `path`.
pub fn empty_passwords(path: &str, text: &str) -> Vec<EmptyPassword> {
    if !is_config_path(path) {
        return Vec::new();
    }
    let lower = path.to_ascii_lowercase();
    let structured = lower.ends_with(".yml")
        || lower.ends_with(".yaml")
        || lower.ends_with(".json")
        || lower.ends_with(".toml");
    let mut out = Vec::new();
    for caps in assignment().captures_iter(text) {
        let (Some(whole), Some(name), Some(op)) = (caps.get(0), caps.get(1), caps.get(2)) else {
            continue;
        };
        let quoted_empty = caps.get(3).is_some();
        // A bare `password:` in YAML opens a mapping, and in JSON or TOML it
        // is not valid, so only an explicit empty string counts there.
        let bare_ok = !structured && op.as_str() == "=";
        if !is_password_name(name.as_str()) || !(quoted_empty || bare_ok) {
            continue;
        }
        out.push(EmptyPassword {
            start: whole.start(),
            end: whole.end(),
        });
    }
    out
}

#[cfg(test)]
mod tests {
    use super::*;

    fn n(path: &str, text: &str) -> usize {
        empty_passwords(path, text).len()
    }

    #[test]
    fn empty_values_in_config_files() {
        assert_eq!(n(".env", "DB_PASSWORD=\n"), 1);
        assert_eq!(n("app.ini", "password = \"\"\n"), 1);
        assert_eq!(n("a.yml", "db:\n  password: ''\n"), 1);
        assert_eq!(n("a.json", "{\n  \"password\": \"\",\n}\n"), 1);
        assert_eq!(n("c.properties", "db.pwd=  # none\n"), 1);
        assert_eq!(n("c.conf", "adminPassword=\n"), 1);
    }

    #[test]
    fn non_empty_template_and_unrelated_names_give_nothing() {
        assert_eq!(n(".env", "PASSWORD=${PASSWORD}\n"), 0);
        assert_eq!(n("a.yml", "password: \"{{ password }}\"\n"), 0);
        assert_eq!(n("a.yml", "password:\n  from: vault\n"), 0, "mapping");
        assert_eq!(n("a.ini", "author =\n"), 0);
        assert_eq!(n("a.ini", "password_file =\n"), 0);
        assert_eq!(n("a.ini", "password = s3cret\n"), 0);
        assert_eq!(n("app.py", "password = \"\"\n"), 0, "not a config file");
    }

    #[test]
    fn component_matching() {
        assert!(is_password_name("DB_PASSWORD"));
        assert!(is_password_name("adminPassword"));
        assert!(is_password_name("passwd"));
        assert!(!is_password_name("passwordLength"));
        assert!(!is_password_name("sandpwdx"));
    }
}
