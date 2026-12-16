//! Python: requirements, Poetry, Pipenv, uv, `setup.py`, `pyproject.toml`
//! and installed-package metadata (Req 11.2, 11.7).
use std::collections::{HashMap, HashSet, VecDeque};

use bellu_scan_finding::Relationship;
use serde_json::Value as Json;
use toml::Value as Toml;

use crate::model::{Builder, ParseCtx, RawPkg};
use crate::util::{
    base_of, dir_of, is_exact_version, join_rel, normalize_rel, parse_json_lenient,
    parse_toml_lenient, read_in_target, split_blocks, text_of,
};

const ECO: &str = "pypi";

/// A requirement: name, version as written, and whether it is one pin.
#[derive(Debug, PartialEq, Eq)]
pub struct Req {
    pub name: String,
    pub version: String,
    pub pinned: bool,
}

/// PEP 503 normalized name (used to match names inside one file).
fn norm(name: &str) -> String {
    let mut out = String::new();
    let mut last_sep = false;
    for c in name.chars() {
        if matches!(c, '-' | '_' | '.') {
            if !last_sep {
                out.push('-');
            }
            last_sep = true;
        } else {
            out.push(c.to_ascii_lowercase());
            last_sep = false;
        }
    }
    out
}

/// Parses one requirement specifier. `Ok(None)` is a line that names no
/// package (a bare path or URL).
pub fn parse_requirement(line: &str) -> Result<Option<Req>, String> {
    let mut s = line.trim();
    if let Some(i) = s.find(';') {
        s = s[..i].trim();
    }
    if let Some(i) = s.find(" --") {
        s = s[..i].trim();
    }
    if s.is_empty() {
        return Ok(None);
    }
    if s.contains("#egg=") {
        let (url, egg) = s.split_once("#egg=").unwrap_or((s, ""));
        let name = egg.split(['&', ' ']).next().unwrap_or("");
        if name.is_empty() {
            return Ok(None);
        }
        return Ok(Some(Req {
            name: name.to_owned(),
            version: url.trim().to_owned(),
            pinned: false,
        }));
    }
    let name_end = s
        .find(|c: char| !(c.is_ascii_alphanumeric() || matches!(c, '.' | '_' | '-')))
        .unwrap_or(s.len());
    let name = &s[..name_end];
    if name.is_empty()
        || !name
            .chars()
            .next()
            .is_some_and(|c| c.is_ascii_alphanumeric())
    {
        // A path or URL without a name.
        if s.starts_with('.') || s.starts_with('/') || s.contains("://") {
            return Ok(None);
        }
        return Err(format!("invalid requirement {s:?}"));
    }
    if s.contains("://") && !s.contains(" @ ") && !s.contains("@ ") && name_end < s.len() {
        let rest = s[name_end..].trim();
        if !rest.starts_with(['=', '<', '>', '!', '~', '[', '(', '@']) {
            return Ok(None);
        }
    }
    let mut rest = s[name_end..].trim();
    if let Some(r) = rest.strip_prefix('[') {
        let close = r
            .find(']')
            .ok_or_else(|| format!("unterminated extras in {s:?}"))?;
        rest = r[close + 1..].trim();
    }
    if rest.is_empty() {
        return Ok(Some(Req {
            name: name.to_owned(),
            version: String::new(),
            pinned: false,
        }));
    }
    if let Some(url) = rest.strip_prefix('@') {
        return Ok(Some(Req {
            name: name.to_owned(),
            version: url.trim().to_owned(),
            pinned: false,
        }));
    }
    let rest = rest
        .strip_prefix('(')
        .and_then(|r| r.strip_suffix(')'))
        .unwrap_or(rest);
    if !rest.starts_with(['=', '<', '>', '!', '~']) {
        return Err(format!("invalid requirement {s:?}"));
    }
    let spec: String = rest.chars().filter(|c| !c.is_whitespace()).collect();
    let pin = spec
        .strip_prefix("===")
        .or_else(|| spec.strip_prefix("=="))
        .filter(|v| {
            !v.is_empty() && !v.contains([',', '*', '<', '>', '=', '!', '~']) || is_epoch_pin(v)
        });
    match pin {
        Some(v) => Ok(Some(Req {
            name: name.to_owned(),
            version: v.to_owned(),
            pinned: true,
        })),
        None => Ok(Some(Req {
            name: name.to_owned(),
            version: spec,
            pinned: false,
        })),
    }
}

