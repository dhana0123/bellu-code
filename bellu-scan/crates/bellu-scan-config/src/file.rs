//! The `.bellu-scan.yml` closed schema and its loader (Requirement 5.1, 5.4,
//! 5.13, 5.14).

use std::collections::BTreeSet;
use std::num::{NonZeroU32, NonZeroU64};
use std::path::{Path, PathBuf};

use bellu_scan_finding::{Engine, Severity};
use serde::{Deserialize, Deserializer};

use crate::error::{ConfigError, ConfigErrorKind};
use crate::secret::Secret;
use crate::settings::CrossEngine;
use crate::units::{ByteSize, ConfigDuration};

/// File name of the project Config_File in the Target root.
pub const CONFIG_FILE_NAME: &str = ".bellu-scan.yml";

/// One parsed config file. Every field is optional: `None` means the file
/// does not set the option, so a lower layer or the default applies.
///
/// Unknown keys are errors at every level (`deny_unknown_fields`).
#[derive(Debug, Clone, Default, PartialEq, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct ConfigFile {
    #[serde(default, deserialize_with = "de_engines")]
    pub engines: Option<BTreeSet<Engine>>,
    pub severity: Option<Severity>,
    pub include: Option<Vec<String>>,
    pub exclude: Option<Vec<String>>,
    pub include_dirs: Option<Vec<String>>,
    /// Scan test and demo code too (tests, fixtures, mocks, examples,
    /// benchmarks). Off by default.
    pub include_tests: Option<bool>,
    pub rules: Option<RulesSection>,
    pub limits: Option<LimitsSection>,
    pub cache: Option<CacheSection>,
    pub vuln: Option<VulnSection>,
    /// [S] Parsed and validated only; no Engine reads it yet.
    pub licenses: Option<LicensesSection>,
}

#[derive(Debug, Clone, Default, PartialEq, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct RulesSection {
    /// Extra rule directory. A relative path is resolved against the
    /// directory that holds the config file.
    pub dir: Option<PathBuf>,
    pub enable: Option<Vec<String>>,
    pub disable: Option<Vec<String>>,
}

#[derive(Debug, Clone, Default, PartialEq, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct LimitsSection {
    pub file_size: Option<ByteSize>,
    pub file_count: Option<NonZeroU64>,
    pub taint_depth: Option<NonZeroU32>,
    pub taint_budget: Option<ConfigDuration>,
    pub regex_budget: Option<ConfigDuration>,
    pub rego_budget: Option<ConfigDuration>,
    pub cross_file_budget: Option<ConfigDuration>,
    pub cross_file_engine: Option<CrossEngine>,
}

#[derive(Debug, Clone, Default, PartialEq, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct CacheSection {
    /// `~` expands to the home directory; a relative path is resolved
    /// against the directory that holds the config file.
    pub dir: Option<PathBuf>,
}

#[derive(Debug, Clone, Default, PartialEq, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct VulnSection {
    /// An empty string counts as not set.
    #[serde(default, deserialize_with = "de_url")]
    pub bskg_url: Option<String>,
    /// An empty string counts as not set.
    #[serde(default, deserialize_with = "de_secret")]
    pub bskg_key: Option<Secret>,
    pub cache_ttl: Option<ConfigDuration>,
    pub cache_max_mb: Option<NonZeroU64>,
    pub osv_fallback: Option<bool>,
    /// Opt-in: use expired Advisory_Cache entries when no source answers.
    pub serve_stale: Option<bool>,
}

#[derive(Debug, Clone, Default, PartialEq, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct LicensesSection {
    pub allow: Option<Vec<String>>,
    pub deny: Option<Vec<String>>,
}

impl ConfigFile {
    /// Reads and parses `path`. Relative paths and `~` in `rules.dir` and
    /// `cache.dir` are resolved against the file's directory and `home`.
    pub fn load(path: &Path, home: Option<&Path>) -> Result<Self, ConfigError> {
        let text = std::fs::read_to_string(path).map_err(|e| ConfigError::io(path, &e))?;
        Self::parse(&text, path, home)
    }

