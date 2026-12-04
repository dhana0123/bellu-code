//! Rego evaluation with regorus (Req 23.7, 23.9, 23.10).
//!
//! One regorus engine per rule, compiled once. Every evaluation runs on a
//! clone of the compiled engine with a wall-clock limit, so a runaway rule is
//! stopped and reported, and threads never share interpreter state.
use std::num::NonZeroU32;
use std::path::{Path, PathBuf};
use std::sync::{Mutex, MutexGuard};
use std::time::Duration;

use bellu_scan_rules::{RegoMeta, RegoRule};
use regorus::utils::limits::ExecutionTimerConfig;
use regorus::{Engine, Value as RValue};
use serde_json::Value;

use crate::IacFormat;

/// Work units between two clock reads inside regorus.
const CHECK_INTERVAL: u32 = 64;

/// One result of a rule: a message and the document path it points at.
#[derive(Debug, Clone, PartialEq)]
pub struct Hit {
    pub msg: String,
    /// Path tokens inside the input document (strings and indexes). Empty
    /// when the rule gave none.
    pub path: Vec<Value>,
}

/// Why an evaluation gave no result list.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum EvalError {
    /// The rule ran longer than its budget (Req 23.10).
    Timeout,
    Failed(String),
}

/// A rule compiled into its own regorus engine.
pub struct CompiledRule {
    pub id: String,
    pub title: String,
    pub meta: RegoMeta,
    /// Source path, for messages.
    pub path: PathBuf,
    /// Lowercase `inputs` selectors.
    inputs: Vec<String>,
    query: String,
    limit: Duration,
    engine: Mutex<Engine>,
}

fn lock<T>(m: &Mutex<T>) -> MutexGuard<'_, T> {
    m.lock().unwrap_or_else(|p| p.into_inner())
}

impl CompiledRule {
    /// Compiles `rule`. An error names the rule file and the problem
    /// (Req 23.9). The policy is also run once on an empty input, so a call
    /// to an unsupported builtin shows up here and not during a scan.
    pub fn compile(rule: &RegoRule, path: &Path, limit: Duration) -> Result<Self, String> {
        let fail =
            |what: &str, e: &dyn std::fmt::Display| format!("{}: Rego {what}: {e}", path.display());
        let Some(package) = rule.package.as_deref() else {
            return Err(fail("compile error", &"the policy has no `package` line"));
        };
        let mut engine = Engine::new();
        engine
            .add_policy(path.display().to_string(), rule.policy.clone())
            .map_err(|e| fail("compile error", &e))?;
        engine.set_execution_timer_config(ExecutionTimerConfig {
            limit,
            check_interval: NonZeroU32::new(CHECK_INTERVAL).unwrap_or(NonZeroU32::MIN),
        });
        let compiled = CompiledRule {
            id: rule.meta.id.clone(),
            title: rule
                .title
                .clone()
                .unwrap_or_else(|| rule.meta.description.clone()),
            meta: rule.meta.clone(),
            path: path.to_path_buf(),
            inputs: rule.meta.inputs.iter().map(|s| s.to_lowercase()).collect(),
            query: format!("data.{package}.deny"),
            limit,
            engine: Mutex::new(engine),
        };
        match compiled.eval(&Value::Object(serde_json::Map::new())) {
            Ok(_) | Err(EvalError::Timeout) => Ok(compiled),
            Err(EvalError::Failed(e)) => Err(fail("compile error", &e)),
        }
    }

    /// The time limit per evaluation.
    pub fn limit(&self) -> Duration {
        self.limit
    }

    /// Whether the rule reads inputs of `format`. A rule without `inputs`
    /// only runs on Dockerfile and Kubernetes documents (design: `inputs` is
    /// required for every other format).
    pub fn applies(&self, format: IacFormat) -> bool {
        if self.inputs.is_empty() {
            return matches!(format, IacFormat::Dockerfile | IacFormat::Kubernetes);
        }
        self.inputs.iter().any(|i| i == format.as_str())
    }

    /// Evaluates the rule's `deny` set on `input`.
    pub fn eval(&self, input: &Value) -> Result<Vec<Hit>, EvalError> {
        let mut engine = lock(&self.engine).clone();
        let failed = |e: &dyn std::fmt::Display| {
            let s = e.to_string();
            if s.contains("exceeded time limit") {
                EvalError::Timeout
            } else {
                EvalError::Failed(s)
            }
        };
        let input = RValue::from_json_str(&input.to_string()).map_err(|e| failed(&e))?;
        engine.set_input(input);
        let out = engine
            .eval_rule(self.query.clone())
            .map_err(|e| failed(&e))?;
        let json = out.to_json_str().map_err(|e| failed(&e))?;
        let parsed: Value = serde_json::from_str(&json).map_err(|e| failed(&e))?;
        let mut hits = Vec::new();
        collect(&parsed, &mut hits);
        Ok(hits)
    }
}

/// Result items may be a string, a `{msg, path}` object, or a list of those.
fn collect(v: &Value, out: &mut Vec<Hit>) {
    match v {
        Value::Array(items) => items.iter().for_each(|i| collect(i, out)),
        Value::String(s) => out.push(Hit {
            msg: s.clone(),
            path: Vec::new(),
        }),
        Value::Object(m) => {
            let msg = m
                .get("msg")
                .and_then(Value::as_str)
                .unwrap_or("")
                .to_owned();
            let path = m
                .get("path")
                .and_then(Value::as_array)
                .cloned()
                .unwrap_or_default();
            out.push(Hit { msg, path });
        }
        _ => {}
    }
}