/// `1!2.0`: a lone `!` followed by digits is a PEP 440 epoch.
fn is_epoch_pin(v: &str) -> bool {
    match v.split_once('!') {
        Some((e, rest)) => {
            !e.is_empty()
                && e.chars().all(|c| c.is_ascii_digit())
                && !rest.is_empty()
                && !rest.contains([',', '*', '<', '>', '=', '!', '~'])
        }
        None => false,
    }
}

fn add_req(b: &mut Builder, r: &Req, rel: Relationship, dev: bool) {
    b.add(
        RawPkg::new(ECO, &r.name, &r.version, rel)
            .unpinned(!r.pinned)
            .dev(dev),
    );
}

/// Extracts `-r` include targets from an option line.
fn include_of(line: &str) -> Option<String> {
    let rest = line
        .strip_prefix("--requirement")
        .map(|r| r.trim_start_matches(['=', ' ', '\t']))
        .or_else(|| line.strip_prefix("-r").map(str::trim_start))?;
    let rest = rest.trim().trim_matches(['"', '\'']);
    (!rest.is_empty()).then(|| rest.to_owned())
}

pub fn parse_requirements(content: &[u8], ctx: &ParseCtx<'_>) -> Builder {
    let mut b = Builder::new();
    let mut seen: HashSet<String> = HashSet::new();
    seen.insert(ctx.path.to_owned());
    let mut queue: VecDeque<(String, String)> = VecDeque::new();
    queue.push_back((ctx.path.to_owned(), text_of(content)));
    while let Some((path, text)) = queue.pop_front() {
        let includes = parse_requirements_text(&path, &text, &mut b);
        for inc in includes {
            let joined = join_rel(dir_of(&path), &inc);
            let Some(norm_path) = normalize_rel(&joined) else {
                b.warn(format!(
                    "{path}: include {inc:?} is outside the target, skipped"
                ));
                continue;
            };
            if !seen.insert(norm_path.clone()) {
                continue;
            }
            match read_in_target(ctx, &norm_path) {
                Ok(Some(bytes)) => queue.push_back((norm_path, text_of(&bytes))),
                Ok(None) => b.warn(format!("{path}: include {inc:?} not found")),
                Err(e) => b.warn(format!("{path}: include {inc:?}: {e}")),
            }
        }
    }
    b
}

/// Parses the lines of one requirements file. Returns the `-r` includes.
fn parse_requirements_text(path: &str, text: &str, b: &mut Builder) -> Vec<String> {
    let mut includes = Vec::new();
    let mut buf = String::new();
    let mut start_line = 0usize;
    let mut handle = |logical: &str, line_no: usize, b: &mut Builder| {
        let mut l = logical.trim();
        if l.is_empty() || l.starts_with('#') {
            return;
        }
        for pat in [" #", "\t#"] {
            if let Some(i) = l.find(pat) {
                l = l[..i].trim();
            }
        }
        if l.is_empty() || l.contains("${") {
            return;
        }
        if l.starts_with('-') {
            if let Some(inc) = include_of(l) {
                includes.push(inc);
            }
            return;
        }
        match parse_requirement(l) {
            Ok(Some(r)) => add_req(b, &r, Relationship::Unknown, false),
            Ok(None) => {}
            Err(e) => b.fail(format!("{path}:{line_no}: {e}")),
        }
    };
    for (i, raw) in text.lines().enumerate() {
        let line = raw.trim_end();
        if buf.is_empty() {
            start_line = i + 1;
        }
        if let Some(stripped) = line.strip_suffix('\\') {
            buf.push_str(stripped);
            buf.push(' ');
            continue;
        }
        buf.push_str(line);
        let logical = std::mem::take(&mut buf);
        handle(&logical, start_line, b);
    }
    if !buf.is_empty() {
        let logical = std::mem::take(&mut buf);
        handle(&logical, start_line, b);
    }
    includes
}

