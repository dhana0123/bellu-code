//! `licenses.allow` and `licenses.deny` evaluation (Req 28.3 to 28.5).
use crate::expr::{Expr, is_license_ref};
use crate::normalize::NOASSERTION;
use crate::table;
use std::collections::BTreeSet;

/// The result of checking one package license against the lists.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Verdict {
    Permitted,
    /// On the deny list (Severity high).
    Denied,
    /// Not on a non-empty allow list (Severity medium).
    NotAllowed,
}

/// The canonical form of one `licenses.allow` or `licenses.deny` value:
/// an SPDX license id (any case; deprecated GPL spellings are replaced by
/// their `-only` or `-or-later` id), a `LicenseRef-` id, or `NOASSERTION`.
/// `None` when the value is none of these (Req 28.7).
pub fn check_list_value(value: &str) -> Option<String> {
    let v = value.trim();
    if v.eq_ignore_ascii_case(NOASSERTION) {
        return Some(NOASSERTION.to_owned());
    }
    if is_license_ref(v) {
        return Some(v.to_owned());
    }
    table::canonical_license_id(v).map(str::to_owned)
}

/// Allow and deny lists in canonical form.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct Policy {
    allow: BTreeSet<String>,
    deny: BTreeSet<String>,
}

impl Policy {
    /// Builds the policy; the error is the first value that is not valid.
    pub fn new<S: AsRef<str>>(allow: &[S], deny: &[S]) -> Result<Policy, String> {
        let conv = |list: &[S]| -> Result<BTreeSet<String>, String> {
            list.iter()
                .map(|v| check_list_value(v.as_ref()).ok_or_else(|| v.as_ref().to_owned()))
                .collect()
        };
        Ok(Policy {
            allow: conv(allow)?,
            deny: conv(deny)?,
        })
    }

    pub fn is_empty(&self) -> bool {
        self.allow.is_empty() && self.deny.is_empty()
    }

    /// Checks a package license; `None` is `NOASSERTION`.
    ///
    /// `OR` is denied when every alternative is denied and allowed when one
    /// is; `AND` is denied when one operand is denied and allowed when every
    /// operand is (Req 28.5). `NOASSERTION` and `LicenseRef-` ids are
    /// matched by name like any other id.
    pub fn evaluate(&self, license: Option<&Expr>) -> Verdict {
        let none = Expr::Ref(NOASSERTION.to_owned());
        let e = license.unwrap_or(&none);
        if !self.deny.is_empty() && self.denied(e) {
            Verdict::Denied
        } else if !self.allow.is_empty() && !self.allowed(e) {
            Verdict::NotAllowed
        } else {
            Verdict::Permitted
        }
    }

    fn denied(&self, e: &Expr) -> bool {
        match e {
            Expr::And(v) => v.iter().any(|x| self.denied(x)),
            Expr::Or(v) => v.iter().all(|x| self.denied(x)),
            leaf => leaf.key().is_some_and(|k| self.deny.contains(k)),
        }
    }

    fn allowed(&self, e: &Expr) -> bool {
        match e {
            Expr::And(v) => v.iter().all(|x| self.allowed(x)),
            Expr::Or(v) => v.iter().any(|x| self.allowed(x)),
            leaf => leaf.key().is_some_and(|k| self.allow.contains(k)),
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::normalize::normalize;

    fn pol(allow: &[&str], deny: &[&str]) -> Policy {
        Policy::new(allow, deny).unwrap()
    }
    fn v(p: &Policy, lic: &str) -> Verdict {
        p.evaluate(normalize(lic).as_ref())
    }

    #[test]
    fn list_values_are_checked_and_canonicalized() {
        let p = Policy::new(
            &["mit", "GPL-2.0", "LicenseRef-x", "noassertion"],
            &[] as &[&str],
        )
        .unwrap();
        assert_eq!(
            p.allow.iter().map(String::as_str).collect::<Vec<_>>(),
            ["GPL-2.0-only", "LicenseRef-x", "MIT", "NOASSERTION"]
        );
        assert_eq!(
            Policy::new(&["MIT", "Nope"], &[] as &[&str]).unwrap_err(),
            "Nope"
        );
        assert_eq!(
            Policy::new(&[] as &[&str], &["MIT OR ISC"]).unwrap_err(),
            "MIT OR ISC"
        );
    }

    #[test]
    fn deny_wins_and_is_high() {
        let p = pol(&["MIT", "GPL-3.0-only"], &["GPL-3.0-only"]);
        assert_eq!(v(&p, "GPL-3.0"), Verdict::Denied);
        assert_eq!(v(&p, "MIT"), Verdict::Permitted);
    }

    #[test]
    fn allow_list_flags_everything_else() {
        let p = pol(&["MIT"], &[]);
        assert_eq!(v(&p, "Apache-2.0"), Verdict::NotAllowed);
        assert_eq!(v(&p, ""), Verdict::NotAllowed);
        assert_eq!(v(&p, "Custom"), Verdict::NotAllowed);
    }

    #[test]
    fn or_needs_one_and_needs_all() {
        let allow = pol(&["MIT"], &[]);
        assert_eq!(v(&allow, "MIT OR GPL-3.0-only"), Verdict::Permitted);
        assert_eq!(v(&allow, "MIT AND GPL-3.0-only"), Verdict::NotAllowed);
        let deny = pol(&[], &["GPL-3.0-only"]);
        assert_eq!(v(&deny, "MIT OR GPL-3.0-only"), Verdict::Permitted);
        assert_eq!(v(&deny, "MIT AND GPL-3.0-only"), Verdict::Denied);
        assert_eq!(v(&deny, "GPL-3.0-only OR GPL-3.0-only"), Verdict::Denied);
    }

    #[test]
    fn exception_and_noassertion() {
        let p = pol(&["GPL-2.0-only", "NOASSERTION"], &[]);
        assert_eq!(
            v(&p, "GPL-2.0 WITH Classpath-exception-2.0"),
            Verdict::Permitted
        );
        assert_eq!(v(&p, ""), Verdict::Permitted);
        assert_eq!(pol(&[], &["NOASSERTION"]).evaluate(None), Verdict::Denied);
    }

    #[test]
    fn empty_lists_permit_everything() {
        assert_eq!(v(&Policy::default(), "Custom"), Verdict::Permitted);
    }
}
