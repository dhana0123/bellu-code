//! Terraform providers and modules (Req 11.13): `.terraform.lock.hcl` pins,
//! `required_providers` constraints and `module` sources in `*.tf` files. A
//! small HCL block scanner reads only what is needed.
use bellu_scan_finding::Relationship;

use crate::model::{Builder, ParseCtx, RawPkg};
use crate::util::{is_exact_version, text_of};

const REGISTRY: &str = "registry.terraform.io";
/// Bounds on the block scanner, against hostile nesting.
const MAX_DEPTH: usize = 64;

/// Removes `#`, `//` and `/* */` comments outside strings. Line breaks stay.
fn strip_comments(text: &str) -> String {
    let b = text.as_bytes();
    let mut out = Vec::with_capacity(b.len());
    let (mut i, mut in_str) = (0, false);
    while i < b.len() {
        let c = b[i];
        if in_str {
            out.push(c);
            if c == b'\\' && i + 1 < b.len() {
                out.push(b[i + 1]);
                i += 1;
            } else if c == b'"' || c == b'\n' {
                in_str = false;
            }
            i += 1;
        } else if c == b'"' {
            in_str = true;
            out.push(c);
            i += 1;
        } else if c == b'#' || (c == b'/' && b.get(i + 1) == Some(&b'/')) {
            while i < b.len() && b[i] != b'\n' {
                i += 1;
            }
        } else if c == b'/' && b.get(i + 1) == Some(&b'*') {
            i += 2;
            while i + 1 < b.len() && !(b[i] == b'*' && b[i + 1] == b'/') {
                if b[i] == b'\n' {
                    out.push(b'\n');
                }
                i += 1;
            }
            i += 2;
        } else {
            out.push(c);
            i += 1;
        }
    }
    String::from_utf8_lossy(&out).into_owned()
}

/// Index just after the `}` that closes the `{` at `open`, or `None` when the
/// text ends first (a cut file) or nesting is too deep.
fn matching_brace(s: &str, open: usize) -> Option<usize> {
    let b = s.as_bytes();
    let (mut depth, mut in_str, mut i) = (0usize, false, open);
    while i < b.len() {
        let c = b[i];
        if in_str {
            if c == b'\\' {
                i += 1;
            } else if c == b'"' || c == b'\n' {
                in_str = false;
            }
        } else {
            match c {
                b'"' => in_str = true,
                b'{' => {
                    depth += 1;
                    if depth > MAX_DEPTH {
                        return None;
                    }
                }
                b'}' => {
                    depth -= 1;
                    if depth == 0 {
                        return Some(i + 1);
                    }
                }
                _ => {}
            }
        }
        i += 1;
    }
    None
}

/// The top-level blocks of a body: (header text before `{`, body inside).
/// The flag is false when the last block was cut.
fn blocks(text: &str) -> (Vec<(&str, &str)>, bool) {
    let mut out = Vec::new();
    let mut pos = 0;
    while let Some(rel) = text[pos..].find('{') {
        let open = pos + rel;
        // The header starts after the previous block or at the last line break
        // before a non-block statement.
        let header = text[pos..open].rsplit('\n').next().unwrap_or("").trim();
        let Some(end) = matching_brace(text, open) else {
            return (out, false);
        };
        out.push((header, &text[open + 1..end - 1]));
        pos = end;
    }
    (out, true)
}

/// The string value of `key = "value"` among the top-level statements of a
/// body (single-line blocks included).
fn attr<'a>(body: &'a str, key: &str) -> Option<&'a str> {
    let b = body.as_bytes();
    let mut from = 0;
    while let Some(rel) = body[from..].find(key) {
        let at = from + rel;
        from = at + key.len();
        let before_ok =
            at == 0 || !(b[at - 1].is_ascii_alphanumeric() || matches!(b[at - 1], b'_' | b'-'));
        if !before_ok {
            continue;
        }
        let rest = body[at + key.len()..].trim_start_matches([' ', '\t']);
        let Some(rest) = rest.strip_prefix('=') else {
            continue;
        };
        let Some(rest) = rest.trim_start_matches([' ', '\t']).strip_prefix('"') else {
            continue;
        };
        return rest.split('"').next();
    }
    None
}

