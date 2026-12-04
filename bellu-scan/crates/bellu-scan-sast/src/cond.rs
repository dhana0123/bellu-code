//! Metavariable conditions: a numeric comparison or a regex on the text a
//! metavariable is bound to (design: SAST_Engine; Req 29.2 `$BITS < 2048`).
//!
//! Rule files state them in the `conditions` key ([`MetaCond::from_rule`]);
//! Rust callers (the crypto Engine) can also attach them to a
//! [`crate::PatternRule`]. A binding that
//! is missing, or text that is not a number for a numeric condition, never
//! satisfies the condition (an unresolved value gives no finding).
use regex::Regex;

use crate::algebra::Bindings;

/// Comparison operator of a numeric condition.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum CmpOp {
    Lt,
    Le,
    Gt,
    Ge,
    Eq,
    Ne,
}

/// A post-condition on one metavariable of a match.
#[derive(Debug, Clone)]
pub enum MetaCond {
    /// The bound text matches `regex` somewhere.
    Regex { var: String, regex: Regex },
    /// The bound text is a number and `text op value` holds.
    Number { var: String, op: CmpOp, value: f64 },
}

impl MetaCond {
    pub fn regex(var: &str, pattern: &str) -> Result<Self, String> {
        let regex = bellu_scan_rules::compile_regex(pattern)?;
        Ok(MetaCond::Regex {
            var: var.to_owned(),
            regex,
        })
    }

    pub fn number(var: &str, op: CmpOp, value: f64) -> Self {
        MetaCond::Number {
            var: var.to_owned(),
            op,
            value,
        }
    }

    /// The condition a rule file states in its `conditions` key.
    pub fn from_rule(c: &bellu_scan_rules::Condition) -> Self {
        use bellu_scan_rules::{CompareOp, Condition};
        match c {
            Condition::MetavariableRegex(r) => MetaCond::Regex {
                var: r.var.as_str().to_owned(),
                regex: r.regex.compile(),
            },
            Condition::Metavariable(n) => MetaCond::Number {
                var: n.var.as_str().to_owned(),
                op: match n.op {
                    CompareOp::Lt => CmpOp::Lt,
                    CompareOp::Le => CmpOp::Le,
                    CompareOp::Gt => CmpOp::Gt,
                    CompareOp::Ge => CmpOp::Ge,
                    CompareOp::Eq => CmpOp::Eq,
                    CompareOp::Ne => CmpOp::Ne,
                },
                value: n.value,
            },
        }
    }

    /// All conditions of a rule, in file order.
    pub fn from_rule_all(rule: &bellu_scan_rules::SastRule) -> Vec<Self> {
        rule.conditions.iter().map(MetaCond::from_rule).collect()
    }

    pub fn var(&self) -> &str {
        match self {
            MetaCond::Regex { var, .. } | MetaCond::Number { var, .. } => var,
        }
    }

    /// True when the condition holds for these bindings.
    pub fn holds(&self, b: &Bindings) -> bool {
        let Some(text) = b.get(self.var()) else {
            return false;
        };
        match self {
            MetaCond::Regex { regex, .. } => regex.is_match(text),
            MetaCond::Number { op, value, .. } => {
                let Some(n) = parse_number(text) else {
                    return false;
                };
                match op {
                    CmpOp::Lt => n < *value,
                    CmpOp::Le => n <= *value,
                    CmpOp::Gt => n > *value,
                    CmpOp::Ge => n >= *value,
                    CmpOp::Eq => n == *value,
                    CmpOp::Ne => n != *value,
                }
            }
        }
    }
}

/// Reads an integer or decimal literal: `_` separators, a hex `0x` prefix and
/// a Java/Go style `L`/`l` suffix are accepted. Anything else is `None`.
pub fn parse_number(text: &str) -> Option<f64> {
    let t = text.trim().replace('_', "");
    let t = t.strip_suffix(['L', 'l']).unwrap_or(&t);
    if let Some(hex) = t.strip_prefix("0x").or_else(|| t.strip_prefix("0X")) {
        return u64::from_str_radix(hex, 16).ok().map(|v| v as f64);
    }
    if t.is_empty() || !t.bytes().all(|b| b.is_ascii_digit() || b == b'.') {
        return None;
    }
    t.parse::<f64>().ok()
}

#[cfg(test)]
mod tests {
    use super::*;

    fn b(v: &str) -> Bindings {
        [("$BITS".to_owned(), v.to_owned())].into_iter().collect()
    }

    #[test]
    fn numeric_comparison_and_unresolved_values() {
        let lt = MetaCond::number("$BITS", CmpOp::Lt, 2048.0);
        assert!(lt.holds(&b("1024")));
        assert!(!lt.holds(&b("2048")));
        assert!(lt.holds(&b("1_024")));
        assert!(lt.holds(&b("0x400")));
        assert!(lt.holds(&b("512L")));
        // Not a number: never matches, even for `!=`.
        assert!(!lt.holds(&b("size")));
        assert!(!MetaCond::number("$BITS", CmpOp::Ne, 1.0).holds(&b("size")));
        assert!(!lt.holds(&Bindings::new()));
    }

    #[test]
    fn regex_on_bound_text() {
        let c = MetaCond::regex("$BITS", "^(MD5|SHA1)$").unwrap();
        assert!(c.holds(&b("MD5")));
        assert!(!c.holds(&b("SHA256")));
        assert!(MetaCond::regex("$X", "(").is_err());
    }
}
