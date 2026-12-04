//! SPDX license expressions: parser and writer. Precedence is `WITH`, then
//! `AND`, then `OR`.
use crate::table;
use std::fmt;

/// A parsed license expression.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Expr {
    /// A license id from the SPDX list; `plus` is the "or later" suffix.
    License {
        id: String,
        plus: bool,
    },
    /// `LicenseRef-x` or `DocumentRef-x:LicenseRef-y`.
    Ref(String),
    /// A license with an exception.
    With {
        license: Box<Expr>,
        exception: String,
    },
    And(Vec<Expr>),
    Or(Vec<Expr>),
}

/// Why a text is not an SPDX expression.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ParseError(pub String);

impl fmt::Display for ParseError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(&self.0)
    }
}

impl std::error::Error for ParseError {}

const MAX_DEPTH: usize = 64;

impl Expr {
    /// Parses strict SPDX syntax: upper-case `AND`, `OR`, `WITH`, ids and
    /// exceptions from the SPDX lists (spelled in any case, written in the
    /// list's spelling), `LicenseRef-` ids.
    pub fn parse(text: &str) -> Result<Expr, ParseError> {
        parse_with(text, false, strict_leaf)
    }

    /// True for anything but one plain license id or reference.
    pub fn is_compound(&self) -> bool {
        !matches!(self, Expr::License { plus: false, .. } | Expr::Ref(_))
    }

    /// The id of a lone license (no `+`, no exception, no operator).
    pub fn single_id(&self) -> Option<&str> {
        match self {
            Expr::License { id, plus: false } => Some(id),
            _ => None,
        }
    }

    /// Every simple license or reference of the expression, in order. A
    /// `WITH` counts its license part.
    pub fn leaves(&self) -> Vec<&Expr> {
        match self {
            Expr::License { .. } | Expr::Ref(_) => vec![self],
            Expr::With { license, .. } => license.leaves(),
            Expr::And(v) | Expr::Or(v) => v.iter().flat_map(Expr::leaves).collect(),
        }
    }

    /// The name a policy list uses for a simple license (`None` for operators).
    pub(crate) fn key(&self) -> Option<&str> {
        match self {
            Expr::License { id, .. } => Some(id),
            Expr::Ref(r) => Some(r),
            Expr::With { license, .. } => license.key(),
            _ => None,
        }
    }
}

impl fmt::Display for Expr {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Expr::License { id, plus } => {
                f.write_str(id)?;
                if *plus {
                    f.write_str("+")?;
                }
                Ok(())
            }
            Expr::Ref(r) => f.write_str(r),
            Expr::With { license, exception } => write!(f, "{license} WITH {exception}"),
            Expr::And(v) => join(f, v, " AND ", |e| matches!(e, Expr::Or(_))),
            Expr::Or(v) => join(f, v, " OR ", |_| false),
        }
    }
}

fn join(
    f: &mut fmt::Formatter<'_>,
    v: &[Expr],
    op: &str,
    paren: impl Fn(&Expr) -> bool,
) -> fmt::Result {
    for (i, e) in v.iter().enumerate() {
        if i > 0 {
            f.write_str(op)?;
        }
        if paren(e) {
            write!(f, "({e})")?;
        } else {
            write!(f, "{e}")?;
        }
    }
    Ok(())
}

/// Letters, digits, `.` and `-`: the characters of a `LicenseRef-` id part.
pub(crate) fn is_ref_chars(s: &str) -> bool {
    !s.is_empty()
        && s.chars()
            .all(|c| c.is_ascii_alphanumeric() || matches!(c, '.' | '-'))
}

/// Whether `s` is `LicenseRef-<idstring>` or `DocumentRef-<idstring>:LicenseRef-<idstring>`.
pub(crate) fn is_license_ref(s: &str) -> bool {
    let local = match s.strip_prefix("DocumentRef-") {
        Some(rest) => match rest.split_once(':') {
            Some((doc, l)) if is_ref_chars(doc) => l,
            _ => return false,
        },
        None => s,
    };
    local.strip_prefix("LicenseRef-").is_some_and(is_ref_chars)
}

