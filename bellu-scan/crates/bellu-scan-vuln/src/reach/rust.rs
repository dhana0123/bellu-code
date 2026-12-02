//! Rust call graph: functions of the crates found by their `Cargo.toml`
//! (and of `vendor/`), edges by name, a walk from `main` of the binaries (or
//! from every `pub fn` of a library).
//!
//! No `cargo` or `rustc` runs, and neither does `build.rs`. Module trees are
//! not resolved: a function is known by crate and name (`Type::method` inside
//! an `impl`), a `use` list maps names to full paths, and `x.m()` reaches
//! every analyzed method named `m`. A call on a type of a crate that is not
//! analyzed counts when the function mentions that crate. `Yes` can be too
//! generous; `No` is only given when the source of every dependency is in
//! `vendor/`.
use super::lex::{Tok, mask, scan};
use super::{Sources, Timeout, Verdict};
use std::collections::{HashMap, HashSet};
use std::time::Instant;
use tree_sitter::{Node, Parser};
const MASKED: &[&str] = &[
    "line_comment",
    "block_comment",
    "string_literal",
    "raw_string_literal",
    "char_literal",
];
/// Maximum nesting followed in a `use` tree.
const MAX_USE_DEPTH: usize = 16;
struct RNode {
    krate: String,
    /// `(crate, last segment, segment before it or "")` of each path.
    refs: Vec<(String, String, String)>,
    members: Vec<String>,
}
struct FileUses {
    aliases: HashMap<String, Vec<String>>,
    globs: Vec<Vec<String>>,
}
pub(super) struct RustProject {
    nodes: Vec<RNode>,
    by_name: HashMap<(String, String), Vec<usize>>,
    by_method: HashMap<String, Vec<usize>>,
    inits: HashMap<String, Vec<usize>>,
    roots: Vec<usize>,
    crates: HashSet<String>,
    closed: bool,
    incomplete: bool,
    reached: Option<Reached>,
}
struct Reached {
    nodes: HashSet<usize>,
    refs: HashSet<(String, String, String)>,
    member_crates: HashMap<String, HashSet<String>>,
}
/// `-` and `_` are the same in a crate name used in a path.
pub(super) fn norm(name: &str) -> String {
    name.replace('-', "_")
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
/// One parsed item of a file.
enum Item {
    /// name, public, start, end
    Func(String, bool, usize, usize),
    /// A `const`, `static` or item macro: evaluated with the crate.
    Init(usize, usize),
}
struct Parsed {
    krate: String,
    own: bool,
    bin: bool,
    items: Vec<Item>,
    uses: FileUses,
    masked: Vec<u8>,
}
fn crate_path(krate: &str, segs: Vec<String>) -> Vec<String> {
    let mut it = segs.into_iter().skip_while(|s| s == "super" || s == "self");
    let first = it.next();
    match first.as_deref() {
        Some("crate") | None => std::iter::once(krate.to_owned()).chain(it).collect(),
        Some(f) => std::iter::once(f.to_owned()).chain(it).collect(),
    }
}
fn path_of(krate: &str, s: &str) -> Vec<String> {
    let s = s.trim_start_matches("::");
    let raw: Vec<String> = s
        .split("::")
        .filter(|p| !p.is_empty())
        .map(str::to_owned)
        .collect();
    let local = matches!(
        raw.first().map(String::as_str),
        Some("crate" | "self" | "super")
    );
    if local { crate_path(krate, raw) } else { raw }
}
/// Splits `a, b::{c, d}, e` at top-level commas.
fn split_top(s: &str) -> Vec<&str> {
    let mut out = Vec::new();
    let (mut depth, mut start) = (0i32, 0);
    for (i, ch) in s.char_indices() {
        match ch {
            '{' => depth += 1,
            '}' => depth -= 1,
            ',' if depth == 0 => {
                out.push(&s[start..i]);
                start = i + 1;
            }
            _ => {}
        }
    }
    out.push(&s[start..]);
    out
}
fn parse_use(krate: &str, s: &str, prefix: &[String], depth: usize, uses: &mut FileUses) {
    let s = s.trim();
    if s.is_empty() || depth > MAX_USE_DEPTH {
        return;
    }
    if let (Some(open), true) = (s.find('{'), s.ends_with('}')) {
        let head = s[..open].trim_end_matches("::");
        let mut p = prefix.to_vec();
        if prefix.is_empty() {
            p.extend(path_of(krate, head));
        } else {
            p.extend(
                head.split("::")
                    .filter(|x| !x.is_empty())
                    .map(str::to_owned),
            );
        }
        for part in split_top(&s[open + 1..s.len() - 1]) {
            parse_use(krate, part, &p, depth + 1, uses);
        }
        return;
    }
    if s == "*" {
        uses.globs.push(prefix.to_vec());
        return;
    }
    let (name, alias) = match s.split_once(" as ") {
        Some((n, a)) => (n.trim(), Some(a.trim().to_owned())),
        None => (s, None),
    };
    let mut full = prefix.to_vec();
    if prefix.is_empty() {
        full = path_of(krate, name);
    } else if name != "self" {
        full.extend(
            name.split("::")
                .filter(|x| !x.is_empty())
                .map(str::to_owned),
        );
    }
    if name.ends_with("::*") {
        full.pop();
        uses.globs.push(full);
        return;
    }
    let Some(last) = full.last().cloned() else {
        return;
    };
    let key = alias.unwrap_or(last);
    if key != "_" {
        uses.aliases.insert(key, full);
    }
}
fn is_skipped(attrs: &[String]) -> bool {
    attrs.iter().any(|a| {
        let a: String = a.chars().filter(|c| !c.is_whitespace()).collect();
        a == "#[test]" || a.contains("cfg(test)")
    })
}
fn collect_items(
    list: Node<'_>,
    src: &[u8],
    krate: &str,
    impl_ty: Option<&str>,
    out: &mut Parsed,
    depth: usize,
) {
    if depth > 64 {
        return;
    }
    let mut attrs: Vec<String> = Vec::new();
    let mut c = list.walk();
    for n in list.children(&mut c) {
        match n.kind() {
            "attribute_item" => {
                attrs.push(text(src, n));
                continue;
            }
            "function_item" if !is_skipped(&attrs) => {
                if let Some(name) = n.child_by_field_name("name") {
                    let name = text(src, name);
                    let name = match impl_ty {
                        Some(t) => format!("{t}::{name}"),
                        None => name,
                    };
                    let mut cc = n.walk();
                    let public = n
                        .children(&mut cc)
                        .any(|x| x.kind() == "visibility_modifier");
                    out.items
                        .push(Item::Func(name, public, n.start_byte(), n.end_byte()));
                }
            }
            "impl_item" if !is_skipped(&attrs) => {
                let ty = n
                    .child_by_field_name("type")
                    .and_then(|t| first_type_ident(t, src));
                if let Some(body) = n.child_by_field_name("body") {
                    collect_items(body, src, krate, ty.as_deref().or(impl_ty), out, depth + 1);
                }
            }
            "trait_item" if !is_skipped(&attrs) => {
                let name = n.child_by_field_name("name").map(|x| text(src, x));
                if let Some(body) = n.child_by_field_name("body") {
                    collect_items(
                        body,
                        src,
                        krate,
                        name.as_deref().or(impl_ty),
                        out,
                        depth + 1,
                    );
                }
            }
            "mod_item" if !is_skipped(&attrs) => {
                if let Some(body) = n.child_by_field_name("body") {
                    collect_items(body, src, krate, None, out, depth + 1);
                }
            }
            "use_declaration" => {
                if let Some(arg) = n.child_by_field_name("argument") {
                    let t = text(src, arg)
                        .split_whitespace()
                        .collect::<Vec<_>>()
                        .join(" ");
                    // Keep the spaces of `a as b` only.
                    let t = t
                        .replace(" ::", "::")
                        .replace(":: ", "::")
                        .replace("{ ", "{")
                        .replace(" }", "}")
                        .replace(" ,", ",")
                        .replace(", ", ",");
                    parse_use(krate, &t, &[], 0, &mut out.uses);
                }
            }
            "extern_crate_declaration" => {
                if let Some(name) = n.child_by_field_name("name") {
                    let name = norm(&text(src, name));
                    let alias = n
                        .child_by_field_name("alias")
                        .map_or_else(|| name.clone(), |a| text(src, a));
                    out.uses.aliases.insert(alias, vec![name]);
                }
            }
            "const_item" | "static_item" | "macro_invocation" if !is_skipped(&attrs) => {
                out.items.push(Item::Init(n.start_byte(), n.end_byte()));
            }
            _ => {}
        }
        attrs.clear();
    }
}
fn parse_file(src: &[u8], krate: &str, own: bool, bin: bool) -> Option<(Parsed, bool)> {
    let mut parser = Parser::new();
    parser
        .set_language(&tree_sitter_rust::LANGUAGE.into())
        .ok()?;
    let tree = parser.parse(src, None)?;
    let root = tree.root_node();
    let mut p = Parsed {
        krate: krate.to_owned(),
        own,
        bin,
        items: Vec::new(),
        uses: FileUses {
            aliases: HashMap::new(),
            globs: Vec::new(),
        },
        masked: mask(src, root, MASKED),
    };
    collect_items(root, src, krate, None, &mut p, 0);
    Some((p, root.has_error()))
}
/// Full paths a scanned path may stand for.
fn expand(krate: &str, uses: &FileUses, segs: &[String]) -> Vec<Vec<String>> {
    let first = segs[0].as_str();
    let rest = &segs[1..];
    match first {
        "crate" | "self" | "super" => vec![crate_path(krate, segs.to_vec())],
        "Self" => vec![
            std::iter::once(krate.to_owned())
                .chain(rest.iter().cloned())
                .collect(),
        ],
        _ => {
            if let Some(full) = uses.aliases.get(first) {
                return vec![full.iter().chain(rest.iter()).cloned().collect()];
            }
            let mut v = vec![segs.to_vec()];
            for g in &uses.globs {
                v.push(g.iter().chain(segs.iter()).cloned().collect());
            }
            v
        }
    }
}
impl RustProject {
    pub(super) fn build(s: &Sources, deadline: Instant) -> Result<Option<RustProject>, Timeout> {
        let mut files: Vec<Parsed> = Vec::new();
        let mut incomplete = s.truncated;
        let mut bytes = 0usize;
        for f in &s.rs_files {
            if Instant::now() > deadline {
                return Err(Timeout);
            }
            let Some(krate) = s.crate_of(f) else {
                incomplete |= !f.vendored;
                continue;
            };
            let Ok(src) = std::fs::read(&f.abs) else {
                incomplete = true;
                continue;
            };
            bytes += src.len();
            if bytes > super::MAX_TOTAL_BYTES {
                incomplete = true;
                break;
            }
            let rel = f.rel.to_string_lossy().replace('\\', "/");
            let bin = rel.ends_with("src/main.rs") || rel.contains("src/bin/");
            match parse_file(&src, &norm(&krate), !f.vendored, bin) {
                Some((p, err)) => {
                    incomplete |= err && !f.vendored;
                    files.push(p);
                }
                None => incomplete = true,
            }
        }
        if !files.iter().any(|f| f.own) {
            return Ok(None);
        }
        let mut p = RustProject {
            nodes: Vec::new(),
            by_name: HashMap::new(),
            by_method: HashMap::new(),
            inits: HashMap::new(),
            roots: Vec::new(),
            crates: files.iter().map(|f| f.krate.clone()).collect(),
            closed: s.rust_vendor_complete,
            incomplete,
            reached: None,
        };
        let have_bin = files.iter().any(|f| f.own && f.bin);
        for f in &files {
            for item in &f.items {
                if Instant::now() > deadline {
                    return Err(Timeout);
                }
                let (name, public, start, end) = match item {
                    Item::Func(n, public, a, b) => (Some(n.as_str()), *public, *a, *b),
                    Item::Init(a, b) => (None, false, *a, *b),
                };
                let body = &f.masked[start..end.min(f.masked.len())];
                let mut refs = Vec::new();
                let mut members = Vec::new();
                for t in scan(body, true) {
                    match t {
                        Tok::Path { segs, .. } => {
                            for full in expand(&f.krate, &f.uses, &segs) {
                                let n = full.len();
                                let prev = if n >= 2 {
                                    full[n - 2].clone()
                                } else {
                                    String::new()
                                };
                                refs.push((full[0].clone(), full[n - 1].clone(), prev));
                            }
                        }
                        Tok::Member { name, .. } => members.push(name),
                    }
                }
                refs.sort();
                refs.dedup();
                members.sort();
                members.dedup();
                let idx = p.nodes.len();
                p.nodes.push(RNode {
                    krate: f.krate.clone(),
                    refs,
                    members,
                });
                let Some(fname) = name else {
                    p.inits.entry(f.krate.clone()).or_default().push(idx);
                    continue;
                };
                p.by_name
                    .entry((f.krate.clone(), fname.to_owned()))
                    .or_default()
                    .push(idx);
                if let Some((_, m)) = fname.rsplit_once("::") {
                    p.by_method.entry(m.to_owned()).or_default().push(idx);
                }
                if f.own && (f.bin && fname == "main" || !have_bin && public) {
                    p.roots.push(idx);
                }
            }
        }
        let own: HashSet<&str> = files
            .iter()
            .filter(|f| f.own)
            .map(|f| f.krate.as_str())
            .collect();
        for k in own {
            if let Some(v) = p.inits.get(k) {
                p.roots.extend(v.iter().copied());
            }
        }
        Ok(Some(p))
    }
    fn walk(&self, deadline: Instant) -> Result<Reached, Timeout> {
        let mut r = Reached {
            nodes: HashSet::new(),
            refs: HashSet::new(),
            member_crates: HashMap::new(),
        };
        let mut queue = self.roots.clone();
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
            let mut mentioned: HashSet<&str> = HashSet::new();
            for (k, last, prev) in &node.refs {
                r.refs.insert((k.clone(), last.clone(), prev.clone()));
                let krate = if self.crates.contains(k) {
                    k
                } else {
                    &node.krate
                };
                if self.crates.contains(k) {
                    mentioned.insert(k);
                    push(self.inits.get(k));
                }
                push(self.by_name.get(&(krate.clone(), last.clone())));
                if !prev.is_empty() {
                    push(
                        self.by_name
                            .get(&(krate.clone(), format!("{prev}::{last}"))),
                    );
                }
            }
            mentioned.insert(&node.krate);
            for m in &node.members {
                push(self.by_method.get(m));
                let set = r.member_crates.entry(m.clone()).or_default();
                for k in &mentioned {
                    set.insert((*k).to_owned());
                }
                for (k, _, _) in &node.refs {
                    set.insert(k.clone());
                }
            }
        }
        Ok(r)
    }
    pub(super) fn verdict(
        &mut self,
        functions: &[String],
        deadline: Instant,
    ) -> Result<Verdict, Timeout> {
        if self.reached.is_none() {
            self.reached = Some(self.walk(deadline)?);
        }
        let r = self.reached.as_ref().unwrap_or_else(|| unreachable!());
        let hit = functions.iter().any(|f| {
            let segs = path_of("", f);
            let n = segs.len();
            if n < 2 {
                return false;
            }
            let (krate, last) = (norm(&segs[0]), segs[n - 1].clone());
            let method_of = (n >= 3 && segs[n - 2].chars().next().is_some_and(char::is_uppercase))
                .then(|| segs[n - 2].clone());
            let prev = method_of.clone().unwrap_or_default();
            let by_ref = r
                .refs
                .iter()
                .any(|(k, l, p)| *k == krate && *l == last && (method_of.is_none() || *p == prev));
            let node_name = method_of
                .as_ref()
                .map_or(last.clone(), |t| format!("{t}::{last}"));
            let by_node = self
                .by_name
                .get(&(krate.clone(), node_name))
                .is_some_and(|v| v.iter().any(|i| r.nodes.contains(i)));
            let by_member = method_of.is_some()
                && r.member_crates
                    .get(&last)
                    .is_some_and(|set| set.contains(&krate));
            by_ref || by_node || by_member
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
    fn uses(src: &str) -> FileUses {
        let mut u = FileUses {
            aliases: HashMap::new(),
            globs: Vec::new(),
        };
        parse_use("me", src, &[], 0, &mut u);
        u
    }
    #[test]
    fn use_trees_map_names_to_paths() {
        let u = uses("time::{OffsetDateTime, format_description::parse as p, self}");
        assert_eq!(u.aliases["OffsetDateTime"], ["time", "OffsetDateTime"]);
        assert_eq!(u.aliases["p"], ["time", "format_description", "parse"]);
        assert_eq!(u.aliases["time"], ["time"]);
        let u = uses("crate::util::*");
        assert_eq!(u.globs, [vec!["me".to_owned(), "util".to_owned()]]);
    }
}
