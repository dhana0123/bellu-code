//! Elixir `mix.lock` and Erlang `rebar.lock` (Req 11.12). Both are Erlang
//! terms; a small tokenizer reads only the shapes the tools write.
use bellu_scan_finding::Relationship;

use crate::model::{Builder, ParseCtx, RawPkg};
use crate::util::text_of;

const ECO: &str = "hex";

/// Strings and atoms of one Erlang/Elixir term in order, with the bracket
/// structure flattened to markers.
#[derive(Debug, Clone, PartialEq, Eq)]
enum Tok {
    Open,
    Close,
    /// A quoted string, `<<"...">>` binary or `"..."`.
    Str(String),
    /// A bare atom or `:atom`.
    Atom(String),
    Int(u32),
}

fn tokens(line: &str) -> Vec<Tok> {
    let b = line.as_bytes();
    let mut out = Vec::new();
    let mut i = 0;
    while i < b.len() {
        match b[i] {
            b'{' | b'[' => {
                out.push(Tok::Open);
                i += 1;
            }
            b'}' | b']' => {
                out.push(Tok::Close);
                i += 1;
            }
            b'"' => {
                let start = i + 1;
                let mut j = start;
                while j < b.len() && b[j] != b'"' {
                    j += if b[j] == b'\\' { 2 } else { 1 };
                }
                if j >= b.len() {
                    // Unterminated string: the line was cut.
                    return out;
                }
                out.push(Tok::Str(line[start..j].to_owned()));
                i = j + 1;
            }
            c if c.is_ascii_digit() => {
                let start = i;
                while i < b.len() && b[i].is_ascii_digit() {
                    i += 1;
                }
                out.push(Tok::Int(line[start..i].parse().unwrap_or(u32::MAX)));
            }
            c if c.is_ascii_alphabetic() || c == b':' || c == b'_' => {
                let start = i;
                while i < b.len()
                    && (b[i].is_ascii_alphanumeric() || matches!(b[i], b':' | b'_' | b'@'))
                {
                    i += 1;
                }
                // `key:` of a keyword list ends with a colon; `:atom` starts with one.
                let a = line[start..i].trim_matches(':');
                if !a.is_empty() {
                    out.push(Tok::Atom(a.to_owned()));
                }
            }
            _ => i += 1,
        }
    }
    out
}

fn github_name(url: &str) -> Option<String> {
    let s = url.trim().trim_end_matches(".git");
    let rest = s
        .strip_prefix("https://github.com/")
        .or_else(|| s.strip_prefix("git://github.com/"))
        .or_else(|| s.strip_prefix("git@github.com:"))?;
    (rest.matches('/').count() == 1).then(|| rest.to_owned())
}

/// One `"name": {:hex, :name, "1.0.0", "hash", [:mix], [deps], "hexpm", "outer"},`
/// line of `mix.lock`. A git entry gives a `github` package when the URL is on
/// GitHub; a path entry and any other Git host give none, because neither is a
/// published package.
pub fn parse_mix_lock(content: &[u8], _ctx: &ParseCtx<'_>) -> Builder {
    let text = text_of(content);
    let mut b = Builder::new();
    let mut edges: Vec<(String, String)> = Vec::new();
    for (i, line) in text.lines().enumerate() {
        let t = line.trim();
        if t.is_empty() || t == "%{" || t == "}" || t.starts_with('#') {
            continue;
        }
        let t = t.trim_start_matches("%{");
        let toks = tokens(t);
        // Key, then `{`, source atom.
        let Some(Tok::Str(key) | Tok::Atom(key)) = toks.first().cloned() else {
            b.fail(format!("line {}: unreadable entry", i + 1));
            continue;
        };
        let (Some(Tok::Open), Some(Tok::Atom(source))) = (toks.get(1), toks.get(2)) else {
            b.fail(format!("line {}: unreadable entry", i + 1));
            continue;
        };
        match source.as_str() {
            "hex" => {
                let name = match toks.get(3) {
                    Some(Tok::Atom(n)) => n.clone(),
                    _ => key.clone(),
                };
                let Some(Tok::Str(version)) = toks.get(4) else {
                    b.fail(format!("line {}: hex entry without a version", i + 1));
                    continue;
                };
                let p = RawPkg::new(ECO, &name, version, Relationship::Unknown);
                let id = p.id.clone();
                b.add(p);
                // Dependencies are the `{:dep, "req", [...]}` tuples after the
                // build-tool list.
                let mut k = 5;
                while k + 2 < toks.len() {
                    if let (Tok::Open, Tok::Atom(dep), Tok::Str(_)) =
                        (&toks[k], &toks[k + 1], &toks[k + 2])
                    {
                        edges.push((id.clone(), dep.clone()));
                    }
                    k += 1;
                }
            }
            "git" => {
                let (Some(Tok::Str(url)), Some(Tok::Str(sha))) = (toks.get(3), toks.get(4)) else {
                    b.fail(format!(
                        "line {}: git entry without url and revision",
                        i + 1
                    ));
                    continue;
                };
                match github_name(url) {
                    Some(n) => b.add(RawPkg::new("github", &n, sha, Relationship::Unknown)),
                    None => b.warn(format!("git dependency {key} on a non-GitHub host skipped")),
                }
            }
            _ => {}
        }
    }
    // Edges name dependencies by atom; resolve them to hex packages.
    let ids: Vec<String> = b.ids().to_vec();
    for (from, dep) in edges {
        if let Some(to) = ids
            .iter()
            .find(|id| id.rsplit_once('@').is_some_and(|(n, _)| n == dep))
        {
            b.edge(&from, to);
        }
    }
    b
}