fn strict_leaf(words: &str, exception: Option<&str>) -> Result<Expr, ParseError> {
    if words.contains(' ') {
        return Err(ParseError(format!(
            "`{words}`: expected an operator between license ids"
        )));
    }
    let base = if is_license_ref(words) {
        if exception.is_some() {
            return Err(ParseError(format!("`{words}` cannot take an exception")));
        }
        return Ok(Expr::Ref(words.to_owned()));
    } else if let Some((id, _)) = table::license_id(words) {
        Expr::License {
            id: id.to_owned(),
            plus: false,
        }
    } else if let Some((id, _)) = words.strip_suffix('+').and_then(table::license_id) {
        Expr::License {
            id: id.to_owned(),
            plus: true,
        }
    } else {
        return Err(ParseError(format!("`{words}` is not an SPDX license id")));
    };
    match exception {
        None => Ok(base),
        Some(e) => {
            let id = table::exception_id(e)
                .ok_or_else(|| ParseError(format!("`{e}` is not an SPDX exception id")))?;
            Ok(Expr::With {
                license: Box::new(base),
                exception: id.to_owned(),
            })
        }
    }
}

#[derive(Debug, PartialEq, Eq)]
enum Tok<'a> {
    Open,
    Close,
    Word(&'a str),
}

fn tokenize(text: &str) -> Vec<Tok<'_>> {
    let mut out = Vec::new();
    let mut start: Option<usize> = None;
    fn flush<'t>(text: &'t str, out: &mut Vec<Tok<'t>>, start: &mut Option<usize>, end: usize) {
        if let Some(s) = start.take() {
            out.push(Tok::Word(&text[s..end]));
        }
    }
    for (i, c) in text.char_indices() {
        match c {
            '(' | ')' => {
                flush(text, &mut out, &mut start, i);
                out.push(if c == '(' { Tok::Open } else { Tok::Close });
            }
            c if c.is_whitespace() => flush(text, &mut out, &mut start, i),
            _ => {
                start.get_or_insert(i);
            }
        }
    }
    flush(text, &mut out, &mut start, text.len());
    out
}

struct Parser<'a, F> {
    toks: Vec<Tok<'a>>,
    pos: usize,
    lenient: bool,
    /// Called with the words of one operand and its optional `WITH` exception.
    leaf: F,
}

#[derive(PartialEq, Clone, Copy)]
enum Op {
    And,
    Or,
    With,
}

pub(crate) fn parse_with<F>(text: &str, lenient: bool, leaf: F) -> Result<Expr, ParseError>
where
    F: FnMut(&str, Option<&str>) -> Result<Expr, ParseError>,
{
    let mut p = Parser {
        toks: tokenize(text),
        pos: 0,
        lenient,
        leaf,
    };
    let e = p.or(0)?;
    match p.toks.get(p.pos) {
        None => Ok(e),
        Some(Tok::Close) => Err(ParseError("unmatched `)`".into())),
        Some(_) => Err(ParseError("unexpected text after the expression".into())),
    }
}

