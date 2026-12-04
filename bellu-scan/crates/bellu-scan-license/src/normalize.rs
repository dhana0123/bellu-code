//! Mapping of declared license strings to SPDX (Req 28.2, 28.6, 28.8).
//!
//! Steps for one name: collapse white space; URLs use their own key; an exact
//! SPDX id (any case) wins; otherwise the name is folded (case, punctuation,
//! `LICENCE`, a leading "The", a trailing "License" or "Licensed" except in
//! `Unlicense`), "or later" and "only" spellings are read off the end, and the
//! rest is looked up in the alias table, the GPL-family name parser and the
//! SPDX table. A name that maps nowhere becomes `LicenseRef-<sanitized>`.
//! Free text longer than 40 words is never split into an expression.
use crate::expr::{Expr, ParseError, is_license_ref, parse_with};
use crate::table;

/// The value for "no license information".
pub const NOASSERTION: &str = "NOASSERTION";

const MAX_WORDS: usize = 40;
const MAX_REF_LEN: usize = 128;

/// Curated names: key is the folded form (see [`fold`]) with the trailing
/// "license" already removed.
const ALIASES: &[(&str, &str)] = &[
    ("apache", "Apache-2.0"),
    ("apache 2", "Apache-2.0"),
    ("apache 2.0", "Apache-2.0"),
    ("apache v2", "Apache-2.0"),
    ("apache v2.0", "Apache-2.0"),
    ("apache version 2", "Apache-2.0"),
    ("apache version 2.0", "Apache-2.0"),
    ("apache software", "Apache-2.0"),
    ("apache software 2.0", "Apache-2.0"),
    ("apache software version 2.0", "Apache-2.0"),
    ("asl 2.0", "Apache-2.0"),
    ("asl 2", "Apache-2.0"),
    ("expat", "MIT"),
    ("mit expat", "MIT"),
    ("bsd", "BSD-3-Clause"),
    ("bsd 2 clause", "BSD-2-Clause"),
    ("bsd 3 clause", "BSD-3-Clause"),
    ("bsd 4 clause", "BSD-4-Clause"),
    ("bsd 3-clause new or revised", "BSD-3-Clause"),
    ("bsd 2-clause simplified", "BSD-2-Clause"),
    ("simplified bsd", "BSD-2-Clause"),
    ("freebsd", "BSD-2-Clause"),
    ("new bsd", "BSD-3-Clause"),
    ("modified bsd", "BSD-3-Clause"),
    ("revised bsd", "BSD-3-Clause"),
    ("original bsd", "BSD-4-Clause"),
    ("isc iscl", "ISC"),
    ("mpl", "MPL-2.0"),
    ("mpl 2", "MPL-2.0"),
    ("mpl 2.0", "MPL-2.0"),
    ("mozilla public 2.0", "MPL-2.0"),
    ("mozilla public v2.0", "MPL-2.0"),
    ("mozilla public version 2.0", "MPL-2.0"),
    ("mpl 1.1", "MPL-1.1"),
    ("mozilla public 1.1", "MPL-1.1"),
    ("eclipse public 1.0", "EPL-1.0"),
    ("eclipse public 2.0", "EPL-2.0"),
    ("eclipse public v1.0", "EPL-1.0"),
    ("eclipse public v2.0", "EPL-2.0"),
    ("epl 1.0", "EPL-1.0"),
    ("epl 2.0", "EPL-2.0"),
    ("common development and distribution 1.0", "CDDL-1.0"),
    ("cddl 1.0", "CDDL-1.0"),
    ("european union public 1.2", "EUPL-1.2"),
    ("python software foundation", "PSF-2.0"),
    ("psf", "PSF-2.0"),
    ("zlib libpng", "Zlib"),
    ("cc0", "CC0-1.0"),
    ("cc0 1.0", "CC0-1.0"),
    ("cc0 1.0 universal", "CC0-1.0"),
    ("creative commons zero v1.0 universal", "CC0-1.0"),
    ("boost software 1.0", "BSL-1.0"),
    ("boost 1.0", "BSL-1.0"),
    ("bsl 1.0", "BSL-1.0"),
];