fn label(header: &str, kind: &str) -> Option<String> {
    let rest = header.strip_prefix(kind)?.trim();
    let inner = rest.strip_prefix('"')?;
    Some(inner.split('"').next()?.to_owned())
}

/// A provider source: `hashicorp/aws` or `registry.terraform.io/hashicorp/aws`
/// or `example.com/org/name`.
fn provider_name(source: &str) -> Option<String> {
    let n = source.matches('/').count();
    match n {
        1 => Some(format!("{REGISTRY}/{source}")),
        2 if source.split('/').next()?.contains('.') => Some(source.to_owned()),
        _ => None,
    }
}

fn constraint_pkg(name: &str, constraint: &str) -> RawPkg {
    let c = constraint.trim();
    let exact = c.strip_prefix('=').map_or(c, str::trim);
    let (version, unpinned) = if is_exact_version(exact) {
        (exact, false)
    } else {
        (c, true)
    };
    RawPkg::new("generic", name, version, Relationship::Direct)
        .unpinned(unpinned)
        .tag("terraform-provider")
}

pub fn parse_lock_hcl(content: &[u8], _ctx: &ParseCtx<'_>) -> Builder {
    let text = strip_comments(&text_of(content));
    let mut b = Builder::new();
    let (bl, complete) = blocks(&text);
    for (header, body) in bl {
        let Some(source) = label(header, "provider") else {
            continue;
        };
        let (Some(name), Some(version)) = (provider_name(&source), attr(body, "version")) else {
            continue;
        };
        b.add(
            RawPkg::new("generic", &name, version, Relationship::Direct).tag("terraform-provider"),
        );
    }
    if !complete {
        b.fail("unterminated block");
    }
    b
}

/// The package for a module `source` and optional registry `version`.
fn module_pkg(source: &str, version: Option<&str>) -> Option<RawPkg> {
    let s = source.trim();
    if s.starts_with('.') || s.starts_with('/') || s.is_empty() {
        return None;
    }
    // A subdirectory (`//modules/x`) is part of the source, not the identity;
    // it comes before the query (`?ref=`).
    let (base, query) = s.split_once('?').unwrap_or((s, ""));
    let skip = base.find("://").map_or(0, |i| i + 3);
    let (base, sub) = match base[skip..].find("//") {
        Some(i) => (&base[..skip + i], &base[skip + i + 2..]),
        None => (base, ""),
    };
    let joined = if query.is_empty() {
        base.to_owned()
    } else {
        format!("{base}?{query}")
    };
    let s = joined.as_str();
    let tag = "terraform-module";
    if let Some(g) = git_source(s) {
        let (repo, rev) = g;
        let (name, eco) = match repo.strip_prefix("github.com/") {
            Some(r) if r.matches('/').count() == 1 => (r.to_owned(), "github"),
            _ => (repo, "generic"),
        };
        let p = RawPkg::new(eco, &name, &rev, Relationship::Direct)
            .unpinned(rev.is_empty())
            .tag(tag);
        return Some(if sub.is_empty() { p } else { p.subpath(sub) });
    }
    // `ns/name/provider` or `host/ns/name/provider` on a registry.
    let n = s.matches('/').count();
    let name = match n {
        2 => format!("{REGISTRY}/{s}"),
        3 if s.split('/').next()?.contains('.') => s.to_owned(),
        _ => return None,
    };
    let (v, unpinned) = match version.map(str::trim) {
        Some(v) if is_exact_version(v.strip_prefix('=').map_or(v, str::trim)) => {
            (v.strip_prefix('=').map_or(v, str::trim), false)
        }
        Some(v) => (v, true),
        None => ("", true),
    };
    Some(
        RawPkg::new("generic", &name, v, Relationship::Direct)
            .unpinned(unpinned)
            .tag(tag),
    )
}

