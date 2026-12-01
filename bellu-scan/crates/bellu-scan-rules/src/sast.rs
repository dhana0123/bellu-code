//! SAST rule in the Bellu YAML rule format: pattern rules and taint rules
//! (design "SAST rule: pattern" and "SAST rule: taint", Requirements 17.4–17.6,
//! 17.10, 18.2). Also used by the crypto and AI Engines.

use std::collections::{BTreeMap, BTreeSet};
use std::fmt;
use std::str::FromStr;

use serde::de::Error as _;
use serde::{Deserialize, Deserializer, Serialize, Serializer};

use bellu_scan_finding::Severity;

use crate::error::{RuleErrorKind, tagged};
use crate::rule::{Examples, is_default};
use crate::values::{self, Cwe, Metavar, NamePattern, Owasp, metavars_in};

/// Languages the SAST_Engine supports: Milestone 1 (Requirement 17.3) plus
/// PHP, Ruby and C# (Requirement 17.14).
#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Hash)]
pub enum Language {
    Csharp,
    Go,
    Java,
    Javascript,
    Php,
    Python,
    Ruby,
    Typescript,
}

impl Language {
    pub const ALL: [Language; 8] = [
        Language::Csharp,
        Language::Go,
        Language::Java,
        Language::Javascript,
        Language::Php,
        Language::Python,
        Language::Ruby,
        Language::Typescript,
    ];

    pub const fn as_str(self) -> &'static str {
        match self {
            Language::Csharp => "csharp",
            Language::Go => "go",
            Language::Java => "java",
            Language::Javascript => "javascript",
            Language::Php => "php",
            Language::Python => "python",
            Language::Ruby => "ruby",
            Language::Typescript => "typescript",
        }
    }
}

impl fmt::Display for Language {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(self.as_str())
    }
}

impl FromStr for Language {
    type Err = String;
    fn from_str(s: &str) -> Result<Self, String> {
        Language::ALL
            .into_iter()
            .find(|l| l.as_str() == s)
            .ok_or_else(|| {
                let valid: Vec<&str> = Language::ALL.iter().map(|l| l.as_str()).collect();
                format!("`{s}` is not supported; supported: {}", valid.join(", "))
            })
    }
}

impl Serialize for Language {
    fn serialize<S: Serializer>(&self, s: S) -> Result<S::Ok, S::Error> {
        s.serialize_str(self.as_str())
    }
}

impl<'de> Deserialize<'de> for Language {
    fn deserialize<D: Deserializer<'de>>(d: D) -> Result<Self, D::Error> {
        let s = String::deserialize(d)?;
        s.parse()
            .map_err(|e| D::Error::custom(tagged(RuleErrorKind::UnsupportedLanguage, e)))
    }
}

/// One SAST rule. Exactly one of `pattern` and `taint` is set.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct SastRule {
    pub id: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub title: Option<String>,
    #[serde(deserialize_with = "languages")]
    pub languages: Vec<Language>,
    #[serde(deserialize_with = "values::non_empty")]
    pub message: String,
    #[serde(with = "values::severity")]
    pub severity: Severity,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub cwe: Vec<Cwe>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub owasp: Vec<Owasp>,
    #[serde(
        default,
        skip_serializing_if = "Vec::is_empty",
        deserialize_with = "values::string_set"
    )]
    pub tags: Vec<String>,
    #[serde(default)]
    pub author: String,
    #[serde(default)]
    pub source: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub resolution: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub pattern: Option<Pattern>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub taint: Option<TaintSpec>,
    #[serde(default, skip_serializing_if = "is_default")]
    pub examples: Examples,
}