    /// Like [`ConfigFile::load`], but a missing file gives `Ok(None)`.
    pub fn load_optional(path: &Path, home: Option<&Path>) -> Result<Option<Self>, ConfigError> {
        match std::fs::read_to_string(path) {
            Ok(text) => Self::parse(&text, path, home).map(Some),
            Err(e) if e.kind() == std::io::ErrorKind::NotFound => Ok(None),
            Err(e) => Err(ConfigError::io(path, &e)),
        }
    }

    /// Parses config text. `path` is used for error messages and as the base
    /// for relative paths. An empty or comment-only file sets nothing.
    pub fn parse(text: &str, path: &Path, home: Option<&Path>) -> Result<Self, ConfigError> {
        // First pass: plain YAML, so syntax errors are told apart from schema
        // errors (serde_yaml_ng gives both the same error type).
        if let Err(e) = serde_yaml_ng::from_str::<serde_yaml_ng::Value>(text) {
            let mut err = yaml_error(path, ConfigErrorKind::InvalidYaml, None, &e);
            if let Some(key) = duplicate_key_name(&err.message) {
                // The parser points at the start of the mapping; point at
                // the repeated key instead.
                if let Some(line) = err.line.and_then(|l| duplicate_line(text, l, key)) {
                    err.line = Some(line);
                    err.column = None;
                }
                err.key = Some(key.to_owned());
            } else if let Some(line) = err.line {
                // At end of input the parser points one line past the last
                // line; report the last line, where the user must look.
                let last = text.lines().count().max(1);
                if line > last {
                    err.line = Some(last);
                    err.column = None;
                }
            } else {
                // "more than one document" has no position; point at the
                // marker that starts the second document.
                err.line = second_document_line(text);
            }
            return Err(err);
        }
        let de = serde_yaml_ng::Deserializer::from_str(text);
        let parsed: Option<ConfigFile> = serde_path_to_error::deserialize(de).map_err(|e| {
            let key_path = e.path().to_string();
            let inner = e.into_inner();
            let msg = clean_message(&inner);
            let (kind, key) = match unknown_field_name(&msg) {
                Some(name) => (ConfigErrorKind::UnknownKey, Some(join_key(&key_path, name))),
                None => (ConfigErrorKind::InvalidValue, non_root(&key_path)),
            };
            yaml_error(path, kind, key, &inner)
        })?;
        let mut file = parsed.unwrap_or_default();
        let base = path.parent().unwrap_or(Path::new(""));
        if let Some(dir) = file.rules.as_mut().and_then(|r| r.dir.as_mut()) {
            *dir = resolve_path(dir, base, home);
        }
        if let Some(dir) = file.cache.as_mut().and_then(|c| c.dir.as_mut()) {
            *dir = resolve_path(dir, base, home);
        }
        Ok(file)
    }