impl<'a, F> Parser<'a, F>
where
    F: FnMut(&str, Option<&str>) -> Result<Expr, ParseError>,
{
    fn op_at(&self, pos: usize) -> Option<Op> {
        let Tok::Word(w) = self.toks.get(pos)? else {
            return None;
        };
        let is = |s: &str| {
            if self.lenient {
                w.eq_ignore_ascii_case(s)
            } else {
                *w == s
            }
        };
        if is("AND") {
            Some(Op::And)
        } else if is("OR") {
            Some(Op::Or)
        } else if is("WITH") {
            Some(Op::With)
        } else {
            None
        }
    }

    fn or(&mut self, depth: usize) -> Result<Expr, ParseError> {
        let mut parts = vec![self.and(depth)?];
        while self.op_at(self.pos) == Some(Op::Or) {
            self.pos += 1;
            parts.push(self.and(depth)?);
        }
        Ok(if parts.len() == 1 {
            parts.remove(0)
        } else {
            Expr::Or(parts)
        })
    }

    fn and(&mut self, depth: usize) -> Result<Expr, ParseError> {
        let mut parts = vec![self.operand(depth)?];
        while self.op_at(self.pos) == Some(Op::And) {
            self.pos += 1;
            parts.push(self.operand(depth)?);
        }
        Ok(if parts.len() == 1 {
            parts.remove(0)
        } else {
            Expr::And(parts)
        })
    }

    fn words(&mut self) -> Vec<&'a str> {
        let mut w = Vec::new();
        while let Some(Tok::Word(s)) = self.toks.get(self.pos) {
            if self.op_at(self.pos).is_some() {
                break;
            }
            w.push(*s);
            self.pos += 1;
        }
        w
    }

    fn operand(&mut self, depth: usize) -> Result<Expr, ParseError> {
        if self.toks.get(self.pos) == Some(&Tok::Open) {
            if depth >= MAX_DEPTH {
                return Err(ParseError("expression nested too deeply".into()));
            }
            self.pos += 1;
            let e = self.or(depth + 1)?;
            if self.toks.get(self.pos) != Some(&Tok::Close) {
                return Err(ParseError("missing `)`".into()));
            }
            self.pos += 1;
            return Ok(e);
        }
        let words = self.words();
        if words.is_empty() {
            return Err(ParseError("expected a license".into()));
        }
        let license = words.join(" ");
        if self.op_at(self.pos) == Some(Op::With) {
            self.pos += 1;
            let exc = self.words();
            if exc.is_empty() {
                return Err(ParseError("expected an exception after WITH".into()));
            }
            return (self.leaf)(&license, Some(&exc.join(" ")));
        }
        (self.leaf)(&license, None)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn rt(s: &str) -> String {
        Expr::parse(s).unwrap().to_string()
    }

    #[test]
    fn parses_and_prints_canonical_spelling() {
        assert_eq!(rt("mit"), "MIT");
        assert_eq!(
            rt("MIT OR (Apache-2.0 AND BSD-3-Clause)"),
            "MIT OR Apache-2.0 AND BSD-3-Clause"
        );
        assert_eq!(rt("(MIT)"), "MIT");
        assert_eq!(
            rt("GPL-2.0-only WITH classpath-exception-2.0"),
            "GPL-2.0-only WITH Classpath-exception-2.0"
        );
        assert_eq!(rt("Apache-2.0+"), "Apache-2.0+");
        assert_eq!(rt("LicenseRef-Foo.1"), "LicenseRef-Foo.1");
        assert_eq!(
            rt("DocumentRef-a:LicenseRef-b"),
            "DocumentRef-a:LicenseRef-b"
        );
    }

    #[test]
    fn and_binds_tighter_than_or() {
        let e = Expr::parse("MIT OR ISC AND Zlib").unwrap();
        assert!(matches!(&e, Expr::Or(v) if v.len() == 2 && matches!(v[1], Expr::And(_))));
        assert_eq!(e.to_string(), "MIT OR ISC AND Zlib");
    }

    #[test]
    fn rejects_bad_input() {
        for bad in [
            "",
            "MIT OR",
            "OR MIT",
            "(MIT",
            "MIT)",
            "MIT ISC",
            "mit or isc",
            "Nope-1.0",
            "MIT WITH",
            "MIT WITH Nope",
            "LicenseRef-",
            "LicenseRef-a_b",
            "LicenseRef-x WITH Classpath-exception-2.0",
        ] {
            assert!(Expr::parse(bad).is_err(), "{bad:?}");
        }
    }

    #[test]
    fn deep_nesting_is_an_error_not_a_crash() {
        let s = format!("{}MIT{}", "(".repeat(5000), ")".repeat(5000));
        assert!(Expr::parse(&s).is_err());
    }
}