impl SastRule {
    /// Cross-field checks run after the schema checks.
    pub(crate) fn check(&self) -> Vec<(&'static str, RuleErrorKind, String)> {
        let mut out = Vec::new();
        match (&self.pattern, &self.taint) {
            (None, None) => out.push((
                "pattern",
                RuleErrorKind::MissingField,
                "a SAST rule needs `pattern` or `taint`".to_owned(),
            )),
            (Some(_), Some(_)) => out.push((
                "taint",
                RuleErrorKind::InvalidPattern,
                "a SAST rule has either `pattern` or `taint`, not both".to_owned(),
            )),
            (Some(p), None) => {
                // A metavariable in the message must be bound by a positive
                // term of the pattern, or it can never be filled in.
                let bound = p.bound_metavars();
                let unbound: Vec<String> = metavars_in(&self.message)
                    .difference(&bound)
                    .cloned()
                    .collect();
                if !unbound.is_empty() {
                    out.push((
                        "message",
                        RuleErrorKind::InvalidPattern,
                        format!(
                            "message uses {} not bound by a positive term of the pattern",
                            unbound.join(", ")
                        ),
                    ));
                }
            }
            (None, Some(_)) => {}
        }
        out
    }
}

fn languages<'de, D: Deserializer<'de>>(d: D) -> Result<Vec<Language>, D::Error> {
    let v: Vec<Language> = Vec::deserialize(d)?;
    if v.is_empty() {
        return Err(D::Error::custom(tagged(
            RuleErrorKind::InvalidValue,
            "languages must name at least one language",
        )));
    }
    let set: BTreeSet<_> = v.iter().collect();
    if set.len() != v.len() {
        return Err(D::Error::custom(tagged(
            RuleErrorKind::InvalidValue,
            "a language is listed twice",
        )));
    }
    Ok(v)
}

/// A pattern node. Operators `any`, `all`, `not` and `inside` nest freely
/// (Requirement 17.6). Written as a one-key mapping, for example
/// `{ call: { callee: "os.system" } }`.
#[derive(Debug, Clone, PartialEq, Serialize)]
#[serde(rename_all = "snake_case")]
pub enum Pattern {
    /// Matches when any branch matches.
    Any(Vec<Pattern>),
    /// Matches when every branch matches at the same node; metavariables
    /// bind consistently across branches.
    All(Vec<Pattern>),
    /// Inside `all`: removes matches of the inner pattern.
    Not(Box<Pattern>),
    /// Inside `all`: keeps matches that lie within a match of the inner pattern.
    Inside(Box<Pattern>),
    Call(CallPattern),
    Method(MethodPattern),
    ReceiverCall(ReceiverCallPattern),
    Attribute(NamePattern),
    Param(NamePattern),
    Literal(LiteralKind),
    Assign(AssignPattern),
    Function(FunctionPattern),
    Metavar(Metavar),
}

/// Pattern node names, in the order they are listed in error messages.
const PATTERN_KEYS: &[&str] = &[
    "any",
    "all",
    "not",
    "inside",
    "call",
    "method",
    "receiver_call",
    "attribute",
    "param",
    "literal",
    "assign",
    "function",
    "metavar",
];

/// Reads a one-key mapping. YAML tags (`!call`) are not used, so rule files
/// stay plain YAML.
impl<'de> Deserialize<'de> for Pattern {
    fn deserialize<D: Deserializer<'de>>(d: D) -> Result<Self, D::Error> {
        struct V;
        impl<'de> serde::de::Visitor<'de> for V {
            type Value = Pattern;

            fn expecting(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
                f.write_str("a one-key mapping that names a pattern operator or node kind")
            }