/// Well-known license URLs: lower-case, no scheme, no `www.`, no trailing
/// slash or document extension, `opensource.org/license/`.
const URLS: &[(&str, &str)] = &[
    ("apache.org/licenses/license-2.0", "Apache-2.0"),
    ("apache.org/licenses/license-1.1", "Apache-1.1"),
    ("opensource.org/license/mit", "MIT"),
    ("opensource.org/license/apache-2.0", "Apache-2.0"),
    ("opensource.org/license/bsd-2-clause", "BSD-2-Clause"),
    ("opensource.org/license/bsd-3-clause", "BSD-3-Clause"),
    ("opensource.org/license/isc", "ISC"),
    ("opensource.org/license/mpl-2.0", "MPL-2.0"),
    ("opensource.org/license/epl-1.0", "EPL-1.0"),
    ("opensource.org/license/epl-2.0", "EPL-2.0"),
    ("opensource.org/license/gpl-2.0", "GPL-2.0-only"),
    ("opensource.org/license/gpl-3.0", "GPL-3.0-only"),
    ("opensource.org/license/lgpl-2.1", "LGPL-2.1-only"),
    ("opensource.org/license/lgpl-3.0", "LGPL-3.0-only"),
    ("gnu.org/licenses/gpl-2.0", "GPL-2.0-only"),
    ("gnu.org/licenses/gpl-3.0", "GPL-3.0-only"),
    ("gnu.org/licenses/lgpl-2.1", "LGPL-2.1-only"),
    ("gnu.org/licenses/lgpl-3.0", "LGPL-3.0-only"),
    ("gnu.org/licenses/agpl-3.0", "AGPL-3.0-only"),
    ("mozilla.org/mpl/2.0", "MPL-2.0"),
    ("mozilla.org/en-us/mpl/2.0", "MPL-2.0"),
    ("eclipse.org/legal/epl-v10", "EPL-1.0"),
    ("eclipse.org/legal/epl-2.0", "EPL-2.0"),
    ("creativecommons.org/publicdomain/zero/1.0", "CC0-1.0"),
    ("unlicense.org", "Unlicense"),
];

/// `LicenseRef-<name>` with `name` reduced to letters, digits, `.` and `-`
/// (anything else becomes `-`, runs collapse, ends are trimmed, at most 128
/// characters). A name that is already a `LicenseRef-` id keeps its prefix.
pub fn sanitize_ref(s: &str) -> String {
    let body = s.strip_prefix("LicenseRef-").unwrap_or(s);
    let mut out = String::new();
    for c in body.chars() {
        let c = if c.is_ascii_alphanumeric() || c == '.' {
            c
        } else {
            '-'
        };
        if c == '-' && (out.is_empty() || out.ends_with('-')) {
            continue;
        }
        out.push(c);
    }
    let out = out.trim_end_matches('-');
    let out = if out.is_empty() { "unknown" } else { out };
    let end = out.len().min(MAX_REF_LEN);
    format!("LicenseRef-{}", &out[..end].trim_end_matches('-'))
}

fn collapse(s: &str) -> String {
    s.split_whitespace().collect::<Vec<_>>().join(" ")
}

/// Case-folds, replaces punctuation other than `.`, `+`, `-` by a space,
/// collapses spaces, spells `licence` as `license` and drops a leading "the".
fn fold(s: &str) -> String {
    let mapped: String = s
        .chars()
        .flat_map(|c| {
            if c.is_alphanumeric() || matches!(c, '.' | '+' | '-') {
                c.to_lowercase().collect::<Vec<_>>()
            } else {
                vec![' ']
            }
        })
        .collect();
    let k = collapse(&mapped).replace("licence", "license");
    k.strip_prefix("the ").map_or(k.clone(), str::to_owned)
}

fn is_url(s: &str) -> bool {
    let l = s.to_ascii_lowercase();
    l.starts_with("http://") || l.starts_with("https://")
}

