//! Fully resolved settings and the precedence rules
//! defaults < user config [S] < project Config_File < env < flags
//! (Requirement 5.1–5.3, 5.13, 14.2, 14.17).

use std::collections::BTreeSet;
use std::path::{Path, PathBuf};
use std::time::Duration;

use bellu_scan_finding::{Engine, Severity};

use crate::error::EnvError;
use crate::file::{ConfigFile, check_bskg_url};
use crate::secret::Secret;
use crate::units::ConfigDuration;

pub const ENV_BSKG_KEY: &str = "BELLU_SCAN_BSKG_KEY";
pub const ENV_BSKG_URL: &str = "BELLU_SCAN_BSKG_URL";
pub const ENV_OFFLINE: &str = "BELLU_SCAN_OFFLINE";
pub const ENV_PROXY_UNIX: &str = "BELLU_SCAN_PROXY_UNIX";
pub const ENV_CROSS_FILE_BUDGET: &str = "BELLU_SCAN_CROSS_FILE_BUDGET";
pub const ENV_CROSS_FILE_ENGINE: &str = "BELLU_SCAN_CROSS_FILE_ENGINE";

/// The Engines that run when neither `--engines` nor the Config_File names
/// any (Requirement 1.1).
pub const DEFAULT_ENGINES: [Engine; 7] = [
    Engine::Ai,
    Engine::Code,
    Engine::Crypto,
    Engine::Iac,
    Engine::Sbom,
    Engine::Secrets,
    Engine::Vuln,
];

/// Every option with its final value.
#[derive(Debug, Clone, PartialEq)]
pub struct Settings {
    pub engines: BTreeSet<Engine>,
    /// Report threshold (`--severity`, `severity`).
    pub severity: Severity,
    pub include: Vec<String>,
    pub exclude: Vec<String>,
    pub include_dirs: Vec<String>,
    /// Scan test and demo code (`--include-tests`, `include_tests`). When
    /// false, the default, the Walker skips test directories and test files.
    pub include_tests: bool,
    pub rules: RuleSettings,
    pub limits: Limits,
    pub cache_dir: PathBuf,
    pub vuln: VulnSettings,
    pub licenses: LicenseSettings,
    /// No network calls (`--offline` or `BELLU_SCAN_OFFLINE`).
    pub offline: bool,
    /// Unix socket of the egress proxy (`BELLU_SCAN_PROXY_UNIX`).
    pub proxy_unix: Option<PathBuf>,
}

#[derive(Debug, Clone, Default, PartialEq)]
pub struct RuleSettings {
    pub dir: Option<PathBuf>,
    /// Run only these rule IDs; empty means all.
    pub enable: Vec<String>,
    pub disable: Vec<String>,
}

#[derive(Debug, Clone, PartialEq)]
pub struct Limits {
    pub file_size: u64,
    pub file_count: u64,
    pub taint_depth: u32,
    pub taint_budget: Duration,
    pub regex_budget: Duration,
    pub rego_budget: Duration,
    /// Optional wall-clock limit of the cross-file analysis
    /// (`limits.cross_file_budget`). `None`, the default, means no limit: the
    /// analysis always runs to completion, so no cross-file flow is skipped.
    pub cross_file_budget: Option<Duration>,
    /// Which cross-file engine runs (`limits.cross_file_engine`).
    pub cross_file_engine: CrossEngine,
}

/// The cross-file taint engine (`limits.cross_file_engine`).
#[derive(Debug, Clone, Copy, Default, PartialEq, Eq, serde::Deserialize)]
#[serde(rename_all = "lowercase")]
pub enum CrossEngine {
    /// Function summaries computed once, bottom-up over the call graph.
    #[default]
    Summaries,
    /// The previous engine: whole-file Rounds (Reference_Mode).
    Reference,
}

impl CrossEngine {
    /// Parses a flag or environment value. The error names the setting and
    /// the allowed values.
    pub fn parse(v: &str) -> Result<Self, String> {
        match v {
            "summaries" => Ok(CrossEngine::Summaries),
            "reference" => Ok(CrossEngine::Reference),
            _ => Err(format!(
                "limits.cross_file_engine: invalid value `{v}`: expected summaries or reference"
            )),
        }
    }
}

#[derive(Debug, Clone, PartialEq)]
pub struct VulnSettings {
    pub bskg_url: Option<String>,
    pub bskg_key: Option<Secret>,
    pub cache_ttl: Duration,
    pub cache_max_mb: u64,
    pub osv_fallback: bool,
    /// `vuln.serve_stale`: when no source answers for a purl (and in
    /// offline runs), use its expired Advisory_Cache entry with a warning.
    /// Off by default; never on unless the Config_File says so.
    pub serve_stale: bool,
}