            fn visit_map<A: serde::de::MapAccess<'de>>(
                self,
                mut m: A,
            ) -> Result<Pattern, A::Error> {
                let bad = |kind, msg: String| A::Error::custom(tagged(kind, msg));
                let Some(key) = m.next_key::<String>()? else {
                    return Err(bad(
                        RuleErrorKind::InvalidPattern,
                        "empty pattern mapping".into(),
                    ));
                };
                let p = match key.as_str() {
                    "any" => Pattern::Any(m.next_value()?),
                    "all" => Pattern::All(m.next_value()?),
                    "not" => Pattern::Not(m.next_value()?),
                    "inside" => Pattern::Inside(m.next_value()?),
                    "call" => Pattern::Call(m.next_value()?),
                    "method" => Pattern::Method(m.next_value()?),
                    "receiver_call" => Pattern::ReceiverCall(m.next_value()?),
                    "attribute" => Pattern::Attribute(m.next_value()?),
                    "param" => Pattern::Param(m.next_value()?),
                    "literal" => Pattern::Literal(m.next_value()?),
                    "assign" => Pattern::Assign(m.next_value()?),
                    "function" => Pattern::Function(m.next_value()?),
                    "metavar" => Pattern::Metavar(m.next_value()?),
                    other => {
                        return Err(bad(
                            RuleErrorKind::UnknownKey,
                            format!(
                                "unknown pattern node `{other}`, expected one of {}",
                                PATTERN_KEYS.join(", ")
                            ),
                        ));
                    }
                };
                if let Some(extra) = m.next_key::<String>()? {
                    return Err(bad(
                        RuleErrorKind::InvalidPattern,
                        format!("a pattern node has exactly one key; found `{key}` and `{extra}`"),
                    ));
                }
                p.check_node()
                    .map_err(|e| bad(RuleErrorKind::InvalidPattern, e))?;
                Ok(p)
            }
        }
        d.deserialize_map(V)
    }
}

impl Pattern {
    /// Local structure checks; children were checked when they were parsed.
    fn check_node(&self) -> Result<(), String> {
        match self {
            Pattern::Any(v) => {
                if v.is_empty() {
                    return Err("`any` needs at least one branch".into());
                }
                if v.iter().any(|p| matches!(p, Pattern::Not(_))) {
                    return Err("`not` cannot be a branch of `any`; put it inside `all`".into());
                }
                Ok(())
            }
            Pattern::All(v) => {
                if v.is_empty() {
                    return Err("`all` needs at least one branch".into());
                }
                if v.iter()
                    .all(|p| matches!(p, Pattern::Not(_) | Pattern::Inside(_)))
                {
                    return Err(
                        "`all` needs at least one positive branch (not only `not`/`inside`)".into(),
                    );
                }
                Ok(())
            }
            _ => Ok(()),
        }
    }

    /// Metavariables bound by positive terms (everything outside `not`).
    pub fn bound_metavars(&self) -> BTreeSet<String> {
        let mut out = BTreeSet::new();
        self.collect_metavars(&mut out);
        out
    }

    fn collect_metavars(&self, out: &mut BTreeSet<String>) {
        match self {
            Pattern::Any(v) | Pattern::All(v) => v.iter().for_each(|p| p.collect_metavars(out)),
            Pattern::Not(_) => {}
            Pattern::Inside(p) => p.collect_metavars(out),
            Pattern::Call(c) => {
                out.extend(c.callee.metavars());
                args_metavars(&c.args, out);
            }
            Pattern::Method(m) => {
                out.extend(m.name.metavars());
                args_metavars(&m.args, out);
            }
            Pattern::ReceiverCall(r) => {
                out.extend(r.receiver.metavars());
                out.extend(r.method.metavars());
                args_metavars(&r.args, out);
            }
            Pattern::Attribute(n) | Pattern::Param(n) => out.extend(n.metavars()),
            Pattern::Literal(_) => {}
            Pattern::Assign(a) => {
                if let Some(t) = &a.target {
                    out.extend(t.metavars());
                }
                if let Some(v) = &a.value {
                    v.collect_metavars(out);
                }
            }
            Pattern::Function(f) => {
                if let Some(n) = &f.name {
                    out.extend(n.metavars());
                }
                f.params.iter().for_each(|p| out.extend(p.metavars()));
            }
            Pattern::Metavar(m) => {
                out.insert(m.as_str().to_owned());
            }
        }
    }
}

