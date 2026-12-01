//! YAML parsing with located errors: syntax errors, unknown keys and bad
//! values are reported with the line, column and dotted key path.

use std::path::Path;

use serde::de::DeserializeOwned;

use crate::error::{RuleError, RuleErrorKind, untag};

/// Parses `text` as plain YAML, reporting syntax errors (including duplicate
/// keys and several documents) with their location.
pub(crate) fn parse_value(
    text: &str,
    path: &Path,
    line_offset: usize,
) -> Result<serde_yaml_ng::Value, Box<RuleError>> {
    serde_yaml_ng::from_str::<serde_yaml_ng::Value>(text).map_err(|e| {
        let mut err = located(path, RuleErrorKind::InvalidYaml, None, &e, line_offset);
        if let Some(key) = duplicate_key_name(&err.message) {
            err.key = Some(key.to_owned());
        } else if err.line.is_none() {
            err.line = second_document_line(text).map(|l| l + line_offset);
        } else if let Some(line) = err.line {
            // At end of input the parser points one line past the text.
            let last = text.lines().count().max(1) + line_offset;
            if line > last {
                err.line = Some(last);
                err.column = None;
            }
        }
        Box::new(err)
    })
}

/// Deserializes `text` into `T` with the closed schema of `T`. Call
/// [`parse_value`] first so that syntax errors are told apart.
pub(crate) fn parse_typed<T: DeserializeOwned>(
    text: &str,
    path: &Path,
    line_offset: usize,
) -> Result<T, Box<RuleError>> {
    let de = serde_yaml_ng::Deserializer::from_str(text);
    serde_path_to_error::deserialize(de).map_err(|e| {
        let key_path = e.path().to_string();
        let inner = e.into_inner();
        let (tag, msg) = untag(&clean_message(&inner));
        let (kind, key) = if let Some(kind) = tag {
            (kind, non_root(&key_path))
        } else if let Some(name) = field_name(&msg, "unknown field `") {
            (RuleErrorKind::UnknownKey, Some(join_key(&key_path, name)))
        } else if let Some(name) = field_name(&msg, "missing field `") {
            (RuleErrorKind::MissingField, Some(join_key(&key_path, name)))
        } else {
            (RuleErrorKind::InvalidValue, non_root(&key_path))
        };
        let precise = matches!(
            kind,
            RuleErrorKind::UnknownKey | RuleErrorKind::MissingField
        );
        let mut err = located(path, kind, key, &inner, 0);
        // Errors raised while checking a value point at the start of the
        // enclosing mapping; move them to the line of the key itself.
        if !precise
            && let (Some(line), Some(col), Some(key)) = (err.line, err.column, err.key.as_deref())
        {
            err.line = Some(key_line(text, line, col, key));
        }
        err.line = err.line.map(|l| l + line_offset);
        err.message = msg;
        Box::new(err)
    })
}

fn located(
    path: &Path,
    kind: RuleErrorKind,
    key: Option<String>,
    e: &serde_yaml_ng::Error,
    line_offset: usize,
) -> RuleError {
    let loc = e.location();
    RuleError {
        kind,
        path: path.to_path_buf(),
        line: loc.as_ref().map(|l| l.line() + line_offset),
        column: loc.as_ref().map(|l| l.column()),
        key,
        rule_id: None,
        message: clean_message(e),
    }
}

/// serde_yaml_ng writes "<path>: <message> at line N column M"; the key and
/// location have their own fields, so keep only the message.
fn clean_message(e: &serde_yaml_ng::Error) -> String {
    let mut msg = e.to_string();
    if let Some(i) = msg.rfind(" at line ")
        && msg[i..].contains(" column ")
    {
        msg.truncate(i);
    }
    if let Some((prefix, rest)) = msg.split_once(": ")
        && !prefix.is_empty()
        && prefix
            .chars()
            .all(|c| c.is_ascii_alphanumeric() || matches!(c, '_' | '.' | '[' | ']' | '-'))
    {
        return rest.to_owned();
    }
    msg
}