fn toml_str<'a>(t: &'a Toml, key: &str) -> Option<&'a str> {
    t.get(key).and_then(Toml::as_str)
}

/// Names the sibling `pyproject.toml` declares directly.
fn pyproject_names(ctx: &ParseCtx<'_>) -> Option<HashSet<String>> {
    let rel = join_rel(dir_of(ctx.path), "pyproject.toml");
    let bytes = read_in_target(ctx, &rel).ok()??;
    let (t, _) = parse_toml_lenient(&text_of(&bytes)).ok()?;
    let mut b = Builder::new();
    collect_pyproject(&t, &mut b);
    let mut out = HashSet::new();
    for id in b.ids() {
        if let Some(p) = b.get(id) {
            out.insert(norm(&p.name));
        }
    }
    Some(out)
}

pub fn parse_poetry_lock(content: &[u8], ctx: &ParseCtx<'_>) -> Builder {
    let text = text_of(content);
    let mut b = Builder::new();
    let direct = pyproject_names(ctx);
    let default_rel = if direct.is_some() {
        Relationship::Transitive
    } else {
        Relationship::Unknown
    };
    let mut deps_of: Vec<(String, Vec<String>)> = Vec::new();
    let mut by_name: HashMap<String, String> = HashMap::new();
    for block in split_blocks(&text, "[[package]]").into_iter().skip(1) {
        let t = match toml::from_str::<toml::Table>(block) {
            Ok(t) => t,
            Err(e) => {
                b.fail(e.message().to_owned());
                break;
            }
        };
        let Some(p) = t
            .get("package")
            .and_then(Toml::as_array)
            .and_then(|a| a.first())
        else {
            continue;
        };
        let (Some(name), Some(version)) = (toml_str(p, "name"), toml_str(p, "version")) else {
            continue;
        };
        let dev = toml_str(p, "category") == Some("dev")
            || p.get("groups")
                .and_then(Toml::as_array)
                .is_some_and(|g| !g.iter().any(|x| x.as_str() == Some("main")));
        let rel = match &direct {
            Some(d) if d.contains(&norm(name)) => Relationship::Direct,
            _ => default_rel,
        };
        let pkg = RawPkg::new(ECO, name, version, rel).dev(dev);
        by_name.insert(norm(name), pkg.id.clone());
        let deps: Vec<String> = p
            .get("dependencies")
            .and_then(Toml::as_table)
            .map(|d| d.keys().map(|k| norm(k)).collect())
            .unwrap_or_default();
        deps_of.push((pkg.id.clone(), deps));
        b.add(pkg);
    }
    for (from, deps) in deps_of {
        for d in deps {
            if let Some(to) = by_name.get(&d) {
                b.edge(&from, to);
            }
        }
    }
    b
}

pub fn parse_pipfile_lock(content: &[u8], _ctx: &ParseCtx<'_>) -> Builder {
    let mut b = Builder::new();
    let (v, err) = match parse_json_lenient(&text_of(content)) {
        Ok(x) => x,
        Err(e) => {
            b.fail(e);
            return b;
        }
    };
    if let Some(e) = err {
        b.fail(e);
    }
    for (section, dev) in [("default", false), ("develop", true)] {
        let Some(o) = v.get(section).and_then(Json::as_object) else {
            continue;
        };
        for (name, entry) in o {
            let version = entry.get("version").and_then(Json::as_str).map(|s| {
                s.trim()
                    .trim_start_matches("===")
                    .trim_start_matches("==")
                    .to_owned()
            });
            let (version, unpinned) = match version {
                Some(v) if !v.is_empty() => {
                    let exact = is_exact_version(&v);
                    (v, !exact)
                }
                _ => (String::new(), true),
            };
            b.add(
                RawPkg::new(ECO, name, &version, Relationship::Unknown)
                    .unpinned(unpinned)
                    .dev(dev),
            );
        }
    }
    b
}

