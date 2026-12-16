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
//!
//! [`is_not_a_default_credential`] drops candidates of the two YAML
//! default-credential rules whose matched text is not a literal credential:
//! identifiers and UI labels for `default-password`, and stylesheet
//! selectors, `chown` owners, IAM-style `user:<email>` members and prose in
//! docs for `default-pair`.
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

/// Rule ID of the YAML rule for a password setting with a weak value.
pub const DEFAULT_PASSWORD_RULE: &str = "secrets.weak-credential.default-password";
/// Rule ID of the YAML rule for a default `user:password` pair.
pub const DEFAULT_PAIR_RULE: &str = "secrets.weak-credential.default-pair";

fn extension(path: &str) -> String {
    let name = path.rsplit('/').next().unwrap_or(path);
    name.rsplit_once('.')
        .map(|(_, e)| e.to_ascii_lowercase())
        .unwrap_or_default()
}

/// Programming-language source, where an unquoted value is an identifier or
/// expression. Shell, config and docs are not here: there `PASSWORD=admin`
/// is a literal.
fn is_code_path(path: &str) -> bool {
    matches!(
        extension(path).as_str(),
        "ts" | "tsx" | "mts" | "cts" | "js" | "jsx" | "mjs" | "cjs" | "vue" | "svelte"
            | "go" | "py" | "rb" | "java" | "kt" | "kts" | "scala" | "groovy" | "cs"
            | "rs" | "swift" | "php" | "c" | "h" | "cc" | "cpp" | "hpp" | "m" | "dart"
            | "lua" | "ex" | "exs"
    )
}

fn is_stylesheet_path(path: &str) -> bool {
    matches!(extension(path).as_str(), "css" | "scss" | "sass" | "less" | "styl")
}

fn is_docs_path(path: &str) -> bool {
    matches!(extension(path).as_str(), "md" | "mdx" | "markdown" | "rst" | "adoc")
}

/// True when `pos` is inside a string literal that opened earlier on the same
/// line: an odd count of `"`, `'` or `` ` `` before it.
fn inside_string(text: &str, line_start: usize, pos: usize) -> bool {
    let before = &text.as_bytes()[line_start..pos];
    [b'"', b'\'', b'`']
        .iter()
        .any(|q| before.iter().filter(|b| *b == q).count() % 2 == 1)
}

/// True when a candidate of [`DEFAULT_PASSWORD_RULE`] or [`DEFAULT_PAIR_RULE`]
/// is not a literal credential, so no Finding is reported. Other rules always
/// give `false`. `match_start` and `value_start..value_end` are byte offsets
/// into `text` from the rule's match.
pub fn is_not_a_default_credential(
    rule_id: &str,
    path: &str,
    text: &str,
    match_start: usize,
    value_start: usize,
    value_end: usize,
) -> bool {
    let bytes = text.as_bytes();
    let Some(value) = text.get(value_start..value_end) else {
        return false;
    };
    let line_start = text[..value_start].rfind('\n').map_or(0, |i| i + 1);
    match rule_id {
        DEFAULT_PASSWORD_RULE => {
            // UI label: `"password": "Password"`. A password word with a
            // capital letter is how labels are written; a lowercase
            // `password = "password"` is still the classic weak default.
            let word = value.to_ascii_lowercase();
            if matches!(word.as_str(), "password" | "passwd" | "pwd")
                && value.bytes().any(|b| b.is_ascii_uppercase())
            {
                return true;
            }
            // Identifier in source code: `{ password: password }`,
            // `Password: password`. A value with no quote before it is a
            // variable there, unless the whole setting sits in a string
            // literal such as `"host=db;password=admin"`.
            let quoted = value_start > 0 && matches!(bytes[value_start - 1], b'"' | b'\'' | b'`');
            !quoted
                && is_code_path(path)
                && !inside_string(text, line_start, match_start.max(line_start))
        }
        DEFAULT_PAIR_RULE => {
            // CSS selectors such as `:root:root[data-theme]` are not pairs.
            if is_stylesheet_path(path) {
                return true;
            }
            // Prose and examples in docs (rule docs: "a pair such as
            // admin:admin"). Docs do not hold live credentials.
            if is_docs_path(path) {
                return true;
            }
            // Start of the user part: the word before the `:` at value_start.
            let colon = value_start.saturating_sub(1);
            // ASCII alphanumerics are never inside a multi-byte character,
            // so this is a char boundary.
            let mut user_start = colon.max(line_start);
            while user_start > line_start && bytes[user_start - 1].is_ascii_alphanumeric() {
                user_start -= 1;
            }
            let prefix = &text[line_start..user_start];
            // `user:<email>` is an IAM or ACL member (`user:admin@example.com`),
            // not a password. A URL authority `scheme://admin:admin@host`
            // keeps its finding.
            if bytes.get(value_end) == Some(&b'@') && !prefix.ends_with("://") {
                return true;
            }
            // `chown root:root f`, `chgrp`, `COPY --chown=root:root`: owner
            // and group, not a credential. `-u`/`--user` is not dropped,
            // because `curl -u root:password` is a credential.
            if prefix.ends_with("--chown=") || prefix.ends_with("--chown ") {
                return true;
            }
            let cmd = prefix
                .split_whitespace()
                .rev()
                .find(|t| !t.starts_with('-'))
                .map(|t| t.rsplit('/').next().unwrap_or(t));
            matches!(cmd, Some("chown" | "chgrp"))
        }
        _ => false,
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    // Examples for each filter run through the real rules in
    // `tests/engine.rs` (`default_password_*`, `default_pair_*`).
    #[test]
    fn other_rules_are_never_dropped() {
        assert!(!is_not_a_default_credential("secrets.aws.access-key-id", "a.css", "x", 0, 0, 1));
    }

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