fn duplicate_key_name(msg: &str) -> Option<&str> {
    msg.strip_prefix("duplicate entry with key \"")?
        .strip_suffix('"')
}

fn second_document_line(text: &str) -> Option<usize> {
    let mut seen = false;
    for (i, line) in text.lines().enumerate() {
        let marker = line == "---" || line.starts_with("--- ");
        let content = !line.trim().is_empty() && !line.trim_start().starts_with('#');
        if marker && seen {
            return Some(i + 1);
        }
        seen |= marker || content;
    }
    None
}

fn field_name<'a>(msg: &'a str, prefix: &str) -> Option<&'a str> {
    let rest = msg.strip_prefix(prefix)?;
    rest.find('`').map(|end| &rest[..end])
}

fn non_root(key_path: &str) -> Option<String> {
    (!key_path.is_empty() && key_path != ".").then(|| key_path.to_owned())
}

fn join_key(parent: &str, name: &str) -> String {
    match non_root(parent) {
        Some(p) if p == name || p.ends_with(&format!(".{name}")) => p,
        Some(p) => format!("{p}.{name}"),
        None => name.to_owned(),
    }
}

/// Line of the last key of `key_path` at or after `line`, written at the
/// indentation of `column` (block mapping) or less (key of a flow value).
/// Falls back to `line`.
fn key_line(text: &str, line: usize, column: usize, key_path: &str) -> usize {
    let last = key_path.rsplit('.').next().unwrap_or(key_path);
    let name = last.split('[').next().unwrap_or(last);
    if name.is_empty() {
        return line;
    }
    let indent_max = column.saturating_sub(1);
    for (i, l) in text.lines().enumerate().skip(line.saturating_sub(1)) {
        let trimmed = l.trim_start();
        let indent = l.len() - trimmed.len();
        if indent > indent_max {
            continue;
        }
        let item = trimmed.strip_prefix("- ").unwrap_or(trimmed);
        if [name.to_owned(), format!("\"{name}\""), format!("'{name}'")]
            .iter()
            .any(|k| {
                item.strip_prefix(k.as_str())
                    .is_some_and(|r| r.trim_start().starts_with(':'))
            })
        {
            return i + 1;
        }
        // Left the enclosing mapping.
        if i + 1 > line && indent < indent_max && !trimmed.is_empty() && !trimmed.starts_with('#') {
            break;
        }
    }
    line
}

/// 1-based line of the top-level `key:` in a block-style YAML mapping.
pub(crate) fn top_key_line(text: &str, key: &str) -> Option<usize> {
    text.lines()
        .position(|line| {
            [key.to_owned(), format!("\"{key}\""), format!("'{key}'")]
                .iter()
                .any(|k| {
                    line.strip_prefix(k.as_str())
                        .is_some_and(|r| r.trim_start().starts_with(':'))
                })
        })
        .map(|i| i + 1)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn top_key_line_finds_column_zero_keys_only() {
        let t = "id: a\nexamples:\n  id: nested\n'regex': x\n";
        assert_eq!(top_key_line(t, "id"), Some(1));
        assert_eq!(top_key_line(t, "examples"), Some(2));
        assert_eq!(top_key_line(t, "regex"), Some(4));
        assert_eq!(top_key_line(t, "author"), None);
    }

    #[test]
    fn duplicate_keys_and_documents_are_located() {
        let p = Path::new("r.yml");
        let e = parse_value("id: a\nid: b\n", p, 0).unwrap_err();
        assert_eq!(e.kind, RuleErrorKind::InvalidYaml);
        assert_eq!(e.key.as_deref(), Some("id"));
        let e = parse_value("id: a\n---\nid: b\n", p, 0).unwrap_err();
        assert_eq!(e.line, Some(2), "{e}");
    }
}