pub fn parse_uv_lock(content: &[u8], _ctx: &ParseCtx<'_>) -> Builder {
    let text = text_of(content);
    let mut b = Builder::new();
    struct Item {
        id: Option<String>,
        name: String,
        deps: Vec<(String, Option<String>)>,
        dev_deps: Vec<String>,
        root: bool,
    }
    let mut items: Vec<Item> = Vec::new();
    for block in split_blocks(&text, "[[package]]").into_iter().skip(1) {
        let t = match toml::from_str::<toml::Table>(block) {
            Ok(t) => t,
            Err(e) => {
                b.fail(e.message().to_owned());
                break;
            }
        };
        let Some(p) = t
            .get("package")
            .and_then(Toml::as_array)
            .and_then(|a| a.first())
        else {
            continue;
        };
        let Some(name) = toml_str(p, "name") else {
            continue;
        };
        let root = p
            .get("source")
            .and_then(Toml::as_table)
            .is_some_and(|s| s.contains_key("virtual") || s.contains_key("editable"));
        let dep_list = |v: Option<&Toml>| -> Vec<(String, Option<String>)> {
            v.and_then(Toml::as_array)
                .map(|a| {
                    a.iter()
                        .filter_map(|d| {
                            toml_str(d, "name")
                                .map(|n| (norm(n), toml_str(d, "version").map(str::to_owned)))
                        })
                        .collect()
                })
                .unwrap_or_default()
        };
        let mut deps = dep_list(p.get("dependencies"));
        let mut dev_deps = Vec::new();
        for key in ["optional-dependencies", "dev-dependencies"] {
            if let Some(t) = p.get(key).and_then(Toml::as_table) {
                for v in t.values() {
                    let l = dep_list(Some(v));
                    if key == "dev-dependencies" {
                        dev_deps.extend(l.into_iter().map(|(n, _)| n));
                    } else {
                        deps.extend(l);
                    }
                }
            }
        }
        let id = match (root, toml_str(p, "version")) {
            (false, Some(v)) => {
                let pkg = RawPkg::new(ECO, name, v, Relationship::Transitive);
                let id = pkg.id.clone();
                b.add(pkg);
                Some(id)
            }
            _ => None,
        };
        items.push(Item {
            id,
            name: norm(name),
            deps,
            dev_deps,
            root,
        });
    }
    let has_root = items.iter().any(|i| i.root);
    let mut by_name: HashMap<String, Vec<String>> = HashMap::new();
    for i in &items {
        if let Some(id) = &i.id {
            by_name.entry(i.name.clone()).or_default().push(id.clone());
        }
    }
    let targets = |n: &str, v: &Option<String>| -> Vec<String> {
        let Some(c) = by_name.get(n) else {
            return Vec::new();
        };
        match v {
            Some(v) => c
                .iter()
                .filter(|id| id.ends_with(&format!("@{v}")))
                .cloned()
                .collect(),
            None => c.clone(),
        }
    };
    let mut prod_roots = Vec::new();
    let mut edges: Vec<(String, String)> = Vec::new();
    let mut direct: Vec<String> = Vec::new();
    for i in &items {
        for (n, v) in &i.deps {
            for to in targets(n, v) {
                if let Some(from) = &i.id {
                    edges.push((from.clone(), to));
                } else if i.root {
                    direct.push(to.clone());
                    prod_roots.push(to);
                }
            }
        }
        if i.root {
            for n in &i.dev_deps {
                direct.extend(targets(n, &None));
            }
        }
    }
    for (a, c) in edges {
        b.edge(&a, &c);
    }
    if has_root {
        for id in direct {
            if let Some(p) = b.get_mut(&id) {
                p.rel = Relationship::Direct;
            }
        }
        b.mark_dev_unreachable(&prod_roots);
    } else {
        let ids: Vec<String> = b.ids().to_vec();
        for id in ids {
            if let Some(p) = b.get_mut(&id) {
                p.rel = Relationship::Unknown;
            }
        }
    }
    b
}