/// `rebar.lock`: `{"1.2.0", [{<<"name">>, {pkg, <<"name">>, <<"1.0.0">>}, 0}, ...]}.`
/// The trailing integer is the depth: 0 is a direct dependency. Git
/// dependencies on GitHub become `github` packages, others are skipped.
pub fn parse_rebar_lock(content: &[u8], _ctx: &ParseCtx<'_>) -> Builder {
    let text = text_of(content);
    let mut b = Builder::new();
    let toks = tokens(&text);
    let mut k = 0;
    while k + 3 < toks.len() {
        // `{ <<"name">> {pkg <<"hexname">> <<"version">>} depth }`
        if let (Tok::Open, Tok::Str(name), Tok::Open, Tok::Atom(kind)) =
            (&toks[k], &toks[k + 1], &toks[k + 2], &toks[k + 3])
        {
            // The integer after the entry's own closing bracket is the depth.
            let depth = |open: usize| {
                let mut nest = 0usize;
                for (i, t) in toks.iter().enumerate().skip(open) {
                    match t {
                        Tok::Open => nest += 1,
                        Tok::Close => {
                            nest -= 1;
                            if nest == 0 {
                                return match toks.get(i + 1) {
                                    Some(Tok::Int(n)) => Some(*n),
                                    _ => None,
                                };
                            }
                        }
                        _ => {}
                    }
                }
                None
            };
            let rel_of = |open: usize| match depth(open) {
                Some(0) => Relationship::Direct,
                Some(_) => Relationship::Transitive,
                None => Relationship::Unknown,
            };
            match kind.as_str() {
                "pkg" => {
                    if let (Some(Tok::Str(hex)), Some(Tok::Str(version))) =
                        (toks.get(k + 4), toks.get(k + 5))
                    {
                        let rel = rel_of(k + 2);
                        // `pkg` entries may rename the package: the Hex name wins.
                        let n = if hex.is_empty() { name } else { hex };
                        b.add(RawPkg::new(ECO, n, version, rel));
                        k += 6;
                        continue;
                    }
                }
                "git" => {
                    if let Some(Tok::Str(url)) = toks.get(k + 4) {
                        // `{ref, "sha"}` or a bare string.
                        let sha = toks[k + 5..].iter().take(5).find_map(|t| {
                            if let Tok::Str(s) = t {
                                Some(s.clone())
                            } else {
                                None
                            }
                        });
                        match (github_name(url), sha) {
                            (Some(n), Some(sha)) => {
                                b.add(RawPkg::new("github", &n, &sha, rel_of(k + 2)));
                            }
                            _ => b.warn(format!("git dependency {name} skipped")),
                        }
                    }
                }
                _ => {}
            }
        }
        k += 1;
    }
    b
}

#[cfg(test)]
mod tests {
    use super::*;

    fn ctx() -> ParseCtx<'static> {
        ParseCtx {
            path: "mix.lock",
            root: None,
            max_file_size: 1 << 20,
        }
    }

    #[test]
    fn mix_edges_and_git() {
        let t = "%{\n  \"a\": {:hex, :a, \"1.0.0\", \"h\", [:mix], [{:b, \"~> 2.0\", [hex: :b, repo: \"hexpm\", optional: false]}], \"hexpm\", \"o\"},\n  \"b\": {:hex, :b, \"2.0.1\", \"h\", [:mix], [], \"hexpm\", \"o\"},\n  \"g\": {:git, \"https://github.com/o/g.git\", \"abc123\", []},\n  \"l\": {:git, \"https://git.example.com/o/l.git\", \"abc123\", []},\n}\n";
        let p = parse_mix_lock(t.as_bytes(), &ctx()).finish("mix.lock");
        let names: Vec<_> = p.packages.iter().map(|p| p.purl.as_str()).collect();
        assert_eq!(
            names,
            [
                "pkg:hex/a@1.0.0",
                "pkg:hex/b@2.0.1",
                "pkg:github/o/g@abc123"
            ]
        );
        assert_eq!(p.dependencies.len(), 1);
        assert_eq!(p.warnings.len(), 1);
    }

    #[test]
    fn rebar_depth() {
        let t = "{\"1.2.0\",\n[{<<\"cowboy\">>,{pkg,<<\"cowboy\">>,<<\"2.9.0\">>},0},\n {<<\"ranch\">>,{pkg,<<\"ranch\">>,<<\"1.8.0\">>},1}]}.\n[\n{pkg_hash,[\n {<<\"cowboy\">>, <<\"AB\">>}]}\n].\n";
        let p = parse_rebar_lock(t.as_bytes(), &ctx()).finish("rebar.lock");
        assert_eq!(p.packages.len(), 2);
        assert_eq!(p.packages[0].relationship, Relationship::Direct);
        assert_eq!(p.packages[1].relationship, Relationship::Transitive);
    }
}
