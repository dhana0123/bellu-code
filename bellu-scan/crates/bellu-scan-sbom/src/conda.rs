//! Conda (Req 11.12): installed packages in `conda-meta/*.json` and
//! environment files (`environment.yml`).
use bellu_scan_finding::Relationship;
use serde_json::Value;

use crate::model::{Builder, ParseCtx, RawPkg};
use crate::python::parse_requirement;
use crate::util::{indent_of, parse_json_lenient, text_of, unquote};

pub fn parse_meta(content: &[u8], _ctx: &ParseCtx<'_>) -> Builder {
    let text = text_of(content);
    let mut b = Builder::new();
    let (doc, err) = match parse_json_lenient(&text) {
        Ok(v) => v,
        Err(e) => {
            b.fail(e);
            return b;
        }
    };
    if let Some(e) = err {
        b.fail(e);
    }
    let s = |k: &str| doc.get(k).and_then(Value::as_str).filter(|s| !s.is_empty());
    if let (Some(name), Some(version)) = (s("name"), s("version")) {
        let mut p = RawPkg::new("conda", name, version, Relationship::Unknown);
        if let Some(l) = s("license") {
            p = p.licenses(vec![l.to_owned()]);
        }
        b.add(p);
    } else if b.error.is_none() {
        b.fail("conda-meta file without `name` and `version`");
    }
    b
}

/// One conda match spec: `numpy=1.21.0`, `numpy==1.21.0`, `numpy=1.21.0=py39_0`,
/// `conda-forge::numpy 1.21.*`, `numpy>=1.0`, `numpy`.
fn conda_spec(spec: &str) -> Option<(String, String, bool)> {
    let spec = spec.split('#').next().unwrap_or("").trim();
    let spec = spec.rsplit("::").next().unwrap_or(spec).trim();
    if spec.is_empty() {
        return None;
    }
    let end = spec
        .find(['=', '<', '>', '!', '~', ' ', '['])
        .unwrap_or(spec.len());
    let name = &spec[..end];
    if name.is_empty() {
        return None;
    }
    let rest = spec[end..].trim();
    if rest.is_empty() {
        return Some((name.to_owned(), String::new(), true));
    }
    // `name=1.2.3` and `name==1.2.3` are exact; so is `name 1.2.3`.
    let exact = rest
        .strip_prefix("==")
        .or_else(|| rest.strip_prefix('='))
        .or_else(|| rest.strip_prefix(' '))
        .map(|r| r.trim().split(['=', ' ']).next().unwrap_or("").to_owned());
    match exact {
        Some(v)
            if v.starts_with(|c: char| c.is_ascii_digit())
                && !v.contains(['*', ',', '|', '<', '>']) =>
        {
            Some((name.to_owned(), v, false))
        }
        _ => Some((
            name.to_owned(),
            rest.trim_start_matches('=').to_owned(),
            true,
        )),
    }
}

pub fn parse_environment(content: &[u8], _ctx: &ParseCtx<'_>) -> Builder {
    let text = text_of(content);
    let mut b = Builder::new();
    let mut in_deps = false;
    let mut in_pip = false;
    for (i, line) in text.lines().enumerate() {
        let t = line.trim();
        if t.is_empty() || t.starts_with('#') {
            continue;
        }
        let ind = indent_of(line);
        if ind == 0 {
            in_deps = t == "dependencies:";
            in_pip = false;
            continue;
        }
        if !in_deps {
            continue;
        }
        let Some(item) = t.strip_prefix("- ") else {
            continue;
        };
        if item.trim_end() == "pip:" {
            in_pip = true;
            continue;
        }
        let Some(item) = unquote(item) else {
            b.fail(format!("line {}: unterminated string", i + 1));
            continue;
        };
        if in_pip && ind > 2 {
            if item.starts_with('-') || item.contains("://") || item.starts_with('.') {
                continue;
            }
            if let Ok(Some(r)) = parse_requirement(item) {
                b.add(
                    RawPkg::new("pypi", &r.name, &r.version, Relationship::Direct)
                        .unpinned(!r.pinned),
                );
            }
            continue;
        }
        in_pip = false;
        if let Some((name, version, unpinned)) = conda_spec(item) {
            b.add(RawPkg::new("conda", &name, &version, Relationship::Direct).unpinned(unpinned));
        }
    }
    b
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn specs() {
        assert_eq!(
            conda_spec("numpy=1.21.0=py39_0"),
            Some(("numpy".into(), "1.21.0".into(), false))
        );
        assert_eq!(
            conda_spec("conda-forge::scipy==1.7"),
            Some(("scipy".into(), "1.7".into(), false))
        );
        assert_eq!(
            conda_spec("pandas>=1.0"),
            Some(("pandas".into(), ">=1.0".into(), true))
        );
        assert_eq!(
            conda_spec("six=1.*"),
            Some(("six".into(), "1.*".into(), true))
        );
        assert_eq!(conda_spec("pip"), Some(("pip".into(), String::new(), true)));
    }
}