fn args_metavars(args: &Option<ArgsPattern>, out: &mut BTreeSet<String>) {
    let Some(a) = args else { return };
    for arg in a.positional.iter().chain(a.keyword.values()) {
        match arg {
            ArgPattern::Text(t) => out.extend(metavars_in(t)),
            ArgPattern::Node(p) => p.collect_metavars(out),
        }
    }
}

/// A call with a canonical callee name (resolved through the alias table).
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct CallPattern {
    pub callee: NamePattern,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub args: Option<ArgsPattern>,
}

/// A method call on any receiver.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct MethodPattern {
    pub name: NamePattern,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub args: Option<ArgsPattern>,
}

/// A method call on a named receiver.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct ReceiverCallPattern {
    pub receiver: NamePattern,
    pub method: NamePattern,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub args: Option<ArgsPattern>,
}

/// Argument constraints. Positional entries match in order from the first
/// argument; keyword entries match by name.
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct ArgsPattern {
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub positional: Vec<ArgPattern>,
    #[serde(default, skip_serializing_if = "BTreeMap::is_empty")]
    pub keyword: BTreeMap<String, ArgPattern>,
}

/// An argument: source text (which may be a `$METAVAR`), or a pattern node.
#[derive(Debug, Clone, PartialEq, Serialize)]
#[serde(untagged)]
pub enum ArgPattern {
    Text(String),
    Node(Box<Pattern>),
}

/// A string is argument text, a mapping is a pattern node. Other scalars
/// are rejected: YAML would turn `True` into `true` and lose the source text.
impl<'de> Deserialize<'de> for ArgPattern {
    fn deserialize<D: Deserializer<'de>>(d: D) -> Result<Self, D::Error> {
        struct V;
        impl<'de> serde::de::Visitor<'de> for V {
            type Value = ArgPattern;

            fn expecting(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
                f.write_str("quoted argument text or a pattern node mapping")
            }

            fn visit_str<E: serde::de::Error>(self, v: &str) -> Result<ArgPattern, E> {
                Ok(ArgPattern::Text(v.to_owned()))
            }

            fn visit_map<A: serde::de::MapAccess<'de>>(self, m: A) -> Result<ArgPattern, A::Error> {
                Pattern::deserialize(serde::de::value::MapAccessDeserializer::new(m))
                    .map(|p| ArgPattern::Node(Box::new(p)))
            }

            fn visit_bool<E: serde::de::Error>(self, v: bool) -> Result<ArgPattern, E> {
                Err(E::custom(tagged(
                    RuleErrorKind::InvalidPattern,
                    format!("argument `{v}` must be quoted source text, for example \"True\""),
                )))
            }

            fn visit_i64<E: serde::de::Error>(self, v: i64) -> Result<ArgPattern, E> {
                Err(E::custom(tagged(
                    RuleErrorKind::InvalidPattern,
                    format!("argument `{v}` must be quoted source text"),
                )))
            }

            fn visit_u64<E: serde::de::Error>(self, v: u64) -> Result<ArgPattern, E> {
                self.visit_i64(v as i64)
            }

            fn visit_f64<E: serde::de::Error>(self, v: f64) -> Result<ArgPattern, E> {
                Err(E::custom(tagged(
                    RuleErrorKind::InvalidPattern,
                    format!("argument `{v}` must be quoted source text"),
                )))
            }
        }
        d.deserialize_any(V)
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum LiteralKind {
    String,
    Number,
    Bytes,
    Any,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(remote = "Self", deny_unknown_fields)]
pub struct AssignPattern {
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub target: Option<NamePattern>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub value: Option<Box<Pattern>>,
}

impl Serialize for AssignPattern {
    fn serialize<S: Serializer>(&self, s: S) -> Result<S::Ok, S::Error> {
        AssignPattern::serialize(self, s)
    }
}