/// `install_requires=[...]` string literals, read without running anything.
pub fn parse_setup_py(content: &[u8], ctx: &ParseCtx<'_>) -> Builder {
    let text = text_of(content);
    let mut b = Builder::new();
    let Some(pos) = text.find("install_requires") else {
        return b;
    };
    let rest = &text[pos + "install_requires".len()..];
    let rest = rest.trim_start();
    let Some(rest) = rest.strip_prefix('=') else {
        return b;
    };
    let rest = rest.trim_start();
    let Some(body) = rest.strip_prefix('[') else {
        return b;
    };
    let chars: Vec<char> = body.chars().collect();
    let mut i = 0;
    let mut closed = false;
    while i < chars.len() {
        match chars[i] {
            ']' => {
                closed = true;
                break;
            }
            '#' => {
                while i < chars.len() && chars[i] != '\n' {
                    i += 1;
                }
            }
            q @ ('"' | '\'') => {
                let mut lit = String::new();
                i += 1;
                let mut ended = false;
                while i < chars.len() {
                    let c = chars[i];
                    if c == '\\' && i + 1 < chars.len() {
                        lit.push(chars[i + 1]);
                        i += 2;
                        continue;
                    }
                    if c == q {
                        ended = true;
                        break;
                    }
                    lit.push(c);
                    i += 1;
                }
                if !ended {
                    b.fail(format!(
                        "{}: unterminated string in install_requires",
                        ctx.path
                    ));
                    return b;
                }
                match parse_requirement(&lit) {
                    Ok(Some(r)) => add_req(&mut b, &r, Relationship::Direct, false),
                    Ok(None) => {}
                    Err(e) => b.fail(format!("{}: {e}", ctx.path)),
                }
                i += 1;
            }
            c if c.is_whitespace() || c == ',' => i += 1,
            // A name, call or comprehension: the list is not a literal.
            _ => return b,
        }
    }
    if !closed {
        b.fail(format!("{}: unterminated install_requires list", ctx.path));
    }
    b
}

fn collect_pyproject(t: &toml::Table, b: &mut Builder) {
    let add_strings = |v: Option<&Toml>, dev: bool, b: &mut Builder| {
        for s in v.and_then(Toml::as_array).into_iter().flatten() {
            if let Some(s) = s.as_str() {
                match parse_requirement(s) {
                    Ok(Some(r)) => add_req(b, &r, Relationship::Direct, dev),
                    Ok(None) => {}
                    Err(e) => b.fail(e),
                }
            }
        }
    };
    if let Some(project) = t.get("project") {
        add_strings(project.get("dependencies"), false, b);
        if let Some(o) = project
            .get("optional-dependencies")
            .and_then(Toml::as_table)
        {
            for v in o.values() {
                add_strings(Some(v), false, b);
            }
        }
    }
    if let Some(g) = t.get("dependency-groups").and_then(Toml::as_table) {
        for v in g.values() {
            add_strings(Some(v), true, b);
        }
    }
    let poetry = t.get("tool").and_then(|x| x.get("poetry"));
    if let Some(poetry) = poetry {
        let table = |v: Option<&Toml>, dev: bool, b: &mut Builder| {
            for (name, spec) in v.and_then(Toml::as_table).into_iter().flatten() {
                if name == "python" {
                    continue;
                }
                let text = match spec {
                    Toml::String(s) => Some(s.clone()),
                    Toml::Table(t) => t
                        .get("version")
                        .and_then(Toml::as_str)
                        .or_else(|| t.get("git").and_then(Toml::as_str))
                        .or_else(|| t.get("url").and_then(Toml::as_str))
                        .or_else(|| t.get("path").and_then(Toml::as_str))
                        .map(str::to_owned),
                    _ => None,
                };
                let spec = text.unwrap_or_default();
                let pinned = is_exact_version(&spec);
                b.add(
                    RawPkg::new(ECO, name, &spec, Relationship::Direct)
                        .unpinned(!pinned)
                        .dev(dev),
                );
            }
        };
        table(poetry.get("dependencies"), false, b);
        table(poetry.get("dev-dependencies"), true, b);
        if let Some(groups) = poetry.get("group").and_then(Toml::as_table) {
            for (gname, g) in groups {
                table(g.get("dependencies"), gname != "main", b);
            }
        }
    }
}

pub fn parse_pyproject(content: &[u8], _ctx: &ParseCtx<'_>) -> Builder {
    let mut b = Builder::new();
    match parse_toml_lenient(&text_of(content)) {
        Ok((t, err)) => {
            if let Some(e) = err {
                b.fail(e);
            }
            collect_pyproject(&t, &mut b);
        }
        Err(e) => b.fail(e),
    }
    b
}