/// `git::https://host/org/repo.git?ref=v1`, `github.com/org/repo` and
/// `git@host:org/repo.git` into (`host/org/repo`, revision).
fn git_source(s: &str) -> Option<(String, String)> {
    let (url, rev) = match s.split_once("?ref=") {
        Some((u, r)) => (u, r.split('&').next().unwrap_or("").to_owned()),
        None => (s, String::new()),
    };
    let url = url.strip_prefix("git::").unwrap_or(url);
    let is_git = s.starts_with("git::")
        || url.starts_with("git@")
        || url.starts_with("github.com/")
        || url.starts_with("bitbucket.org/");
    if !is_git {
        return None;
    }
    let u = url.split_once("://").map_or(url, |(_, r)| r);
    let u = u.split_once('@').map_or(u, |(_, r)| r);
    let u = u.replacen(':', "/", 1);
    let u = u.trim_end_matches(".git").trim_end_matches('/');
    (u.matches('/').count() >= 2 || u.starts_with("github.com/")).then(|| (u.to_owned(), rev))
}

pub fn parse_tf(content: &[u8], _ctx: &ParseCtx<'_>) -> Builder {
    let text = strip_comments(&text_of(content));
    let mut b = Builder::new();
    let (bl, complete) = blocks(&text);
    for (header, body) in bl {
        if let Some(_name) = label(header, "module") {
            if let Some(p) = attr(body, "source").and_then(|s| module_pkg(s, attr(body, "version")))
            {
                b.add(p);
            }
        } else if header == "terraform" {
            let (inner, _) = blocks(body);
            for (h, rp) in inner {
                if h == "required_providers" {
                    required_providers(rp, &mut b);
                }
            }
        }
    }
    if !complete {
        b.fail("unterminated block");
    }
    b
}

/// Entries of `required_providers`: `aws = { source = "hashicorp/aws", version = "~> 5.0" }`
/// or the legacy `aws = "~> 5.0"`.
fn required_providers(body: &str, b: &mut Builder) {
    let mut rest = body;
    while let Some(eq) = rest.find('=') {
        let key = rest[..eq]
            .rsplit(['\n', '{', '}', ','])
            .next()
            .unwrap_or("")
            .trim();
        let after = rest[eq + 1..].trim_start();
        let offset = rest.len() - after.len();
        if after.starts_with('{') {
            let open = offset;
            let Some(end) = matching_brace(rest, open) else {
                return;
            };
            let obj = &rest[open + 1..end - 1];
            let source = attr(obj, "source").map(str::to_owned);
            let name = source
                .as_deref()
                .and_then(provider_name)
                .or_else(|| (!key.is_empty()).then(|| format!("{REGISTRY}/hashicorp/{key}")));
            if let Some(name) = name {
                b.add(constraint_pkg(&name, attr(obj, "version").unwrap_or("")));
            }
            rest = &rest[end..];
        } else if let Some(v) = after.strip_prefix('"') {
            let val = v.split('"').next().unwrap_or("");
            if !key.is_empty() {
                b.add(constraint_pkg(&format!("{REGISTRY}/hashicorp/{key}"), val));
            }
            rest = &after[1 + val.len()..];
        } else {
            rest = after;
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn ctx() -> ParseCtx<'static> {
        ParseCtx {
            path: "main.tf",
            root: None,
            max_file_size: 1 << 20,
        }
    }

    #[test]
    fn modules_and_providers() {
        let t = "terraform {\n  required_providers {\n    aws = {\n      source  = \"hashicorp/aws\"\n      version = \"~> 5.0\"\n    }\n  }\n}\nmodule \"vpc\" {\n  source  = \"terraform-aws-modules/vpc/aws\"\n  version = \"5.1.2\"\n}\nmodule \"local\" {\n  source = \"./mod\"\n}\nmodule \"g\" {\n  source = \"git::https://github.com/o/r.git//sub?ref=v1.0.0\"\n}\n";
        let p = parse_tf(t.as_bytes(), &ctx()).finish("main.tf");
        let purls: Vec<_> = p.packages.iter().map(|p| p.purl.as_str()).collect();
        assert_eq!(
            purls,
            [
                "pkg:generic/registry.terraform.io/hashicorp/aws@~%3E%205.0",
                "pkg:generic/registry.terraform.io/terraform-aws-modules/vpc/aws@5.1.2",
                "pkg:github/o/r@v1.0.0#sub"
            ]
        );
    }
}
