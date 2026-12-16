//! Function-level Call_Graph of the cross-file pass (sast-summaries-once,
//! Req 3.1).
//!
//! Nodes are the functions each Linked_File defines, keyed like summaries by
//! `(name, arity)`, plus one top-level node per file for the code outside
//! any named function. An edge goes from the node that makes a call to every
//! node whose summary the call can read: a same-file function of that name
//! and arity (looked up first, as the taint analysis does) and the functions
//! of other files that [`Linker::targets`] resolves (read while the same-file
//! summary does not exist yet).
//!
//! A file whose functions are not known (it could not be walked) is opaque: it has only its top-level node,
//! which stands for the whole file. Its calls, known by name only, reach
//! every arity of the name; a call into it reaches its top-level node.
//!
//! Nodes are ordered by file index, then key, the top-level node first, so
//! the graph is the same on every run.
use crate::cross::{CallSite, Linker};
use crate::matcher::FileCtx;
use crate::taint::{SumKey, fn_key, local_callee};
use serde::{Deserialize, Serialize};
use std::collections::{BTreeMap, BTreeSet, HashMap};
use std::ops::Range;
use tree_sitter::Node;
/// One call made by a function, as Pass_1 saw it.
#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
pub(crate) struct FnCall {
    /// The callee path with its first segment replaced through the import
    /// table ([`FileCtx::raw_target`]).
    pub raw: Option<String>,
    /// The callee path as written.
    pub written: String,
    /// The same-file function name the call names, if it can name one.
    pub local: Option<String>,
    /// Arguments plus keyword arguments, as the summary lookup counts them.
    pub arity: usize,
}
/// The functions of one file and the calls each makes.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub(crate) struct Outline {
    /// Calls of each named function. Functions sharing a key share a summary,
    /// so they share an entry here.
    pub fns: BTreeMap<SumKey, BTreeSet<FnCall>>,
    /// Calls outside any named function.
    pub top: BTreeSet<FnCall>,
}
/// Reads the outline of a walked file. A call belongs to the innermost
/// enclosing named function; an anonymous function's calls belong to the
/// named function around it, or to the top level.
pub(crate) fn outline(ctx: &FileCtx) -> Outline {
    let keys: HashMap<usize, Option<SumKey>> = ctx
        .functions
        .iter()
        .map(|&f| (f.id(), fn_key(ctx, f).0))
        .collect();
    let mut out = Outline::default();
    for &f in &ctx.functions {
        if let Some(Some(k)) = keys.get(&f.id()) {
            out.fns.entry(k.clone()).or_default();
        }
    }
    let owner = |n: Node| -> Option<&SumKey> {
        let mut cur = n.parent();
        while let Some(p) = cur {
            if let Some(Some(k)) = keys.get(&p.id()) {
                return Some(k);
            }
            cur = p.parent();
        }
        None
    };
    for c in &ctx.calls {
        let Some(path) = c.path.as_deref() else {
            continue;
        };
        let call = FnCall {
            raw: ctx.raw_target(path),
            written: path.to_owned(),
            local: local_callee(ctx.language, path),
            arity: c.args.len() + c.kwargs.len(),
        };
        match owner(c.node) {
            Some(k) => {
                out.fns.entry(k.clone()).or_default().insert(call);
            }
            None => {
                out.top.insert(call);
            }
        }
    }
    out
}
/// A Call_Graph node: a function of a file, or the file's top level (`key`
/// is `None`).
#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Hash)]
pub(crate) struct FnId {
    pub file: usize,
    pub key: Option<SumKey>,
}
/// The function-level Call_Graph.
#[derive(Debug, Clone, Default)]
pub(crate) struct CallGraph {
    nodes: Vec<FnId>,
    /// Nodes of file `f` are `first[f]..first[f + 1]`.
    first: Vec<usize>,
    /// Callees of each node, sorted, without repeats.
    callees: Vec<Vec<usize>>,
    /// Files with only their top-level node (functions unknown).
    opaque: Vec<bool>,
}
impl CallGraph {
    /// The nodes of the files, without edges. `outlines[f]` is `None` for an
    /// opaque file.
    pub fn new(outlines: &[Option<&Outline>]) -> CallGraph {
        let mut nodes = Vec::new();
        let mut first = Vec::with_capacity(outlines.len() + 1);
        let mut opaque = Vec::with_capacity(outlines.len());
        for (file, o) in outlines.iter().enumerate() {
            first.push(nodes.len());
            opaque.push(o.is_none());
            nodes.push(FnId { file, key: None });
            if let Some(o) = o {
                nodes.extend(o.fns.keys().map(|k| FnId {
                    file,
                    key: Some(k.clone()),
                }));
            }
        }
        first.push(nodes.len());
        CallGraph {
            callees: vec![Vec::new(); nodes.len()],
            nodes,
            first,
            opaque,
        }
    }
    /// Nodes and edges, resolved on one thread.
    #[cfg(test)]
    pub fn build(linker: &Linker, outlines: &[Option<&Outline>], sites: &[Vec<CallSite>]) -> Self {
        let mut g = CallGraph::new(outlines);
        for (f, o) in outlines.iter().enumerate() {
            let s = sites.get(f).map_or(&[][..], Vec::as_slice);
            let got = g.resolve(linker, f, *o, s, true);
            g.set_callees(f, got);
        }
        g
    }
    /// The callees of each node of file `file`, in node order. `outline` is
    /// the file's outline (`None`: opaque, `sites` are its calls); with
    /// `cross` false only same-file calls are resolved (the file links to no
    /// other file).
    pub fn resolve(
        &self,
        linker: &Linker,
        file: usize,
        outline: Option<&Outline>,
        sites: &[CallSite],
        cross: bool,
    ) -> Vec<Vec<usize>> {
        // Functions of one file repeat calls: resolve each path once.
        let mut memo: HashMap<CallSite, Vec<(usize, String)>> = HashMap::new();
        let mut targets = |raw: Option<&str>, written: &str| -> Vec<(usize, String)> {
            if !cross {
                return Vec::new();
            }
            memo.entry((raw.map(str::to_owned), written.to_owned()))
                .or_insert_with(|| linker.targets(file, raw, written))
                .clone()
        };
        let Some(o) = outline else {
            // Opaque: the arity is not known, so every arity of the name.
            let mut out = BTreeSet::new();
            for (raw, written) in sites {
                for (t, name) in targets(raw.as_deref(), written) {
                    out.extend(self.named(t, &name));
                }
            }
            return vec![out.into_iter().collect()];
        };
        let mut calls_of = |calls: &BTreeSet<FnCall>| -> Vec<usize> {
            let mut out = BTreeSet::new();
            for c in calls {
                let local = c
                    .local
                    .as_ref()
                    .and_then(|n| self.node(file, &(n.clone(), c.arity)));
                // The same-file function is looked up first. Until its
                // summary exists (the first intra-file round of
                // Reference_Mode) the call falls back to the cross-file
                // targets, so they are callees too.
                out.extend(local);
                for (t, name) in targets(c.raw.as_deref(), &c.written) {
                    if self.opaque[t] {
                        out.insert(self.first[t]);
                    } else if let Some(n) = self.node(t, &(name, c.arity)) {
                        out.insert(n);
                    }
                }
            }
            out.into_iter().collect()
        };
        let mut out = Vec::with_capacity(o.fns.len() + 1);
        out.push(calls_of(&o.top));
        for calls in o.fns.values() {
            out.push(calls_of(calls));
        }
        out
    }
    /// Sets the callees of the nodes of `file`, as [`CallGraph::resolve`]
    /// returned them.
    pub fn set_callees(&mut self, file: usize, callees: Vec<Vec<usize>>) {
        for (n, c) in self.nodes_of(file).zip(callees) {
            self.callees[n] = c;
        }
    }
    /// The node of function `key` in `file`.
    pub fn node(&self, file: usize, key: &SumKey) -> Option<usize> {
        let r = self.nodes_of(file);
        let start = r.start + 1;
        let slice = self.nodes.get(start..r.end)?;
        slice
            .binary_search_by(|n| {
                n.key
                    .as_ref()
                    .map_or(std::cmp::Ordering::Less, |k| k.cmp(key))
            })
            .ok()
            .map(|i| start + i)
    }
    /// The nodes a call of `name` with unknown arity reaches in `file`.
    fn named(&self, file: usize, name: &str) -> Vec<usize> {
        if self.opaque[file] {
            return vec![self.first[file]];
        }
        self.nodes_of(file)
            .filter(|&n| self.nodes[n].key.as_ref().is_some_and(|k| k.0 == name))
            .collect()
    }
    /// Node indices of `file`; the first is its top-level node.
    pub fn nodes_of(&self, file: usize) -> Range<usize> {
        match (self.first.get(file), self.first.get(file + 1)) {
            (Some(&a), Some(&b)) => a..b,
            _ => 0..0,
        }
    }
    pub fn nodes(&self) -> &[FnId] {
        &self.nodes
    }
    pub fn callees(&self, node: usize) -> &[usize] {
        self.callees.get(node).map_or(&[], Vec::as_slice)
    }
    /// True when the functions of `file` are not known.
    pub fn is_opaque(&self, file: usize) -> bool {
        self.opaque.get(file).copied().unwrap_or(true)
    }
    /// Number of function nodes (top-level nodes not counted).
    pub fn functions(&self) -> usize {
        self.nodes.len() - self.opaque.len()
    }
    #[cfg(test)]
    pub fn edge_count(&self) -> usize {
        self.callees.iter().map(Vec::len).sum()
    }
}
#[cfg(test)]
mod tests {
    use super::*;
    use crate::lang::Language;
    use crate::parse::parse;
    fn outline_of(lang: Language, src: &str) -> Outline {
        let p = parse(lang, src.as_bytes()).unwrap();
        let fc = FileCtx::new(&p, src.as_bytes(), false);
        outline(&fc)
    }
    fn linker(files: &[(&str, Language, &Outline)]) -> Linker {
        let paths: Vec<(&str, Language)> = files.iter().map(|(p, l, _)| (*p, *l)).collect();
        let mut l = Linker::new(&paths);
        for (i, (_, _, o)) in files.iter().enumerate() {
            l.set_defs(i, o.fns.keys().map(|k| k.0.clone()).collect());
        }
        l
    }
    fn id(file: usize, key: Option<(&str, usize)>) -> FnId {
        FnId {
            file,
            key: key.map(|(n, a)| (n.to_owned(), a)),
        }
    }
    /// Edges as `(caller, callee)` node ids.
    fn edges(g: &CallGraph) -> Vec<(FnId, FnId)> {
        let mut out = Vec::new();
        for (n, id) in g.nodes().iter().enumerate() {
            for &c in g.callees(n) {
                out.push((id.clone(), g.nodes()[c].clone()));
            }
        }
        out
    }
    #[test]
    fn outline_assigns_calls_to_functions() {
        let o = outline_of(
            Language::Python,
            "import os\n\
             def a(x):\n    return b(x, 1)\n\
             def b(x, y):\n    f = lambda z: os.system(z)\n    return x\n\
             class C:\n    def m(self, v):\n        return self.n(v)\n\
             a(1)\n",
        );
        let keys: Vec<_> = o.fns.keys().cloned().collect();
        assert_eq!(
            keys,
            [("a".into(), 1), ("b".into(), 2), ("m".into(), 1)],
            "self is not a parameter"
        );
        let calls = |k: (&str, usize)| -> Vec<(String, usize)> {
            o.fns[&(k.0.to_owned(), k.1)]
                .iter()
                .map(|c| (c.written.clone(), c.arity))
                .collect()
        };
        assert_eq!(calls(("a", 1)), [("b".to_owned(), 2)]);
        // The lambda's call belongs to the function around it.
        assert_eq!(calls(("b", 2)), [("os.system".to_owned(), 1)]);
        assert_eq!(calls(("m", 1)), [("self.n".to_owned(), 1)]);
        let top: Vec<_> = o.top.iter().map(|c| c.written.as_str()).collect();
        assert_eq!(top, ["a"]);
    }
    #[test]
    fn builds_same_file_and_cross_file_edges_in_order() {
        let main = outline_of(
            Language::Python,
            "from helpers import run\n\
             def handler(req):\n    return run(req)\n\
             def loop(n):\n    return loop(n)\n\
             handler(1)\n",
        );
        let helpers = outline_of(
            Language::Python,
            "import os\n\
             def run(x):\n    return os.system(x)\n\
             def run2(x, y):\n    return run(x)\n",
        );
        let files = [
            ("main.py", Language::Python, &main),
            ("helpers.py", Language::Python, &helpers),
        ];
        let l = linker(&files);
        let sites = vec![Vec::new(), Vec::new()];
        let g = CallGraph::build(&l, &[Some(&main), Some(&helpers)], &sites);
        assert_eq!(
            g.nodes(),
            [
                id(0, None),
                id(0, Some(("handler", 1))),
                id(0, Some(("loop", 1))),
                id(1, None),
                id(1, Some(("run", 1))),
                id(1, Some(("run2", 2))),
            ]
        );
        assert_eq!(g.functions(), 4);
        assert_eq!(
            edges(&g),
            [
                (id(0, None), id(0, Some(("handler", 1)))),
                (id(0, Some(("handler", 1))), id(1, Some(("run", 1)))),
                (id(0, Some(("loop", 1))), id(0, Some(("loop", 1)))),
                (id(1, Some(("run2", 2))), id(1, Some(("run", 1)))),
            ]
        );
        assert_eq!(g.edge_count(), 4);
        assert_eq!(g.node(1, &("run".into(), 1)), Some(4));
        assert_eq!(g.node(1, &("run".into(), 2)), None);
    }
    #[test]
    fn arity_must_match() {
        let main = outline_of(
            Language::Python,
            "from helpers import run\ndef h(a):\n    return run(a, a)\n",
        );
        let helpers = outline_of(Language::Python, "def run(x):\n    return x\n");
        let files = [
            ("main.py", Language::Python, &main),
            ("helpers.py", Language::Python, &helpers),
        ];
        let l = linker(&files);
        let g = CallGraph::build(&l, &[Some(&main), Some(&helpers)], &[vec![], vec![]]);
        assert_eq!(g.edge_count(), 0);
    }
    #[test]
    fn opaque_files_have_one_node_and_name_level_edges() {
        let helpers = outline_of(
            Language::Python,
            "def run(x):\n    return x\ndef run(x, y):\n    return y\n",
        );
        let lib = Outline::default();
        let files = [
            ("main.py", Language::Python, &Outline::default()),
            ("helpers.py", Language::Python, &helpers),
            ("lib.py", Language::Python, &lib),
        ];
        let mut l = linker(&files);
        l.set_defs(2, ["go".to_owned()].into_iter().collect());
        // main.py is opaque: its calls come from the file-level call sites.
        let sites = vec![
            vec![
                (Some("helpers.run".to_owned()), "run".to_owned()),
                (Some("lib.go".to_owned()), "go".to_owned()),
            ],
            Vec::new(),
            Vec::new(),
        ];
        let g = CallGraph::build(&l, &[None, Some(&helpers), None], &sites);
        assert!(g.is_opaque(0) && !g.is_opaque(1) && g.is_opaque(2));
        assert_eq!(g.nodes_of(0), 0..1);
        assert_eq!(g.functions(), 2);
        assert_eq!(
            edges(&g),
            [
                (id(0, None), id(1, Some(("run", 1)))),
                (id(0, None), id(1, Some(("run", 2)))),
                (id(0, None), id(2, None)),
            ]
        );
    }
    #[test]
    fn same_file_definition_wins_over_import() {
        let main = outline_of(
            Language::Go,
            "package main\nfunc helper(x string) string { return x }\nfunc main() { helper(\"a\") }\n",
        );
        let util = outline_of(
            Language::Go,
            "package main\nfunc helper(x string) string { return x }\n",
        );
        let files = [
            ("cmd/main.go", Language::Go, &main),
            ("cmd/util.go", Language::Go, &util),
        ];
        let l = linker(&files);
        let g = CallGraph::build(&l, &[Some(&main), Some(&util)], &[vec![], vec![]]);
        assert_eq!(
            edges(&g),
            [(id(0, Some(("main", 0))), id(0, Some(("helper", 1))))]
        );
    }
}