/// `METADATA` of a `.dist-info` or `PKG-INFO` of an `.egg-info`.
pub fn parse_metadata(content: &[u8], ctx: &ParseCtx<'_>) -> Builder {
    let text = text_of(content);
    let mut b = Builder::new();
    let (mut name, mut version) = (None, None);
    let (mut license, mut license_expr): (Option<String>, Option<String>) = (None, None);
    let mut classifier: Option<String> = None;
    for line in text.lines() {
        if line.trim().is_empty() {
            break;
        }
        let Some((k, v)) = line.split_once(':') else {
            continue;
        };
        let v = v.trim();
        match k {
            "Name" => name = Some(v.to_owned()),
            "Version" => version = Some(v.to_owned()),
            "License" if !v.is_empty() && v != "UNKNOWN" && v.len() < 100 => {
                license = Some(v.to_owned());
            }
            "License-Expression" if !v.is_empty() => license_expr = Some(v.to_owned()),
            "Classifier" => {
                if let Some(l) = v.strip_prefix("License :: ")
                    && classifier.is_none()
                {
                    classifier = l.rsplit(" :: ").next().map(str::to_owned);
                }
            }
            _ => {}
        }
    }
    match (name, version) {
        (Some(n), Some(v)) => {
            let lic = license_expr.or(license).or(classifier);
            b.add(
                RawPkg::new(ECO, &n, &v, Relationship::Unknown).licenses(lic.into_iter().collect()),
            );
        }
        _ => b.fail(format!(
            "{}: metadata has no Name and Version",
            base_of(ctx.path)
        )),
    }
    b
}

/// A `.whl` archive: the `*.dist-info/METADATA` entry at its top level.
pub fn parse_wheel(content: &[u8], ctx: &ParseCtx<'_>) -> Builder {
    let mut b = Builder::new();
    let z = match crate::zip::Zip::new(content) {
        Ok(z) => z,
        Err(e) => {
            b.fail(e);
            return b;
        }
    };
    for e in z.entries() {
        let n = e.name.as_str();
        if crate::zip::safe_name(n)
            && n.matches('/').count() == 1
            && n.contains(".dist-info/")
            && n.ends_with("/METADATA")
        {
            match z.read(e, 1024 * 1024) {
                Ok(d) => b.absorb(parse_metadata(&d, ctx)),
                Err(m) => b.warn(m),
            }
        }
    }
    b
}

#[cfg(test)]
mod tests {
    use super::*;

    fn req(s: &str) -> Req {
        parse_requirement(s).unwrap().unwrap()
    }

    #[test]
    fn pins_and_ranges() {
        assert_eq!(req("foo==1.0").version, "1.0");
        assert!(req("foo==1.0").pinned);
        assert!(!req("foo>=1.0").pinned);
        assert_eq!(req("foo>=1.0").version, ">=1.0");
        assert_eq!(req("foo==1!2.0").version, "1!2.0");
        assert!(req("foo==1!2.0").pinned);
        assert!(!req("foo!=1.0").pinned);
        assert!(!req("foo==1.*").pinned);
        assert_eq!(req("Foo[bar] == 2.0 ; python_version < '3'").version, "2.0");
        assert_eq!(req("foo").version, "");
        assert!(parse_requirement("foo bar").is_err());
    }

    #[test]
    fn includes_cycle_and_continuation() {
        let ctx = ParseCtx {
            path: "requirements.txt",
            root: None,
            max_file_size: 1 << 20,
        };
        let b = parse_requirements(b"a==1 \\\n  --hash=sha256:abc\n-r other.txt\nb==2\\", &ctx);
        let p = b.finish("requirements.txt");
        assert_eq!(p.packages.len(), 2);
    }

    #[test]
    fn setup_py_literal() {
        let ctx = ParseCtx {
            path: "setup.py",
            root: None,
            max_file_size: 1 << 20,
        };
        let b = parse_setup_py(b"setup(install_requires=['a>=1', \"b==2\"  # c\n])", &ctx);
        assert_eq!(b.finish("setup.py").packages.len(), 2);
    }
}