#[derive(Debug, Clone, Default, PartialEq)]
pub struct LicenseSettings {
    pub allow: Vec<String>,
    pub deny: Vec<String>,
}

/// Values from command-line flags; `None` means the flag was not passed.
/// The CLI task fills this from clap.
#[derive(Debug, Clone, Default, PartialEq)]
pub struct CliOverrides {
    /// `--engines`
    pub engines: Option<BTreeSet<Engine>>,
    /// `--severity`
    pub severity: Option<Severity>,
    /// `--rules`
    pub rules_enable: Option<Vec<String>>,
    /// `--exclude-rules`
    pub rules_disable: Option<Vec<String>>,
    /// `--rules-dir`
    pub rules_dir: Option<PathBuf>,
    /// `--include-tests` (`Some(true)` when passed)
    pub include_tests: Option<bool>,
    /// `--offline` (`Some(true)` when passed)
    pub offline: Option<bool>,
    /// `--no-osv-fallback` (`Some(false)` when passed)
    pub osv_fallback: Option<bool>,
    /// `--cross-file-budget`
    pub cross_file_budget: Option<Duration>,
    /// `--cross-file-engine`
    pub cross_file_engine: Option<CrossEngine>,
}

/// Values from the `BELLU_SCAN_*` environment variables. An empty variable
/// counts as not set.
#[derive(Debug, Clone, Default, PartialEq)]
pub struct EnvOverrides {
    pub bskg_key: Option<Secret>,
    pub bskg_url: Option<String>,
    pub offline: Option<bool>,
    pub proxy_unix: Option<PathBuf>,
    pub cross_file_budget: Option<Duration>,
    pub cross_file_engine: Option<CrossEngine>,
}

impl EnvOverrides {
    /// Reads the variables through `lookup` (tests pass a map; the CLI
    /// passes [`EnvOverrides::from_process_env`]).
    pub fn from_lookup(lookup: impl Fn(&str) -> Option<String>) -> Result<Self, EnvError> {
        let get = |var: &str| lookup(var).filter(|v| !v.is_empty());
        let bskg_url = match get(ENV_BSKG_URL) {
            Some(v) => Some(check_bskg_url(&v).map_err(|message| EnvError {
                var: ENV_BSKG_URL,
                message,
            })?),
            None => None,
        };
        let offline = match get(ENV_OFFLINE) {
            None => None,
            Some(v) if v == "1" || v.eq_ignore_ascii_case("true") => Some(true),
            Some(v) if v == "0" || v.eq_ignore_ascii_case("false") => Some(false),
            Some(v) => {
                return Err(EnvError {
                    var: ENV_OFFLINE,
                    message: format!("invalid value `{v}`: expected 1, true, 0 or false"),
                });
            }
        };
        let proxy_unix = match get(ENV_PROXY_UNIX) {
            Some(v) if Path::new(&v).is_absolute() => Some(PathBuf::from(v)),
            Some(v) => {
                return Err(EnvError {
                    var: ENV_PROXY_UNIX,
                    message: format!("invalid value `{v}`: expected an absolute socket path"),
                });
            }
            None => None,
        };
        let cross_file_budget = match get(ENV_CROSS_FILE_BUDGET) {
            Some(v) => Some(
                ConfigDuration::parse(&v)
                    .map_err(|message| EnvError {
                        var: ENV_CROSS_FILE_BUDGET,
                        message: format!("limits.cross_file_budget: {message}"),
                    })?
                    .0,
            ),
            None => None,
        };
        let cross_file_engine = match get(ENV_CROSS_FILE_ENGINE) {
            Some(v) => Some(CrossEngine::parse(&v).map_err(|message| EnvError {
                var: ENV_CROSS_FILE_ENGINE,
                message,
            })?),
            None => None,
        };
        Ok(EnvOverrides {
            bskg_key: get(ENV_BSKG_KEY).map(Secret::new),
            bskg_url,
            offline,
            proxy_unix,
            cross_file_budget,
            cross_file_engine,
        })
    }

    pub fn from_process_env() -> Result<Self, EnvError> {
        Self::from_lookup(|k| std::env::var(k).ok())
    }
}