    /// Returns `self` with every option that `over` sets replaced by the
    /// value from `over`. Lists are replaced, not merged.
    pub fn overlay(self, over: ConfigFile) -> ConfigFile {
        ConfigFile {
            engines: over.engines.or(self.engines),
            severity: over.severity.or(self.severity),
            include: over.include.or(self.include),
            exclude: over.exclude.or(self.exclude),
            include_dirs: over.include_dirs.or(self.include_dirs),
            include_tests: over.include_tests.or(self.include_tests),
            rules: merge_section(self.rules, over.rules, |a, b| RulesSection {
                dir: b.dir.or(a.dir),
                enable: b.enable.or(a.enable),
                disable: b.disable.or(a.disable),
            }),
            limits: merge_section(self.limits, over.limits, |a, b| LimitsSection {
                file_size: b.file_size.or(a.file_size),
                file_count: b.file_count.or(a.file_count),
                taint_depth: b.taint_depth.or(a.taint_depth),
                taint_budget: b.taint_budget.or(a.taint_budget),
                cross_file_budget: b.cross_file_budget.or(a.cross_file_budget),
                cross_file_engine: b.cross_file_engine.or(a.cross_file_engine),
                regex_budget: b.regex_budget.or(a.regex_budget),
                rego_budget: b.rego_budget.or(a.rego_budget),
            }),
            cache: merge_section(self.cache, over.cache, |a, b| CacheSection {
                dir: b.dir.or(a.dir),
            }),
            vuln: merge_section(self.vuln, over.vuln, |a, b| VulnSection {
                bskg_url: b.bskg_url.or(a.bskg_url),
                bskg_key: b.bskg_key.or(a.bskg_key),
                cache_ttl: b.cache_ttl.or(a.cache_ttl),
                cache_max_mb: b.cache_max_mb.or(a.cache_max_mb),
                osv_fallback: b.osv_fallback.or(a.osv_fallback),
                serve_stale: b.serve_stale.or(a.serve_stale),
            }),
            licenses: merge_section(self.licenses, over.licenses, |a, b| LicensesSection {
                allow: b.allow.or(a.allow),
                deny: b.deny.or(a.deny),
            }),
        }
    }
}

/// `~/.config/bellu-scan/config.yml` [S].
pub fn user_config_path(home: &Path) -> PathBuf {
    home.join(".config").join("bellu-scan").join("config.yml")
}

/// Loads the user config (if `home` is known and the file exists) and then
/// the project Config_File in `target_root` (if it exists), and returns the
/// project file laid over the user file (Requirement 5.13).
pub fn load_config_layers(
    target_root: &Path,
    home: Option<&Path>,
) -> Result<ConfigFile, ConfigError> {
    let user = match home {
        Some(h) => ConfigFile::load_optional(&user_config_path(h), home)?,
        None => None,
    };
    let project = ConfigFile::load_optional(&target_root.join(CONFIG_FILE_NAME), home)?;
    Ok(user
        .unwrap_or_default()
        .overlay(project.unwrap_or_default()))
}

fn merge_section<T: Default>(
    low: Option<T>,
    high: Option<T>,
    f: impl FnOnce(T, T) -> T,
) -> Option<T> {
    match (low, high) {
        (None, None) => None,
        (Some(a), None) => Some(a),
        (None, Some(b)) => Some(b),
        (Some(a), Some(b)) => Some(f(a, b)),
    }
}

fn yaml_error(
    path: &Path,
    kind: ConfigErrorKind,
    key: Option<String>,
    e: &serde_yaml_ng::Error,
) -> ConfigError {
    let loc = e.location();
    ConfigError {
        kind,
        path: path.to_path_buf(),
        line: loc.as_ref().map(|l| l.line()),
        column: loc.as_ref().map(|l| l.column()),
        key,
        message: clean_message(e),
    }
}

/// serde_yaml_ng writes "<path>: <message> at line N column M". The key and
/// location are reported in their own fields, so keep only the message.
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

/// Extracts `k` from `duplicate entry with key "k"`.
fn duplicate_key_name(msg: &str) -> Option<&str> {
    let rest = msg.strip_prefix("duplicate entry with key \"")?;
    rest.strip_suffix('"')
}

/// Line (1-based) of the second `key:` at the indentation of the first one,
/// searching from `from_line` (the start of the mapping).
fn duplicate_line(text: &str, from_line: usize, key: &str) -> Option<usize> {
    let mut indent = None;
    for (i, line) in text.lines().enumerate().skip(from_line.saturating_sub(1)) {
        let trimmed = line.trim_start();
        let this_indent = line.len() - trimmed.len();
        let trimmed = trimmed.strip_prefix("- ").unwrap_or(trimmed);
        let is_key = [key.to_owned(), format!("\"{key}\""), format!("'{key}'")]
            .iter()
            .any(|k| {
                trimmed
                    .strip_prefix(k.as_str())
                    .is_some_and(|r| r.trim_start().starts_with(':'))
            });
        if !is_key {
            continue;
        }
        match indent {
            None => indent = Some(this_indent),
            Some(n) if n == this_indent => return Some(i + 1),
            Some(_) => {}
        }
    }
    None
}