fn url_key(url: &str) -> String {
    let mut s = url.trim().to_ascii_lowercase();
    for scheme in ["https://", "http://"] {
        if let Some(r) = s.strip_prefix(scheme) {
            s = r.to_owned();
            break;
        }
    }
    let s = s.strip_prefix("www.").unwrap_or(&s).to_owned();
    let s = s.replacen("opensource.org/licenses/", "opensource.org/license/", 1);
    let mut s = s.trim_end_matches('/').to_owned();
    for ext in [".txt", ".html", ".htm", ".php", ".md"] {
        if let Some(r) = s.strip_suffix(ext) {
            s = r.to_owned();
            break;
        }
    }
    s
}

fn from_url(url: &str) -> Expr {
    let key = url_key(url);
    let id = URLS
        .iter()
        .find(|(k, _)| *k == key)
        .map(|(_, id)| *id)
        .or_else(|| {
            key.strip_prefix("spdx.org/licenses/")
                .and_then(table::canonical_license_id)
        });
    match id {
        Some(id) => license(id, false),
        None => Expr::Ref(sanitize_ref(url)),
    }
}

fn license(id: &str, plus: bool) -> Expr {
    Expr::License {
        id: id.to_owned(),
        plus,
    }
}

/// `GPL`, `LGPL`, `AGPL`, `GFDL` names with a version: `GPLv2`, `GPL 2`,
/// `GNU General Public License v3`, `lgpl-2.1`. No version gives `None`
/// (the version is not guessed). Without "or later" the `-only` id is used.
fn family_id(k: &str) -> Option<&'static str> {
    const FAMILIES: &[(&str, &str)] = &[
        ("gnu lesser general public license", "LGPL"),
        ("gnu library general public license", "LGPL"),
        ("gnu affero general public license", "AGPL"),
        ("gnu general public license", "GPL"),
        ("gnu free documentation license", "GFDL"),
        ("lesser general public license", "LGPL"),
        ("general public license", "GPL"),
        ("lgpl", "LGPL"),
        ("agpl", "AGPL"),
        ("gfdl", "GFDL"),
        ("gpl", "GPL"),
    ];
    let (family, rest) = FAMILIES
        .iter()
        .find_map(|(p, f)| k.strip_prefix(p).map(|r| (*f, r)))?;
    let mut v = rest.trim_start_matches(['-', ' ']);
    for p in ["version", "ver.", "ver", "v.", "v"] {
        if let Some(r) = v.strip_prefix(p) {
            v = r.trim_start_matches(['-', ' ']);
            break;
        }
    }
    let ok = !v.is_empty()
        && v.split('.').count() <= 2
        && v.split('.')
            .all(|p| !p.is_empty() && p.bytes().all(|b| b.is_ascii_digit()));
    if !ok {
        return None;
    }
    let ver = if v.contains('.') {
        v.to_owned()
    } else {
        format!("{v}.0")
    };
    table::license_id(&format!("{family}-{ver}-only")).map(|(id, _)| id)
}

/// The "or later" form of an id: `X-only` becomes `X-or-later`; an id that
/// has no such form gets the `+` suffix.
fn or_later(id: &str) -> Expr {
    if id.ends_with("-or-later") {
        return license(id, false);
    }
    if let Some(base) = id.strip_suffix("-only")
        && let Some((later, _)) = table::license_id(&format!("{base}-or-later"))
    {
        return license(later, false);
    }
    license(id, true)
}

/// Maps one name (no operators) to a license; `None` when nothing matches.
fn lookup(text: &str) -> Option<Expr> {
    let t = collapse(text);
    if t.is_empty() {
        return None;
    }
    if is_url(&t) {
        return Some(from_url(&t));
    }
    if is_license_ref(&t) {
        return Some(Expr::Ref(t));
    }
    if let Some(id) = table::canonical_license_id(&t) {
        return Some(license(id, false));
    }
    let mut k = fold(&t);
    let mut later = false;
    loop {
        let before = k.len();
        for suffix in [
            " or later",
            " or newer",
            " and later",
            " or above",
            " and above",
            "-or-later",
            "+",
        ] {
            if let Some(r) = k.strip_suffix(suffix) {
                k = r.trim_end().to_owned();
                later = true;
            }
        }
        for suffix in [
            " only",
            "-only",
            " license",
            " licensed",
            "-license",
            "-licensed",
        ] {
            if let Some(r) = k.strip_suffix(suffix) {
                k = r.trim_end().to_owned();
            }
        }
        if k.len() == before {
            break;
        }
    }
    if k.is_empty() {
        return None;
    }
    // "apache license version 2.0" is looked up as "apache version 2.0".
    let bare = k
        .split(' ')
        .filter(|w| *w != "license")
        .collect::<Vec<_>>()
        .join(" ");
    let alias = |name: &str| ALIASES.iter().find(|(a, _)| *a == name).map(|(_, id)| *id);
    let id = alias(&k)
        .or_else(|| family_id(&k))
        .or_else(|| alias(&bare))
        .or_else(|| table::canonical_license_id(&bare))
        .or_else(|| table::canonical_license_id(&bare.replace(' ', "-")))?;
    Some(if later {
        or_later(id)
    } else {
        license(id, false)
    })
}

