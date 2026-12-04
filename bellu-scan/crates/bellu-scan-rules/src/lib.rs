//! `bellu-scan-rules`: rule formats, rule metadata and the embedded Rule_Pack.
//!
//! - Bellu YAML rules: [`SecretsRule`] and [`SastRule`] (pattern or taint),
//!   closed schemas (`deny_unknown_fields`) checked while parsing, so every
//!   problem is a [`RuleError`] with file, line, key and rule ID.
//! - [`FrameworkModel`]: sources, sinks and sanitizers of a web framework, added
//!   to taint rules that list the framework.
//! - Rego rules: only the `# METADATA` block is read ([`parse_rego`]); the
//!   IaC_Engine compiles and evaluates the policy.
//! - [`RulePack`]: built-in rules from `bellu-scan/rules/` (embedded by
//!   `build.rs`) plus a user rule directory, with globally unique IDs and
//!   provenance (`author`, `source: bellu-code-team`) checks.
//! - [`Selection`]: which rules run, by ID, tag, Engine and language.
//! - [`Rule::to_canonical_yaml`]: deterministic serializer for round trips.
//!
//! The first segment of a rule ID names its Engine: `secrets.`, `code.`,
//! `crypto.`, `ai.` (YAML) or `iac.` (Rego).

mod compliance;
mod error;
mod framework;
mod pack;
mod rego;
mod rule;
mod sast;
mod secrets;
mod select;
mod values;
mod yaml;

pub use compliance::{Framework, check_control_tag};
pub use error::{RuleError, RuleErrorKind, RuleErrors};
pub use framework::{FrameworkModel, ModelEntry, parse_framework};
pub use pack::{
    LoadOptions, LoadedFramework, LoadedRule, Origin, RulePack, builtin_files, rule_pack_version,
};
pub use rego::{Fixture, RegoMeta, RegoRule, parse_rego};
pub use rule::{
    CheckOptions, Examples, FixedExample, MAX_ID_LEN, MAX_RULE_FILE_BYTES, RULE_SOURCE, Rule,
    RuleMeta, check_id, id_engine, parse_yaml_rule,
};
pub use sast::{
    ArgPattern, ArgsPattern, AssignPattern, CallPattern, CompareCondition, CompareOp, Condition,
    FixRegex, FlowEnd, FunctionPattern, GenericSpec, Language, LiteralKind, MethodPattern, Pattern,
    Propagator, ReceiverCallPattern, RegexCondition, SastRule, TaintMatcher, TaintSpec,
};
pub use secrets::{Allowlist, Requirement, SecretsRule, Verify, VerifyAuth, VerifyMethod};
pub use select::{SelectError, Selection};
pub use values::{
    Cwe, MAX_REGEX_LEN, Metavar, NamePattern, Owasp, PathGlob, REGEX_SIZE_LIMIT, RuleRegex,
    compile_regex, metavars_in,
};

#[cfg(test)]
mod tests;
