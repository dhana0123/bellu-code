//! `bellu-scan-config`: Config file, ignore file and inline suppression handling for bellu-scan.
//!
//! Settings come from four layers, lowest priority first: built-in defaults,
//! `~/.config/bellu-scan/config.yml` [S], the project `.bellu-scan.yml`, the
//! `BELLU_SCAN_*` environment variables, and command-line flags. Load the
//! files with [`load_config_layers`], read the environment with
//! [`EnvOverrides::from_process_env`], and combine everything with
//! [`Settings::resolve`].
//!
//! The Ignore_File `.bellu-scan-ignore` is read with [`load_ignore_file`],
//! source comments with [`scan_inline_suppressions`], and both are applied
//! to Findings with [`apply_suppressions`].

mod date;
mod error;
mod file;
mod ignore_file;
mod inline;
mod secret;
mod settings;
mod suppress;
mod units;

pub use date::IgnoreDate;
pub use error::{ConfigError, ConfigErrorKind, EnvError};
pub use file::{
    CONFIG_FILE_NAME, CacheSection, ConfigFile, LicensesSection, LimitsSection, RulesSection,
    VulnSection, load_config_layers, user_config_path,
};
pub use ignore_file::{
    EntryError, IGNORE_FILE_NAME, IgnoreEntry, IgnoreErrorKind, IgnoreFile, IgnoreFileError,
    PathGlob, StableIdEntry, VulnIgnore, load_ignore_file, parse_ignore_entries,
    print_ignore_entries,
};
pub use inline::{
    INLINE_MARKER, InlineSuppression, InlineSuppressions, find_inline, scan_inline_suppressions,
};
pub use secret::{REDACTED, Secret};
pub use settings::{
    CliOverrides, CrossEngine, DEFAULT_ENGINES, ENV_BSKG_KEY, ENV_BSKG_URL, ENV_CROSS_FILE_BUDGET,
    ENV_CROSS_FILE_ENGINE, ENV_OFFLINE, ENV_PROXY_UNIX, EnvOverrides, LicenseSettings, Limits,
    RuleSettings, Settings, VulnSettings,
};
pub use suppress::{InlineIndex, SuppressionOutcome, TAG_IGNORE_EXPIRED, apply_suppressions};
pub use units::{ByteSize, ConfigDuration};
