//! Go call graph: functions and methods of the project (and of `vendor/`),
//! edges by name, a walk from `main`, `init` and package variable
//! initializers (or from every exported function of a library).
//!
//! No type checker runs. A call `x.M()` reaches every analyzed method named
//! `M`, as the class hierarchy analysis of govulncheck does, and a call on a
//! type of a package that is not analyzed counts when the file imports the
//! package that declares the symbol. So `Yes` can be too generous; `No` is
//! only given when the source of every dependency is in the tree.
use super::lex::{Tok, mask, scan};
use super::{GoImport, Sources, Timeout, Verdict};
use std::collections::{HashMap, HashSet};
use std::time::Instant;
use tree_sitter::{Node, Parser};
const MASKED: &[&str] = &[
    "comment",
    "interpreted_string_literal",
    "raw_string_literal",
    "rune_literal",
];
struct GNode {
    pkg: String,
    file: usize,
    idents: Vec<String>,
    ext: Vec<(String, String)>,
    members: Vec<String>,
}
struct FileInfo {
    pkg_path: String,
    pkg_name: String,
    own: bool,
    imports: Vec<(Option<String>, String)>,
    /// (kind, name, receiver type, start, end); kind 0 function, 1 method,
    /// 2 package-level declaration.
    decls: Vec<(u8, String, String, usize, usize)>,
    masked: Vec<u8>,
}
pub(super) struct GoProject {
    nodes: Vec<GNode>,
    by_name: HashMap<(String, String), Vec<usize>>,
    by_method: HashMap<String, Vec<usize>>,
    inits: HashMap<String, Vec<usize>>,
    roots: Vec<usize>,
    file_imports: Vec<HashSet<String>>,
    /// The source of every dependency is under `vendor/`.
    closed: bool,
    /// A file was skipped or did not parse cleanly.
    incomplete: bool,
    reached: Option<Reached>,
}
struct Reached {
    nodes: HashSet<usize>,
    ext: HashSet<(String, String)>,
    member_files: HashMap<String, HashSet<usize>>,
}
fn text(src: &[u8], n: Node<'_>) -> String {
    String::from_utf8_lossy(&src[n.start_byte()..n.end_byte().min(src.len())]).into_owned()
}
fn first_type_ident(n: Node<'_>, src: &[u8]) -> Option<String> {
    if n.kind() == "type_identifier" {
        return Some(text(src, n));
    }
    let mut c = n.walk();
    n.children(&mut c).find_map(|ch| first_type_ident(ch, src))
}
/// The name Go gives a package when nothing better is known: the last path
/// element, without a `/vN` or `.vN` version and a `go-` prefix.
fn guess_name(path: &str) -> String {
    let mut parts: Vec<&str> = path.split('/').collect();
    let is_ver =
        |s: &str| s.len() > 1 && s.starts_with('v') && s[1..].bytes().all(|b| b.is_ascii_digit());
    if parts.len() > 1 && parts.last().is_some_and(|l| is_ver(l)) {
        parts.pop();
    }
    let last = parts.last().copied().unwrap_or("");
    let last = match last.rsplit_once('.') {
        Some((a, v)) if is_ver(v) => a,
        _ => last,
    };
    last.trim_start_matches("go-").replace('-', "_")
}
fn parse_file(
    path: &std::path::Path,
    src: &[u8],
    pkg_path: String,
    own: bool,
) -> Option<(FileInfo, bool)> {
    let _ = path;
    let mut parser = Parser::new();
    parser.set_language(&tree_sitter_go::LANGUAGE.into()).ok()?;
    let tree = parser.parse(src, None)?;
    let root = tree.root_node();
    let mut info = FileInfo {
        pkg_path,
        pkg_name: String::new(),
        own,
        imports: Vec::new(),
        decls: Vec::new(),
        masked: mask(src, root, MASKED),
    };
    let mut c = root.walk();
    for n in root.children(&mut c) {
        match n.kind() {
            "package_clause" => {
                let mut cc = n.walk();
                if let Some(id) = n
                    .children(&mut cc)
                    .find(|x| x.kind() == "package_identifier")
                {
                    info.pkg_name = text(src, id);
                }
            }
            "import_declaration" => collect_imports(n, src, &mut info.imports),
            "function_declaration" => {
                if let Some(name) = n.child_by_field_name("name") {
                    info.decls.push((
                        0,
                        text(src, name),
                        String::new(),
                        n.start_byte(),
                        n.end_byte(),
                    ));
                }
            }
            "method_declaration" => {
                let recv = n
                    .child_by_field_name("receiver")
                    .and_then(|r| first_type_ident(r, src))
                    .unwrap_or_default();
                if let Some(name) = n.child_by_field_name("name") {
                    info.decls
                        .push((1, text(src, name), recv, n.start_byte(), n.end_byte()));
                }
            }
            "var_declaration" | "const_declaration" => {
                info.decls.push((
                    2,
                    String::new(),
                    String::new(),
                    n.start_byte(),
                    n.end_byte(),
                ));
            }
            _ => {}
        }
    }
    Some((info, root.has_error()))
}
fn collect_imports(n: Node<'_>, src: &[u8], out: &mut Vec<(Option<String>, String)>) {
    if n.kind() == "import_spec" {
        let path = n
            .child_by_field_name("path")
            .map(|p| text(src, p).trim_matches(['"', '`']).to_owned());
        let alias = n.child_by_field_name("name").map(|a| text(src, a));
        if let Some(p) = path {
            out.push((alias, p));
        }
        return;
    }
    let mut c = n.walk();
    for ch in n.children(&mut c) {
        collect_imports(ch, src, out);
    }
}
impl GoProject {
    pub(super) fn build(s: &Sources, deadline: Instant) -> Result<Option<GoProject>, Timeout> {
        let mut files: Vec<FileInfo> = Vec::new();
        let mut incomplete = s.truncated;
        let mut bytes = 0usize;
        for f in &s.go_files {
            if Instant::now() > deadline {
                return Err(Timeout);
            }
            let Ok(src) = std::fs::read(&f.abs) else {
                incomplete = true;
                continue;
            };
            bytes += src.len();
            if bytes > super::MAX_TOTAL_BYTES {
                incomplete = true;
                break;
            }
            match parse_file(&f.abs, &src, s.go_import_path(f), !f.vendored) {
                Some((info, err)) => {
                    incomplete |= err && !f.vendored;
                    files.push(info);
                }
                None => incomplete = true,
            }
        }
        if !files.iter().any(|f| f.own) {
            return Ok(None);
        }
        let names: HashMap<&str, &str> = files
            .iter()
            .map(|f| (f.pkg_path.as_str(), f.pkg_name.as_str()))
            .collect();
        let mut p = GoProject {
            nodes: Vec::new(),
            by_name: HashMap::new(),
            by_method: HashMap::new(),
            inits: HashMap::new(),
            roots: Vec::new(),
            file_imports: Vec::new(),
            closed: s.go_vendor_complete,
            incomplete,
            reached: None,
        };
        let mut have_main = false;
        let mut own_exported = Vec::new();
        let mut own_inits = Vec::new();
        for (fi, f) in files.iter().enumerate() {
            let mut aliases: HashMap<String, String> = HashMap::new();
            let mut dots: Vec<String> = Vec::new();
            let mut paths = HashSet::new();
            for (alias, path) in &f.imports {
                paths.insert(path.clone());
                match alias.as_deref() {
                    Some("_") => {}
                    Some(".") => dots.push(path.clone()),
                    Some(a) => {
                        aliases.insert(a.to_owned(), path.clone());
                    }
                    None => {
                        let n = names
                            .get(path.as_str())
                            .filter(|n| !n.is_empty())
                            .map_or_else(|| guess_name(path), |n| (*n).to_owned());
                        aliases.insert(n, path.clone());
                    }
                }
            }
            p.file_imports.push(paths);
            for (kind, name, recv, start, end) in &f.decls {
                if Instant::now() > deadline {
                    return Err(Timeout);
                }
                let body = &f.masked[*start..(*end).min(f.masked.len())];
                let toks = scan(body, false);
                let mut idents = Vec::new();
                let mut ext = Vec::new();
                let mut members = Vec::new();
                let mut i = 0;
                while i < toks.len() {
                    match &toks[i] {
                        Tok::Path {
                            segs, end: pend, ..
                        } => {
                            let a = &segs[0];
                            let sel = match toks.get(i + 1) {
                                Some(Tok::Member { name, start }) if *start == *pend + 1 => {
                                    Some(name)
                                }
                                _ => None,
                            };
                            match (aliases.get(a), sel) {
                                (Some(path), Some(s)) => {
                                    ext.push((path.clone(), s.clone()));
                                    i += 2;
                                    continue;
                                }
                                _ => {
                                    idents.push(a.clone());
                                    for d in &dots {
                                        ext.push((d.clone(), a.clone()));
                                    }
                                }
                            }
                        }
                        Tok::Member { name, .. } => members.push(name.clone()),
                    }
                    i += 1;
                }
                idents.sort();
                idents.dedup();
                ext.sort();
                ext.dedup();
                members.sort();
                members.dedup();
                let (node_name, is_method) = match kind {
                    0 => (name.clone(), false),
                    1 => (format!("{recv}.{name}"), true),
                    _ => (String::new(), false),
                };
                let idx = p.nodes.len();
                p.nodes.push(GNode {
                    pkg: f.pkg_path.clone(),
                    file: fi,
                    idents,
                    ext,
                    members,
                });
                let is_init = (*kind == 0 && name == "init") || *kind == 2;
                if is_init {
                    p.inits.entry(f.pkg_path.clone()).or_default().push(idx);
                    if f.own {
                        own_inits.push(idx);
                    }
                    continue;
                }
                p.by_name
                    .entry((f.pkg_path.clone(), node_name))
                    .or_default()
                    .push(idx);
                if is_method {
                    p.by_method.entry(name.clone()).or_default().push(idx);
                }
                if f.own {
                    if f.pkg_name == "main" && name == "main" && *kind == 0 {
                        have_main = true;
                        p.roots.push(idx);
                    }
                    if name.chars().next().is_some_and(char::is_uppercase) {
                        own_exported.push(idx);
                    }
                }
            }
        }
        p.roots.extend(own_inits);
        if !have_main {
            p.roots.extend(own_exported);
        }
        Ok(Some(p))
    }
    fn walk(&self, deadline: Instant) -> Result<Reached, Timeout> {
        let mut r = Reached {
            nodes: HashSet::new(),
            ext: HashSet::new(),
            member_files: HashMap::new(),
        };
        let mut queue: Vec<usize> = self.roots.clone();
        let mut steps = 0u32;
        while let Some(n) = queue.pop() {
            if !r.nodes.insert(n) {
                continue;
            }
            steps += 1;
            if steps.is_multiple_of(256) && Instant::now() > deadline {
                return Err(Timeout);
            }
            let node = &self.nodes[n];
            let mut push = |v: Option<&Vec<usize>>| {
                if let Some(v) = v {
                    queue.extend(v.iter().copied());
                }
            };
            for id in &node.idents {
                push(self.by_name.get(&(node.pkg.clone(), id.clone())));
            }
            for (path, name) in &node.ext {
                r.ext.insert((path.clone(), name.clone()));
                push(self.by_name.get(&(path.clone(), name.clone())));
            }
            for m in &node.members {
                push(self.by_method.get(m));
                r.member_files
                    .entry(m.clone())
                    .or_default()
                    .insert(node.file);
            }
            push(self.inits.get(&node.pkg));
            for path in &self.file_imports[node.file] {
                push(self.inits.get(path));
            }
        }
        Ok(r)
    }
    pub(super) fn verdict(
        &mut self,
        imports: &[GoImport],
        deadline: Instant,
    ) -> Result<Verdict, Timeout> {
        if self.reached.is_none() {
            self.reached = Some(self.walk(deadline)?);
        }
        let r = self.reached.as_ref().unwrap_or_else(|| unreachable!());
        let hit = imports.iter().any(|imp| {
            imp.symbols.iter().any(|raw| {
                let sym: String = raw
                    .chars()
                    .filter(|c| !matches!(c, '(' | ')' | '*'))
                    .collect();
                if let Some((_, method)) = sym.split_once('.') {
                    let by_node = self
                        .by_name
                        .get(&(imp.path.clone(), sym.clone()))
                        .is_some_and(|v| v.iter().any(|i| r.nodes.contains(i)));
                    let by_member = r.member_files.get(method).is_some_and(|files| {
                        files
                            .iter()
                            .any(|f| self.file_imports[*f].contains(&imp.path))
                    });
                    by_node || by_member
                } else {
                    r.ext.contains(&(imp.path.clone(), sym.clone()))
                        || self
                            .by_name
                            .get(&(imp.path.clone(), sym))
                            .is_some_and(|v| v.iter().any(|i| r.nodes.contains(i)))
                }
            })
        });
        Ok(if hit {
            Verdict::Yes
        } else if self.closed && !self.incomplete && !self.roots.is_empty() {
            Verdict::No
        } else {
            Verdict::Unknown
        })
    }
}
#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn package_names_are_guessed_from_the_import_path() {
        assert_eq!(guess_name("github.com/x/yaml/v3"), "yaml");
        assert_eq!(guess_name("gopkg.in/yaml.v3"), "yaml");
        assert_eq!(guess_name("github.com/x/go-jose"), "jose");
        assert_eq!(guess_name("net/http"), "http");
    }
}