impl Settings {
    /// The documented defaults. `home` is used for the cache directory
    /// `~/.cache/bellu-scan`; without a home directory the cache goes to
    /// `<temp>/bellu-scan`.
    pub fn defaults(home: Option<&Path>) -> Settings {
        let cache_dir = match home {
            Some(h) => h.join(".cache").join("bellu-scan"),
            None => std::env::temp_dir().join("bellu-scan"),
        };
        Settings {
            engines: DEFAULT_ENGINES.into_iter().collect(),
            severity: Severity::Info,
            include: Vec::new(),
            exclude: Vec::new(),
            include_dirs: Vec::new(),
            include_tests: false,
            rules: RuleSettings::default(),
            limits: Limits {
                file_size: 2 * 1024 * 1024,
                file_count: 200_000,
                taint_depth: 5,
                taint_budget: Duration::from_secs(5),
                regex_budget: Duration::from_secs(1),
                rego_budget: Duration::from_secs(5),
                cross_file_budget: None,
                cross_file_engine: CrossEngine::Summaries,
            },
            cache_dir,
            vuln: VulnSettings {
                bskg_url: None,
                bskg_key: None,
                cache_ttl: Duration::from_secs(24 * 3600),
                cache_max_mb: 100,
                osv_fallback: true,
                serve_stale: false,
            },
            licenses: LicenseSettings::default(),
            offline: false,
            proxy_unix: None,
        }
    }

    /// Applies, from lowest to highest priority: `defaults`, `file` (the user
    /// config with the project Config_File already laid over it, see
    /// [`crate::load_config_layers`]), `env`, `flags`.
    pub fn resolve(
        defaults: Settings,
        file: &ConfigFile,
        env: &EnvOverrides,
        flags: &CliOverrides,
    ) -> Settings {
        let mut s = defaults;
        let f = file.clone();

        set(&mut s.engines, f.engines);
        set(&mut s.severity, f.severity);
        set(&mut s.include, f.include);
        set(&mut s.exclude, f.exclude);
        set(&mut s.include_dirs, f.include_dirs);
        set(&mut s.include_tests, f.include_tests);
        if let Some(r) = f.rules {
            set_opt(&mut s.rules.dir, r.dir);
            set(&mut s.rules.enable, r.enable);
            set(&mut s.rules.disable, r.disable);
        }
        if let Some(l) = f.limits {
            set(&mut s.limits.file_size, l.file_size.map(|v| v.0));
            set(&mut s.limits.file_count, l.file_count.map(|v| v.get()));
            set(&mut s.limits.taint_depth, l.taint_depth.map(|v| v.get()));
            set(&mut s.limits.taint_budget, l.taint_budget.map(|v| v.0));
            set(&mut s.limits.regex_budget, l.regex_budget.map(|v| v.0));
            set(&mut s.limits.rego_budget, l.rego_budget.map(|v| v.0));
            set(
                &mut s.limits.cross_file_budget,
                l.cross_file_budget.map(|v| Some(v.0)),
            );
            set(&mut s.limits.cross_file_engine, l.cross_file_engine);
        }
        if let Some(c) = f.cache {
            set(&mut s.cache_dir, c.dir);
        }
        if let Some(v) = f.vuln {
            set_opt(&mut s.vuln.bskg_url, v.bskg_url);
            set_opt(&mut s.vuln.bskg_key, v.bskg_key);
            set(&mut s.vuln.cache_ttl, v.cache_ttl.map(|d| d.0));
            set(&mut s.vuln.cache_max_mb, v.cache_max_mb.map(|n| n.get()));
            set(&mut s.vuln.osv_fallback, v.osv_fallback);
            set(&mut s.vuln.serve_stale, v.serve_stale);
        }
        if let Some(l) = f.licenses {
            set(&mut s.licenses.allow, l.allow);
            set(&mut s.licenses.deny, l.deny);
        }

        set_opt(&mut s.vuln.bskg_key, env.bskg_key.clone());
        set_opt(&mut s.vuln.bskg_url, env.bskg_url.clone());
        set(&mut s.offline, env.offline);
        set_opt(&mut s.proxy_unix, env.proxy_unix.clone());
        set(
            &mut s.limits.cross_file_budget,
            env.cross_file_budget.map(Some),
        );
        set(&mut s.limits.cross_file_engine, env.cross_file_engine);

        set(&mut s.engines, flags.engines.clone());
        set(&mut s.severity, flags.severity);
        set(&mut s.rules.enable, flags.rules_enable.clone());
        set(&mut s.rules.disable, flags.rules_disable.clone());
        set_opt(&mut s.rules.dir, flags.rules_dir.clone());
        set(&mut s.offline, flags.offline);
        set(&mut s.include_tests, flags.include_tests);
        set(&mut s.vuln.osv_fallback, flags.osv_fallback);
        set(
            &mut s.limits.cross_file_budget,
            flags.cross_file_budget.map(Some),
        );
        set(&mut s.limits.cross_file_engine, flags.cross_file_engine);
        s
    }
}

fn set<T>(slot: &mut T, value: Option<T>) {
    if let Some(v) = value {
        *slot = v;
    }
}

fn set_opt<T>(slot: &mut Option<T>, value: Option<T>) {
    if value.is_some() {
        *slot = value;
    }
}