fn leaf(words: &str, exception: Option<&str>) -> Result<Expr, ParseError> {
    let base = lookup(words);
    let Some(exc) = exception else {
        return Ok(base.unwrap_or_else(|| Expr::Ref(sanitize_ref(words))));
    };
    let id = table::exception_id(exc).or_else(|| table::exception_id(&exc.replace(' ', "-")));
    match (base, id) {
        (Some(l @ Expr::License { .. }), Some(e)) => Ok(Expr::With {
            license: Box::new(l),
            exception: e.to_owned(),
        }),
        _ => Ok(Expr::Ref(sanitize_ref(&format!("{words} WITH {exc}")))),
    }
}

/// Normalizes one declared license string. `None` means no license
/// information (blank, `NOASSERTION`, `NONE`, `UNKNOWN`).
///
/// The string may be an expression; each operand is normalized on its own.
pub fn normalize(raw: &str) -> Option<Expr> {
    let t = collapse(raw);
    if t.is_empty()
        || ["noassertion", "none", "unknown"]
            .iter()
            .any(|n| t.eq_ignore_ascii_case(n))
    {
        return None;
    }
    if is_url(&t) {
        return Some(from_url(&t));
    }
    if t.split(' ').count() > MAX_WORDS {
        return Some(Expr::Ref(sanitize_ref(&t)));
    }
    if let Some(e) = lookup(&t) {
        return Some(e);
    }
    Some(parse_with(&t, true, leaf).unwrap_or_else(|_| Expr::Ref(sanitize_ref(&t))))
}

/// The SPDX string of [`normalize`], `NOASSERTION` for none.
pub fn normalize_str(raw: &str) -> String {
    normalize(raw).map_or_else(|| NOASSERTION.to_owned(), |e| e.to_string())
}

/// All licenses of one package as one expression: several declared licenses
/// apply together (`AND`). `None` when there is none.
pub fn normalize_all<S: AsRef<str>>(licenses: &[S]) -> Option<Expr> {
    let mut seen = std::collections::BTreeSet::new();
    let mut parts: Vec<Expr> = licenses
        .iter()
        .filter_map(|l| normalize(l.as_ref()))
        .filter(|e| seen.insert(e.to_string()))
        .collect();
    match parts.len() {
        0 => None,
        1 => parts.pop(),
        _ => Some(Expr::And(parts)),
    }
}

/// The value as a valid SPDX expression when it is one, or becomes one by
/// normalization without a `LicenseRef`; `None` for free text.
pub fn spdx_expression(raw: &str) -> Option<Expr> {
    if let Ok(e) = Expr::parse(raw.trim()) {
        return Some(e);
    }
    normalize(raw).filter(|e| e.leaves().iter().all(|l| !matches!(l, Expr::Ref(_))))
}

#[cfg(test)]
mod tests {
    use super::*;

    fn n(s: &str) -> String {
        normalize_str(s)
    }