/// Line (1-based) of the `---` marker that starts the second document.
fn second_document_line(text: &str) -> Option<usize> {
    let mut seen_document = false;
    for (i, line) in text.lines().enumerate() {
        let is_marker = line == "---" || line.starts_with("--- ") || line.starts_with("---\t");
        let is_content = !line.trim().is_empty()
            && !line.trim_start().starts_with('#')
            && !line.starts_with('%');
        if is_marker && seen_document {
            return Some(i + 1);
        }
        if is_marker || is_content {
            seen_document = true;
        }
    }
    None
}

/// Extracts `foo` from serde's "unknown field `foo`, expected ..." message.
fn unknown_field_name(msg: &str) -> Option<&str> {
    let rest = msg.strip_prefix("unknown field `")?;
    rest.find('`').map(|end| &rest[..end])
}

fn non_root(key_path: &str) -> Option<String> {
    (!key_path.is_empty() && key_path != ".").then(|| key_path.to_owned())
}

fn join_key(parent: &str, name: &str) -> String {
    match non_root(parent) {
        // For an unknown field serde_path_to_error already ends the path
        // with the field name.
        Some(p) if p == name || p.ends_with(&format!(".{name}")) => p,
        Some(p) => format!("{p}.{name}"),
        None => name.to_owned(),
    }
}

fn resolve_path(p: &Path, base: &Path, home: Option<&Path>) -> PathBuf {
    if let (Some(home), Ok(rest)) = (home, p.strip_prefix("~")) {
        return home.join(rest);
    }
    if p.is_absolute() || p.starts_with("~") {
        p.to_path_buf()
    } else {
        base.join(p)
    }
}

fn de_engines<'de, D: Deserializer<'de>>(d: D) -> Result<Option<BTreeSet<Engine>>, D::Error> {
    let list: Vec<Engine> = Vec::deserialize(d)?;
    if list.is_empty() {
        return Err(serde::de::Error::custom("must name at least one engine"));
    }
    Ok(Some(list.into_iter().collect()))
}

fn de_url<'de, D: Deserializer<'de>>(d: D) -> Result<Option<String>, D::Error> {
    let s = String::deserialize(d)?;
    if s.is_empty() {
        return Ok(None);
    }
    check_bskg_url(&s)
        .map(Some)
        .map_err(serde::de::Error::custom)
}

fn de_secret<'de, D: Deserializer<'de>>(d: D) -> Result<Option<Secret>, D::Error> {
    let s = Secret::deserialize(d)?;
    Ok((!s.is_empty()).then_some(s))
}

/// Accepts `https://<host>...`, and `http://` only for loopback hosts, so
/// the API key is never sent in clear text over the network.
pub(crate) fn check_bskg_url(s: &str) -> Result<String, String> {
    if s.chars().any(char::is_whitespace) {
        return Err(format!("invalid URL `{s}`: contains whitespace"));
    }
    let (scheme, rest) = s
        .split_once("://")
        .ok_or_else(|| format!("invalid URL `{s}`: expected https://<host>[/path]"))?;
    let host_port = rest.split(['/', '?', '#']).next().unwrap_or("");
    if host_port.is_empty() || host_port.contains('@') {
        return Err(format!(
            "invalid URL `{s}`: expected https://<host>[/path] without user info"
        ));
    }
    let host = if host_port.starts_with('[') {
        host_port.split(']').next().map(|h| &h[1..]).unwrap_or("")
    } else {
        host_port.split(':').next().unwrap_or("")
    };
    match scheme {
        "https" => Ok(s.to_owned()),
        "http" if matches!(host, "localhost" | "127.0.0.1" | "::1") => Ok(s.to_owned()),
        "http" => Err(format!(
            "invalid URL `{s}`: http:// is allowed only for localhost; use https://"
        )),
        _ => Err(format!("invalid URL `{s}`: scheme must be https")),
    }
}