impl<'de> Deserialize<'de> for AssignPattern {
    fn deserialize<D: Deserializer<'de>>(d: D) -> Result<Self, D::Error> {
        let a = AssignPattern::deserialize(d)?;
        if a.target.is_none() && a.value.is_none() {
            return Err(D::Error::custom(tagged(
                RuleErrorKind::InvalidPattern,
                "`assign` needs `target`, `value` or both",
            )));
        }
        Ok(a)
    }
}

/// A function definition, matched by name and/or parameter names.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct FunctionPattern {
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub name: Option<NamePattern>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub params: Vec<NamePattern>,
}

/// Taint specification (Requirement 18.2).
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct TaintSpec {
    #[serde(deserialize_with = "non_empty_list")]
    pub sources: Vec<TaintMatcher>,
    #[serde(deserialize_with = "non_empty_list")]
    pub sinks: Vec<TaintMatcher>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub sanitizers: Vec<TaintMatcher>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub propagators: Vec<Propagator>,
}

fn non_empty_list<'de, D: Deserializer<'de>, T: Deserialize<'de>>(
    d: D,
) -> Result<Vec<T>, D::Error> {
    let v: Vec<T> = Vec::deserialize(d)?;
    if v.is_empty() {
        return Err(D::Error::custom(tagged(
            RuleErrorKind::InvalidPattern,
            "list must not be empty",
        )));
    }
    Ok(v)
}

/// A taint source, sink or sanitizer: exactly one of `call`, `method`,
/// `attribute`, `param`, `pattern`. `arg` (0-based) limits a call or method
/// to one argument.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(remote = "Self", deny_unknown_fields)]
pub struct TaintMatcher {
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub call: Option<NamePattern>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub method: Option<NamePattern>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub attribute: Option<NamePattern>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub param: Option<NamePattern>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub pattern: Option<Pattern>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub arg: Option<u32>,
}

impl Serialize for TaintMatcher {
    fn serialize<S: Serializer>(&self, s: S) -> Result<S::Ok, S::Error> {
        TaintMatcher::serialize(self, s)
    }
}

impl<'de> Deserialize<'de> for TaintMatcher {
    fn deserialize<D: Deserializer<'de>>(d: D) -> Result<Self, D::Error> {
        let m = TaintMatcher::deserialize(d)?;
        let set = [
            m.call.is_some(),
            m.method.is_some(),
            m.attribute.is_some(),
            m.param.is_some(),
            m.pattern.is_some(),
        ]
        .into_iter()
        .filter(|b| *b)
        .count();
        let err = |msg: &str| D::Error::custom(tagged(RuleErrorKind::InvalidPattern, msg));
        if set != 1 {
            return Err(err(
                "set exactly one of `call`, `method`, `attribute`, `param`, `pattern`",
            ));
        }
        if m.arg.is_some() && m.call.is_none() && m.method.is_none() {
            return Err(err("`arg` applies only to `call` or `method`"));
        }
        Ok(m)
    }
}

/// Moves taint through a call: from an argument, the receiver or the
/// return value to another of those.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(remote = "Self", deny_unknown_fields)]
pub struct Propagator {
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub call: Option<NamePattern>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub method: Option<NamePattern>,
    pub from: FlowEnd,
    pub to: FlowEnd,
}

impl Serialize for Propagator {
    fn serialize<S: Serializer>(&self, s: S) -> Result<S::Ok, S::Error> {
        Propagator::serialize(self, s)
    }
}

impl<'de> Deserialize<'de> for Propagator {
    fn deserialize<D: Deserializer<'de>>(d: D) -> Result<Self, D::Error> {
        let p = Propagator::deserialize(d)?;
        let err = |msg: &str| D::Error::custom(tagged(RuleErrorKind::InvalidPattern, msg));
        if p.call.is_some() == p.method.is_some() {
            return Err(err("set exactly one of `call` and `method`"));
        }
        if p.from == p.to {
            return Err(err("`from` and `to` must differ"));
        }
        Ok(p)
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum FlowEnd {
    Arg,
    Receiver,
    Return,
}