    #[test]
    fn ids_names_and_urls() {
        for (raw, want) in [
            ("mit", "MIT"),
            ("  MIT   License ", "MIT"),
            ("The MIT Licence", "MIT"),
            ("Apache License, Version 2.0", "Apache-2.0"),
            ("Apache Software License", "Apache-2.0"),
            (
                "BSD 3-Clause \"New\" or \"Revised\" License",
                "BSD-3-Clause",
            ),
            ("New BSD License", "BSD-3-Clause"),
            ("GPL-2.0", "GPL-2.0-only"),
            ("GPL-2.0+", "GPL-2.0-or-later"),
            ("GPLv2", "GPL-2.0-only"),
            ("GPLv2+", "GPL-2.0-or-later"),
            ("GNU General Public License v2 or later", "GPL-2.0-or-later"),
            (
                "GNU Lesser General Public License v2.1 only",
                "LGPL-2.1-only",
            ),
            ("LGPL 3", "LGPL-3.0-only"),
            ("AGPL-3.0-or-later", "AGPL-3.0-or-later"),
            ("Apache-2.0+", "Apache-2.0+"),
            ("Unlicense", "Unlicense"),
            ("The Unlicense", "Unlicense"),
            ("Mozilla Public License 2.0", "MPL-2.0"),
            (
                "http://www.apache.org/licenses/LICENSE-2.0.txt",
                "Apache-2.0",
            ),
            ("https://opensource.org/licenses/MIT", "MIT"),
            ("https://spdx.org/licenses/ISC.html", "ISC"),
        ] {
            assert_eq!(n(raw), want, "{raw:?}");
        }
    }

    #[test]
    fn expressions_normalize_per_operand() {
        assert_eq!(n("mit or apache license 2.0"), "MIT OR Apache-2.0");
        assert_eq!(
            n("MIT OR (Apache-2.0 AND BSD-3-Clause)"),
            "MIT OR Apache-2.0 AND BSD-3-Clause"
        );
        assert_eq!(
            n("GPL-2.0 WITH classpath-exception-2.0"),
            "GPL-2.0-only WITH Classpath-exception-2.0"
        );
        assert_eq!(n("MIT OR Weird Thing"), "MIT OR LicenseRef-Weird-Thing");
    }

    #[test]
    fn nothing_is_noassertion() {
        for raw in ["", "  ", "NOASSERTION", "none", "UNKNOWN"] {
            assert_eq!(n(raw), NOASSERTION, "{raw:?}");
        }
    }

    #[test]
    fn unknown_text_is_a_sanitized_license_ref() {
        assert_eq!(n("Some Custom License"), "LicenseRef-Some-Custom-License");
        assert_eq!(n("GPL"), "LicenseRef-GPL");
        assert_eq!(n("a/b: c_d"), "LicenseRef-a-b-c-d");
        assert_eq!(n("LicenseRef-Mine"), "LicenseRef-Mine");
        assert_eq!(n("???"), "LicenseRef-unknown");
        assert_eq!(n("https://example.com/x"), "LicenseRef-https-example.com-x");
    }

    #[test]
    fn long_text_is_one_reference() {
        let text = "Permission is hereby granted or not ".repeat(20);
        let out = n(&text);
        assert!(out.starts_with("LicenseRef-Permission-is-hereby"));
        assert!(!out.contains(' '));
        assert!(out.len() <= "LicenseRef-".len() + MAX_REF_LEN);
    }

    #[test]
    fn aliases_are_in_folded_form_and_name_real_ids() {
        for (k, id) in ALIASES {
            assert_eq!(&fold(k), k, "alias key {k:?}");
            assert!(table::is_license_id(id), "{id}");
        }
        for (_, id) in URLS {
            assert!(table::is_license_id(id), "{id}");
        }
    }

    #[test]
    fn spdx_expression_accepts_only_fully_mapped_values() {
        assert_eq!(
            spdx_expression("Apache License 2.0").unwrap().to_string(),
            "Apache-2.0"
        );
        assert!(spdx_expression("Some Custom License").is_none());
        assert!(spdx_expression("MIT OR Weird").is_none());
    }

    #[test]
    fn several_licenses_combine_with_and() {
        let e = normalize_all(&["MIT", "mit", "Apache-2.0 OR ISC"]).unwrap();
        assert_eq!(e.to_string(), "MIT AND (Apache-2.0 OR ISC)");
        assert!(normalize_all::<&str>(&[]).is_none());
    }
}
