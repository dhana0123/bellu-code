//! Per-language adapters: grammar node kinds mapped to a small common
//! vocabulary (design: SAST_Engine, `LangAdapter`). Direct tree-sitter
//! matching, no generic-AST layer.

use std::borrow::Cow;
use std::collections::BTreeMap;

use tree_sitter::Node;

use crate::lang::Language;

/// Local name to canonical dotted path, file level only (Req 18.10 for [M]
/// intra-file use). `import os.path` records both `os` and `os.path`.
pub type AliasTable = BTreeMap<String, String>;

/// A call, constructor call or method call in the common vocabulary.
#[derive(Debug, Clone)]
pub struct Call<'t> {
    pub node: Node<'t>,
    /// The callee expression (`os.system` in `os.system(x)`).
    pub callee: Node<'t>,
    /// Dotted callee text when the callee is a plain name chain
    /// (`a.b.c`), `None` for computed callees such as `f()()` or `a[0].b()`.
    pub path: Option<String>,
    /// Object the method is called on, when there is one.
    pub receiver: Option<Node<'t>>,
    pub args: Vec<Node<'t>>,
    /// Keyword arguments (Python only): name and value.
    pub kwargs: Vec<(String, Node<'t>)>,
}

pub trait LangAdapter: Sync {
    fn call_parts<'t>(&self, n: Node<'t>, src: &[u8]) -> Option<Call<'t>>;
    fn imports(&self, root: Node, src: &[u8]) -> AliasTable;
    /// Left and right side of an assignment or an initialised declaration.
    fn assignment<'t>(&self, n: Node<'t>) -> Option<(Node<'t>, Node<'t>)>;
    /// True for nodes that start a new function scope; scope walks stop there.
    fn function_scope(&self, n: Node) -> bool;
    /// Content of a literal with no interpolation. Escapes are not decoded.
    fn string_literal<'s>(&self, n: Node, src: &'s [u8]) -> Option<Cow<'s, str>>;
}

pub fn adapter_for(language: Language) -> &'static dyn LangAdapter {
    match language {
        Language::JavaScript | Language::TypeScript | Language::Tsx => &JsAdapter,
        Language::Python => &PyAdapter,
        Language::Go => &GoAdapter,
        Language::Java => &JavaAdapter,
        Language::Php => &PhpAdapter,
        Language::Ruby => &RubyAdapter,
        Language::CSharp => &CSharpAdapter,
    }
}

// ---- shared helpers ----

fn text<'s>(n: Node, src: &'s [u8]) -> Option<&'s str> {
    n.utf8_text(src).ok()
}

fn named_args<'t>(args: Option<Node<'t>>) -> Vec<Node<'t>> {
    let Some(args) = args else { return Vec::new() };
    let mut cur = args.walk();
    args.named_children(&mut cur)
        .filter(|c| !c.kind().contains("comment"))
        .collect()
}

/// Joins a chain such as `a.b.c` made only of `leaf` and `member` nodes.
/// `member` has an object field and a member-name field.
fn dotted(
    n: Node,
    src: &[u8],
    leaves: &[&str],
    member: &[&str],
    obj: &str,
    name: &str,
) -> Option<String> {
    let k = n.kind();
    if leaves.contains(&k) {
        return text(n, src).map(str::to_owned);
    }
    if member.contains(&k) {
        let o = dotted(n.child_by_field_name(obj)?, src, leaves, member, obj, name)?;
        let m = text(n.child_by_field_name(name)?, src)?;
        return Some(format!("{o}.{m}"));
    }
    None
}

/// Strips an optional letter prefix and one pair of quotes (single, double,
/// triple, backtick). `None` when the text is not quoted.
fn unquote(t: &str, prefix: bool) -> Option<&str> {
    let t = if prefix {
        t.trim_start_matches(|c: char| c.is_ascii_alphabetic())
    } else {
        t
    };
    for q in ["\"\"\"", "'''", "\"", "'", "`"] {
        if let Some(rest) = t.strip_prefix(q) {
            return rest.strip_suffix(q);
        }
    }
    None
}

fn has_child_kind(n: Node, kind: &str) -> bool {
    let mut cur = n.walk();
    n.children(&mut cur).any(|c| c.kind() == kind)
}

/// Last path segment of an import path (`a/b/c` or `a.b.c` gives `c`).
fn last_segment(p: &str) -> &str {
    p.rsplit(['/', '.']).next().unwrap_or(p)
}

// ---- JavaScript / TypeScript / TSX ----

struct JsAdapter;

const JS_LEAVES: &[&str] = &["identifier", "property_identifier", "this", "super"];
const JS_MEMBER: &[&str] = &["member_expression"];

impl JsAdapter {
    fn module_name(n: Node, src: &[u8]) -> Option<String> {
        let t = text(n, src)?;
        unquote(t, false).map(str::to_owned)
    }

    fn require_target(n: Node, src: &[u8]) -> Option<String> {
        if n.kind() != "call_expression" {
            return None;
        }
        let f = n.child_by_field_name("function")?;
        if text(f, src)? != "require" {
            return None;
        }
        let args = named_args(n.child_by_field_name("arguments"));
        match args.as_slice() {
            [a] if a.kind() == "string" => Self::module_name(*a, src),
            _ => None,
        }
    }

    fn import_clause(clause: Node, module: &str, src: &[u8], out: &mut AliasTable) {
        let mut cur = clause.walk();
        for c in clause.named_children(&mut cur) {
            match c.kind() {
                "identifier" => {
                    if let Some(l) = text(c, src) {
                        out.insert(l.to_owned(), format!("{module}.default"));
                    }
                }
                "namespace_import" => {
                    let mut k = c.walk();
                    if let Some(id) = c.named_children(&mut k).find(|x| x.kind() == "identifier")
                        && let Some(l) = text(id, src)
                    {
                        out.insert(l.to_owned(), module.to_owned());
                    }
                }
                "named_imports" => {
                    let mut k = c.walk();
                    for spec in c.named_children(&mut k) {
                        if spec.kind() != "import_specifier" {
                            continue;
                        }
                        let Some(name) =
                            spec.child_by_field_name("name").and_then(|x| text(x, src))
                        else {
                            continue;
                        };
                        let local = spec
                            .child_by_field_name("alias")
                            .and_then(|x| text(x, src))
                            .unwrap_or(name);
                        out.insert(local.to_owned(), format!("{module}.{name}"));
                    }
                }
                _ => {}
            }
        }
    }

    fn declarator(d: Node, src: &[u8], out: &mut AliasTable) {
        let (Some(name), Some(value)) = (
            d.child_by_field_name("name"),
            d.child_by_field_name("value"),
        ) else {
            return;
        };
        let Some(module) = Self::require_target(value, src) else {
            return;
        };
        match name.kind() {
            "identifier" => {
                if let Some(l) = text(name, src) {
                    out.insert(l.to_owned(), module);
                }
            }
            "object_pattern" => {
                let mut cur = name.walk();
                for p in name.named_children(&mut cur) {
                    match p.kind() {
                        "shorthand_property_identifier_pattern" => {
                            if let Some(l) = text(p, src) {
                                out.insert(l.to_owned(), format!("{module}.{l}"));
                            }
                        }
                        "pair_pattern" => {
                            let key = p.child_by_field_name("key").and_then(|x| text(x, src));
                            let val = p.child_by_field_name("value");
                            if let (Some(k), Some(v)) = (key, val)
                                && v.kind() == "identifier"
                                && let Some(l) = text(v, src)
                            {
                                out.insert(l.to_owned(), format!("{module}.{k}"));
                            }
                        }
                        _ => {}
                    }
                }
            }
            _ => {}
        }
    }
}

impl LangAdapter for JsAdapter {
    fn call_parts<'t>(&self, n: Node<'t>, src: &[u8]) -> Option<Call<'t>> {
        let callee = match n.kind() {
            "call_expression" => n.child_by_field_name("function")?,
            "new_expression" => n.child_by_field_name("constructor")?,
            _ => return None,
        };
        let receiver = (callee.kind() == "member_expression")
            .then(|| callee.child_by_field_name("object"))
            .flatten();
        Some(Call {
            node: n,
            callee,
            path: dotted(callee, src, JS_LEAVES, JS_MEMBER, "object", "property"),
            receiver,
            args: named_args(n.child_by_field_name("arguments")),
            kwargs: Vec::new(),
        })
    }

    fn imports(&self, root: Node, src: &[u8]) -> AliasTable {
        let mut out = AliasTable::new();
        let mut cur = root.walk();
        for st in root.named_children(&mut cur) {
            match st.kind() {
                "import_statement" => {
                    let Some(module) = st
                        .child_by_field_name("source")
                        .and_then(|s| Self::module_name(s, src))
                    else {
                        continue;
                    };
                    let mut k = st.walk();
                    for c in st.named_children(&mut k) {
                        if c.kind() == "import_clause" {
                            Self::import_clause(c, &module, src, &mut out);
                        }
                    }
                }
                "lexical_declaration" | "variable_declaration" => {
                    let mut k = st.walk();
                    for d in st.named_children(&mut k) {
                        if d.kind() == "variable_declarator" {
                            Self::declarator(d, src, &mut out);
                        }
                    }
                }
                _ => {}
            }
        }
        out
    }

    fn assignment<'t>(&self, n: Node<'t>) -> Option<(Node<'t>, Node<'t>)> {
        match n.kind() {
            "assignment_expression" => Some((
                n.child_by_field_name("left")?,
                n.child_by_field_name("right")?,
            )),
            "variable_declarator" => Some((
                n.child_by_field_name("name")?,
                n.child_by_field_name("value")?,
            )),
            _ => None,
        }
    }

    fn function_scope(&self, n: Node) -> bool {
        matches!(
            n.kind(),
            "function_declaration"
                | "function_expression"
                | "generator_function"
                | "generator_function_declaration"
                | "arrow_function"
                | "method_definition"
        )
    }

    fn string_literal<'s>(&self, n: Node, src: &'s [u8]) -> Option<Cow<'s, str>> {
        match n.kind() {
            "string" => unquote(text(n, src)?, false).map(Cow::Borrowed),
            "template_string" => {
                if has_child_kind(n, "template_substitution") {
                    return None;
                }
                unquote(text(n, src)?, false).map(Cow::Borrowed)
            }
            _ => None,
        }
    }
}

// ---- Python ----

struct PyAdapter;

impl LangAdapter for PyAdapter {
    fn call_parts<'t>(&self, n: Node<'t>, src: &[u8]) -> Option<Call<'t>> {
        if n.kind() != "call" {
            return None;
        }
        let callee = n.child_by_field_name("function")?;
        let receiver = (callee.kind() == "attribute")
            .then(|| callee.child_by_field_name("object"))
            .flatten();
        let mut args = Vec::new();
        let mut kwargs = Vec::new();
        for a in named_args(n.child_by_field_name("arguments")) {
            if a.kind() == "keyword_argument"
                && let (Some(k), Some(v)) = (
                    a.child_by_field_name("name").and_then(|k| text(k, src)),
                    a.child_by_field_name("value"),
                )
            {
                kwargs.push((k.to_owned(), v));
            } else {
                args.push(a);
            }
        }
        Some(Call {
            node: n,
            callee,
            path: dotted(
                callee,
                src,
                &["identifier"],
                &["attribute"],
                "object",
                "attribute",
            ),
            receiver,
            args,
            kwargs,
        })
    }

    fn imports(&self, root: Node, src: &[u8]) -> AliasTable {
        let mut out = AliasTable::new();
        let mut cur = root.walk();
        for st in root.named_children(&mut cur) {
            match st.kind() {
                "import_statement" => {
                    let mut k = st.walk();
                    for c in st.named_children(&mut k) {
                        match c.kind() {
                            "dotted_name" => {
                                let Some(full) = text(c, src) else { continue };
                                out.insert(full.to_owned(), full.to_owned());
                                let root_name = full.split('.').next().unwrap_or(full);
                                out.insert(root_name.to_owned(), root_name.to_owned());
                            }
                            "aliased_import" => {
                                let name = c.child_by_field_name("name").and_then(|x| text(x, src));
                                let alias =
                                    c.child_by_field_name("alias").and_then(|x| text(x, src));
                                if let (Some(n), Some(a)) = (name, alias) {
                                    out.insert(a.to_owned(), n.to_owned());
                                }
                            }
                            _ => {}
                        }
                    }
                }
                "import_from_statement" => {
                    let Some(module_node) = st.child_by_field_name("module_name") else {
                        continue;
                    };
                    // Relative imports (`from . import x`) have no canonical path.
                    if module_node.kind() != "dotted_name" {
                        continue;
                    }
                    let Some(module) = text(module_node, src) else {
                        continue;
                    };
                    let mut k = st.walk();
                    for c in st.children_by_field_name("name", &mut k) {
                        match c.kind() {
                            "dotted_name" => {
                                if let Some(n) = text(c, src) {
                                    out.insert(n.to_owned(), format!("{module}.{n}"));
                                }
                            }
                            "aliased_import" => {
                                let name = c.child_by_field_name("name").and_then(|x| text(x, src));
                                let alias =
                                    c.child_by_field_name("alias").and_then(|x| text(x, src));
                                if let (Some(n), Some(a)) = (name, alias) {
                                    out.insert(a.to_owned(), format!("{module}.{n}"));
                                }
                            }
                            _ => {}
                        }
                    }
                }
                _ => {}
            }
        }
        out
    }

    fn assignment<'t>(&self, n: Node<'t>) -> Option<(Node<'t>, Node<'t>)> {
        if n.kind() != "assignment" {
            return None;
        }
        Some((
            n.child_by_field_name("left")?,
            n.child_by_field_name("right")?,
        ))
    }

    fn function_scope(&self, n: Node) -> bool {
        matches!(n.kind(), "function_definition" | "lambda")
    }

    fn string_literal<'s>(&self, n: Node, src: &'s [u8]) -> Option<Cow<'s, str>> {
        if n.kind() != "string" || has_child_kind(n, "interpolation") {
            return None;
        }
        unquote(text(n, src)?, true).map(Cow::Borrowed)
    }
}

// ---- Go ----

struct GoAdapter;

impl LangAdapter for GoAdapter {
    fn call_parts<'t>(&self, n: Node<'t>, src: &[u8]) -> Option<Call<'t>> {
        if n.kind() != "call_expression" {
            return None;
        }
        let callee = n.child_by_field_name("function")?;
        let receiver = (callee.kind() == "selector_expression")
            .then(|| callee.child_by_field_name("operand"))
            .flatten();
        Some(Call {
            node: n,
            callee,
            path: dotted(
                callee,
                src,
                &["identifier", "field_identifier", "package_identifier"],
                &["selector_expression"],
                "operand",
                "field",
            ),
            receiver,
            args: named_args(n.child_by_field_name("arguments")),
            kwargs: Vec::new(),
        })
    }

    fn imports(&self, root: Node, src: &[u8]) -> AliasTable {
        let mut out = AliasTable::new();
        let mut cur = root.walk();
        for st in root.named_children(&mut cur) {
            if st.kind() != "import_declaration" {
                continue;
            }
            let mut specs = Vec::new();
            let mut k = st.walk();
            for c in st.named_children(&mut k) {
                match c.kind() {
                    "import_spec" => specs.push(c),
                    "import_spec_list" => {
                        let mut j = c.walk();
                        specs.extend(
                            c.named_children(&mut j)
                                .filter(|s| s.kind() == "import_spec"),
                        );
                    }
                    _ => {}
                }
            }
            for s in specs {
                let Some(path) = s
                    .child_by_field_name("path")
                    .and_then(|p| text(p, src))
                    .and_then(|t| unquote(t, false))
                else {
                    continue;
                };
                let local = match s.child_by_field_name("name").and_then(|x| text(x, src)) {
                    Some("_" | ".") => continue,
                    Some(alias) => alias,
                    None => last_segment(path),
                };
                out.insert(local.to_owned(), path.to_owned());
            }
        }
        out
    }

    fn assignment<'t>(&self, n: Node<'t>) -> Option<(Node<'t>, Node<'t>)> {
        match n.kind() {
            "assignment_statement" | "short_var_declaration" => Some((
                n.child_by_field_name("left")?,
                n.child_by_field_name("right")?,
            )),
            "var_spec" | "const_spec" => Some((
                n.child_by_field_name("name")?,
                n.child_by_field_name("value")?,
            )),
            _ => None,
        }
    }

    fn function_scope(&self, n: Node) -> bool {
        matches!(
            n.kind(),
            "function_declaration" | "method_declaration" | "func_literal"
        )
    }

    fn string_literal<'s>(&self, n: Node, src: &'s [u8]) -> Option<Cow<'s, str>> {
        match n.kind() {
            "interpreted_string_literal" | "raw_string_literal" => {
                unquote(text(n, src)?, false).map(Cow::Borrowed)
            }
            _ => None,
        }
    }
}

// ---- Java ----

struct JavaAdapter;

impl LangAdapter for JavaAdapter {
    fn call_parts<'t>(&self, n: Node<'t>, src: &[u8]) -> Option<Call<'t>> {
        let leaves = &["identifier", "type_identifier", "this", "super"];
        match n.kind() {
            "method_invocation" => {
                let name = n.child_by_field_name("name")?;
                let receiver = n.child_by_field_name("object");
                let path = match receiver {
                    Some(r) => dotted(
                        r,
                        src,
                        leaves,
                        &["field_access", "scoped_identifier"],
                        "object",
                        "field",
                    )
                    .or_else(|| dotted(r, src, leaves, &["scoped_identifier"], "scope", "name"))
                    .and_then(|o| Some(format!("{o}.{}", text(name, src)?))),
                    None => text(name, src).map(str::to_owned),
                };
                Some(Call {
                    node: n,
                    callee: name,
                    path,
                    receiver,
                    args: named_args(n.child_by_field_name("arguments")),
                    kwargs: Vec::new(),
                })
            }
            "object_creation_expression" => {
                let ty = n.child_by_field_name("type")?;
                let path = match ty.kind() {
                    "type_identifier" => text(ty, src).map(str::to_owned),
                    "scoped_type_identifier" => text(ty, src).map(|t| t.replace(' ', "")),
                    _ => None,
                };
                Some(Call {
                    node: n,
                    callee: ty,
                    path,
                    receiver: None,
                    args: named_args(n.child_by_field_name("arguments")),
                    kwargs: Vec::new(),
                })
            }
            _ => None,
        }
    }

    fn imports(&self, root: Node, src: &[u8]) -> AliasTable {
        let mut out = AliasTable::new();
        let mut cur = root.walk();
        for st in root.named_children(&mut cur) {
            if st.kind() != "import_declaration" {
                continue;
            }
            if has_child_kind(st, "asterisk") {
                continue;
            }
            let mut k = st.walk();
            let Some(name) = st
                .named_children(&mut k)
                .find(|c| matches!(c.kind(), "scoped_identifier" | "identifier"))
                .and_then(|c| text(c, src))
            else {
                continue;
            };
            let name: String = name.split_whitespace().collect();
            out.insert(last_segment(&name).to_owned(), name.clone());
        }
        out
    }

    fn assignment<'t>(&self, n: Node<'t>) -> Option<(Node<'t>, Node<'t>)> {
        match n.kind() {
            "assignment_expression" => Some((
                n.child_by_field_name("left")?,
                n.child_by_field_name("right")?,
            )),
            "variable_declarator" => Some((
                n.child_by_field_name("name")?,
                n.child_by_field_name("value")?,
            )),
            _ => None,
        }
    }

    fn function_scope(&self, n: Node) -> bool {
        matches!(
            n.kind(),
            "method_declaration" | "constructor_declaration" | "lambda_expression"
        )
    }

    fn string_literal<'s>(&self, n: Node, src: &'s [u8]) -> Option<Cow<'s, str>> {
        if n.kind() != "string_literal" {
            return None;
        }
        unquote(text(n, src)?, false).map(Cow::Borrowed)
    }
}

// ---- PHP ----

struct PhpAdapter;

/// `\Foo\Bar` and `Foo\Bar` both give `Foo.Bar`.
fn php_name(t: &str) -> String {
    t.trim_start_matches('\\').replace('\\', ".")
}

impl PhpAdapter {
    /// Dotted text of an object expression: `$a`, `$this->db`, `Foo`.
    fn path(n: Node, src: &[u8]) -> Option<String> {
        match n.kind() {
            "variable_name" | "name" => text(n, src).map(str::to_owned),
            "qualified_name" => text(n, src).map(php_name),
            "relative_scope" => text(n, src).map(str::to_owned),
            "member_access_expression" | "nullsafe_member_access_expression" => {
                let o = Self::path(n.child_by_field_name("object")?, src)?;
                let m = text(n.child_by_field_name("name")?, src)?;
                Some(format!("{o}.{m}"))
            }
            _ => None,
        }
    }

    /// Positional and named arguments of an `arguments` node. Each
    /// `argument` wraps the expression.
    fn args<'t>(list: Option<Node<'t>>, src: &[u8]) -> (Vec<Node<'t>>, Vec<(String, Node<'t>)>) {
        let (mut args, mut kwargs) = (Vec::new(), Vec::new());
        for a in named_args(list) {
            if a.kind() != "argument" {
                args.push(a);
                continue;
            }
            let Some(value) = last_named(a) else { continue };
            match a
                .child_by_field_name("name")
                .and_then(|k| text(k, src))
                .filter(|_| value.kind() != "name" || a.named_child_count() > 1)
            {
                Some(k) => kwargs.push((k.to_owned(), value)),
                None => args.push(value),
            }
        }
        (args, kwargs)
    }

    fn intrinsic<'t>(n: Node<'t>, path: &str) -> Call<'t> {
        let mut cur = n.walk();
        // `echo $a, $b;` wraps its operands in one sequence node.
        let operands: Vec<Node> = n
            .named_children(&mut cur)
            .flat_map(|c| {
                if c.kind() == "sequence_expression" {
                    let mut k = c.walk();
                    c.named_children(&mut k).collect()
                } else {
                    vec![c]
                }
            })
            .collect();
        let args = operands
            .into_iter()
            .filter(|c| !c.kind().contains("comment"))
            .map(|c| {
                if c.kind() == "parenthesized_expression" {
                    c.named_child(0).unwrap_or(c)
                } else {
                    c
                }
            })
            .collect();
        Call {
            node: n,
            callee: n,
            path: Some(path.to_owned()),
            receiver: None,
            args,
            kwargs: Vec::new(),
        }
    }
}

/// Last named child that is not a comment.
fn last_named(n: Node) -> Option<Node> {
    let mut cur = n.walk();
    n.named_children(&mut cur)
        .filter(|c| !c.kind().contains("comment"))
        .last()
}

fn child_of_kind<'t>(n: Node<'t>, kinds: &[&str]) -> Option<Node<'t>> {
    let mut cur = n.walk();
    n.named_children(&mut cur)
        .find(|c| kinds.contains(&c.kind()))
}

impl LangAdapter for PhpAdapter {
    fn call_parts<'t>(&self, n: Node<'t>, src: &[u8]) -> Option<Call<'t>> {
        match n.kind() {
            "function_call_expression" => {
                let callee = n.child_by_field_name("function")?;
                let (args, kwargs) = Self::args(n.child_by_field_name("arguments"), src);
                Some(Call {
                    node: n,
                    callee,
                    path: matches!(callee.kind(), "name" | "qualified_name")
                        .then(|| text(callee, src).map(php_name))
                        .flatten(),
                    receiver: None,
                    args,
                    kwargs,
                })
            }
            "member_call_expression" | "nullsafe_member_call_expression" => {
                let name = n.child_by_field_name("name")?;
                let receiver = n.child_by_field_name("object")?;
                let path = Self::path(receiver, src)
                    .and_then(|o| Some(format!("{o}.{}", text(name, src)?)));
                let (args, kwargs) = Self::args(n.child_by_field_name("arguments"), src);
                Some(Call {
                    node: n,
                    callee: name,
                    path,
                    receiver: Some(receiver),
                    args,
                    kwargs,
                })
            }
            "scoped_call_expression" => {
                let name = n.child_by_field_name("name")?;
                let scope = n.child_by_field_name("scope")?;
                let path =
                    Self::path(scope, src).and_then(|o| Some(format!("{o}.{}", text(name, src)?)));
                let (args, kwargs) = Self::args(n.child_by_field_name("arguments"), src);
                Some(Call {
                    node: n,
                    callee: name,
                    path,
                    receiver: Some(scope),
                    args,
                    kwargs,
                })
            }
            "object_creation_expression" => {
                let ty = child_of_kind(n, &["name", "qualified_name"])?;
                let list = child_of_kind(n, &["arguments"]);
                let (args, kwargs) = Self::args(list, src);
                Some(Call {
                    node: n,
                    callee: ty,
                    path: text(ty, src).map(php_name),
                    receiver: None,
                    args,
                    kwargs,
                })
            }
            // Language constructs that act like calls.
            "echo_statement" => Some(Self::intrinsic(n, "echo")),
            "print_intrinsic" => Some(Self::intrinsic(n, "print")),
            "include_expression" => Some(Self::intrinsic(n, "include")),
            "include_once_expression" => Some(Self::intrinsic(n, "include_once")),
            "require_expression" => Some(Self::intrinsic(n, "require")),
            "require_once_expression" => Some(Self::intrinsic(n, "require_once")),
            // Backticks run `shell_exec`; literal text is not an argument.
            "shell_command_expression" => {
                let mut c = Self::intrinsic(n, "shell_exec");
                c.args
                    .retain(|a| !matches!(a.kind(), "string_content" | "escape_sequence"));
                Some(c)
            }
            _ => None,
        }
    }

    fn imports(&self, root: Node, src: &[u8]) -> AliasTable {
        fn walk(n: Node, src: &[u8], out: &mut AliasTable) {
            let mut cur = n.walk();
            for st in n.named_children(&mut cur) {
                match st.kind() {
                    "namespace_use_declaration" => {
                        let mut k = st.walk();
                        for c in st.named_children(&mut k) {
                            if c.kind() != "namespace_use_clause" {
                                continue;
                            }
                            let Some(target) = child_of_kind(c, &["qualified_name", "name"])
                                .and_then(|t| text(t, src))
                                .map(php_name)
                            else {
                                continue;
                            };
                            let local = c
                                .child_by_field_name("alias")
                                .and_then(|a| text(a, src))
                                .unwrap_or_else(|| last_segment(&target));
                            out.insert(local.to_owned(), target.clone());
                        }
                    }
                    "namespace_definition" => {
                        if let Some(body) = st.child_by_field_name("body") {
                            walk(body, src, out);
                        }
                    }
                    _ => {}
                }
            }
        }
        let mut out = AliasTable::new();
        walk(root, src, &mut out);
        out
    }

    fn assignment<'t>(&self, n: Node<'t>) -> Option<(Node<'t>, Node<'t>)> {
        match n.kind() {
            "assignment_expression" | "augmented_assignment_expression" => Some((
                n.child_by_field_name("left")?,
                n.child_by_field_name("right")?,
            )),
            _ => None,
        }
    }

    fn function_scope(&self, n: Node) -> bool {
        matches!(
            n.kind(),
            "function_definition" | "method_declaration" | "anonymous_function" | "arrow_function"
        )
    }

    fn string_literal<'s>(&self, n: Node, src: &'s [u8]) -> Option<Cow<'s, str>> {
        match n.kind() {
            "string" => unquote(text(n, src)?, false).map(Cow::Borrowed),
            "encapsed_string" => {
                let mut cur = n.walk();
                if n.named_children(&mut cur)
                    .any(|c| !matches!(c.kind(), "string_content" | "escape_sequence"))
                {
                    return None;
                }
                unquote(text(n, src)?, false).map(Cow::Borrowed)
            }
            _ => None,
        }
    }
}

// ---- Ruby ----

struct RubyAdapter;

const RUBY_LEAVES: &[&str] = &[
    "identifier",
    "constant",
    "self",
    "instance_variable",
    "class_variable",
    "global_variable",
];

impl RubyAdapter {
    /// Dotted text of a receiver: `Net::HTTP`, `request.env`, `@client`.
    fn path(n: Node, src: &[u8]) -> Option<String> {
        let k = n.kind();
        if RUBY_LEAVES.contains(&k) {
            return text(n, src).map(str::to_owned);
        }
        match k {
            "scope_resolution" => {
                let name = text(n.child_by_field_name("name")?, src)?;
                match n.child_by_field_name("scope") {
                    Some(s) => Some(format!("{}.{name}", Self::path(s, src)?)),
                    None => Some(name.to_owned()),
                }
            }
            "call" if n.child_by_field_name("arguments").is_none() => {
                let m = text(n.child_by_field_name("method")?, src)?;
                let r = Self::path(n.child_by_field_name("receiver")?, src)?;
                Some(format!("{r}.{m}"))
            }
            _ => None,
        }
    }

    fn pair_name(k: Node, src: &[u8]) -> Option<String> {
        let t = text(k, src)?;
        match k.kind() {
            "hash_key_symbol" => Some(t.to_owned()),
            "simple_symbol" => Some(t.trim_start_matches(':').to_owned()),
            _ => None,
        }
    }
}

impl LangAdapter for RubyAdapter {
    fn call_parts<'t>(&self, n: Node<'t>, src: &[u8]) -> Option<Call<'t>> {
        match n.kind() {
            "call" => {
                let method = n.child_by_field_name("method")?;
                let receiver = n.child_by_field_name("receiver");
                let name = text(method, src)?;
                let path = match receiver {
                    Some(r) => Self::path(r, src).map(|o| format!("{o}.{name}")),
                    None => Some(name.to_owned()),
                };
                let (mut args, mut kwargs) = (Vec::new(), Vec::new());
                for a in named_args(n.child_by_field_name("arguments")) {
                    if a.kind() == "pair"
                        && let (Some(k), Some(v)) = (
                            a.child_by_field_name("key")
                                .and_then(|k| Self::pair_name(k, src)),
                            a.child_by_field_name("value"),
                        )
                    {
                        kwargs.push((k, v));
                    } else {
                        args.push(a);
                    }
                }
                Some(Call {
                    node: n,
                    callee: method,
                    path,
                    receiver,
                    args,
                    kwargs,
                })
            }
            // Backticks and `%x()` run the shell.
            "subshell" => {
                let mut args = Vec::new();
                let mut cur = n.walk();
                for i in n.named_children(&mut cur) {
                    if i.kind() == "interpolation" {
                        let mut k = i.walk();
                        args.extend(i.named_children(&mut k));
                    }
                }
                Some(Call {
                    node: n,
                    callee: n,
                    path: Some("backtick".to_owned()),
                    receiver: None,
                    args,
                    kwargs: Vec::new(),
                })
            }
            _ => None,
        }
    }

    fn imports(&self, _root: Node, _src: &[u8]) -> AliasTable {
        // `require` loads a file and gives it no local name.
        AliasTable::new()
    }

    fn assignment<'t>(&self, n: Node<'t>) -> Option<(Node<'t>, Node<'t>)> {
        match n.kind() {
            "assignment" | "operator_assignment" => Some((
                n.child_by_field_name("left")?,
                n.child_by_field_name("right")?,
            )),
            _ => None,
        }
    }

    fn function_scope(&self, n: Node) -> bool {
        // Blocks share the variables of the method that holds them.
        matches!(n.kind(), "method" | "singleton_method" | "lambda")
    }

    fn string_literal<'s>(&self, n: Node, src: &'s [u8]) -> Option<Cow<'s, str>> {
        if n.kind() != "string" || has_child_kind(n, "interpolation") {
            return None;
        }
        unquote(text(n, src)?, false).map(Cow::Borrowed)
    }
}

// ---- C# ----

struct CSharpAdapter;

const CS_LEAVES: &[&str] = &[
    "identifier",
    "predefined_type",
    "this_expression",
    "base_expression",
];

impl CSharpAdapter {
    /// Name of a member or type: `Foo` for `Foo` and `Foo<T>`.
    fn simple_name<'s>(n: Node, src: &'s [u8]) -> Option<&'s str> {
        match n.kind() {
            "identifier" => text(n, src),
            "generic_name" => child_of_kind(n, &["identifier"]).and_then(|i| text(i, src)),
            _ => None,
        }
    }

    /// Dotted text of an expression: `System.IO.File`, `cmd`, `a.b`.
    fn path(n: Node, src: &[u8]) -> Option<String> {
        let k = n.kind();
        if CS_LEAVES.contains(&k) {
            return text(n, src).map(str::to_owned);
        }
        match k {
            "member_access_expression" => {
                let o = Self::path(n.child_by_field_name("expression")?, src)?;
                let m = Self::simple_name(n.child_by_field_name("name")?, src)?;
                Some(format!("{o}.{m}"))
            }
            "qualified_name" => {
                let o = Self::path(n.child_by_field_name("qualifier")?, src)?;
                let m = Self::simple_name(n.child_by_field_name("name")?, src)?;
                Some(format!("{o}.{m}"))
            }
            "generic_name" => Self::simple_name(n, src).map(str::to_owned),
            // `new Foo().Bar()` is known as `Foo.Bar`.
            "object_creation_expression" => Self::path(n.child_by_field_name("type")?, src),
            _ => None,
        }
    }

    /// The identifier of a member name, so `Deserialize<T>` reads as
    /// `Deserialize`.
    fn name_node(n: Node) -> Node {
        if n.kind() == "generic_name" {
            child_of_kind(n, &["identifier"]).unwrap_or(n)
        } else {
            n
        }
    }

    fn args<'t>(list: Option<Node<'t>>, src: &[u8]) -> (Vec<Node<'t>>, Vec<(String, Node<'t>)>) {
        let (mut args, mut kwargs) = (Vec::new(), Vec::new());
        for a in named_args(list) {
            if a.kind() != "argument" {
                args.push(a);
                continue;
            }
            // `name: value` puts the name in a field of its own.
            let label = a.child_by_field_name("name");
            let named = label.and_then(|l| text(l, src)).map(str::to_owned);
            let mut cur = a.walk();
            let Some(value) = a
                .named_children(&mut cur)
                .filter(|c| label.is_none_or(|l| l.id() != c.id()))
                .last()
            else {
                continue;
            };
            match named {
                Some(k) => kwargs.push((k, value)),
                None => args.push(value),
            }
        }
        (args, kwargs)
    }
}

impl LangAdapter for CSharpAdapter {
    fn call_parts<'t>(&self, n: Node<'t>, src: &[u8]) -> Option<Call<'t>> {
        match n.kind() {
            "invocation_expression" => {
                let f = n.child_by_field_name("function")?;
                let (args, kwargs) = Self::args(n.child_by_field_name("arguments"), src);
                let (callee, receiver, path) = match f.kind() {
                    "member_access_expression" => {
                        let name = Self::name_node(f.child_by_field_name("name")?);
                        let recv = f.child_by_field_name("expression");
                        let path = Self::path(f, src);
                        (name, recv, path)
                    }
                    "conditional_access_expression" => {
                        let binding = child_of_kind(f, &["member_binding_expression"]);
                        let name = binding.and_then(|b| b.child_by_field_name("name"));
                        let cond = f.child_by_field_name("condition");
                        match (name, cond) {
                            (Some(name), Some(cond)) => {
                                let name = Self::name_node(name);
                                let path = Self::path(cond, src).and_then(|o| {
                                    Some(format!("{o}.{}", Self::simple_name(name, src)?))
                                });
                                (name, Some(cond), path)
                            }
                            _ => (f, None, None),
                        }
                    }
                    _ => (f, None, Self::path(f, src)),
                };
                Some(Call {
                    node: n,
                    callee,
                    path,
                    receiver,
                    args,
                    kwargs,
                })
            }
            "object_creation_expression" => {
                let ty = n.child_by_field_name("type")?;
                let (args, kwargs) = Self::args(n.child_by_field_name("arguments"), src);
                Some(Call {
                    node: n,
                    callee: ty,
                    path: Self::path(ty, src),
                    receiver: None,
                    args,
                    kwargs,
                })
            }
            _ => None,
        }
    }

    fn imports(&self, root: Node, src: &[u8]) -> AliasTable {
        fn walk(n: Node, src: &[u8], out: &mut AliasTable) {
            let mut cur = n.walk();
            for st in n.named_children(&mut cur) {
                match st.kind() {
                    // `using Alias = System.Diagnostics.Process;`
                    "using_directive" => {
                        if let Some(name) = st.child_by_field_name("name")
                            && let Some(target) = last_named(st).filter(|t| t.id() != name.id())
                            && let (Some(alias), Some(t)) = (text(name, src), text(target, src))
                        {
                            out.insert(alias.to_owned(), t.split_whitespace().collect());
                        }
                    }
                    "namespace_declaration" | "file_scoped_namespace_declaration" => {
                        walk(st, src, out);
                    }
                    "declaration_list" => walk(st, src, out),
                    _ => {}
                }
            }
        }
        let mut out = AliasTable::new();
        walk(root, src, &mut out);
        out
    }

    fn assignment<'t>(&self, n: Node<'t>) -> Option<(Node<'t>, Node<'t>)> {
        match n.kind() {
            "assignment_expression" => Some((
                n.child_by_field_name("left")?,
                n.child_by_field_name("right")?,
            )),
            // The initializer has no field name in this grammar: it is the
            // last child after the name.
            "variable_declarator" => {
                let name = n.child_by_field_name("name")?;
                let value = last_named(n).filter(|v| v.id() != name.id())?;
                Some((name, value))
            }
            "property_declaration" => Some((
                n.child_by_field_name("name")?,
                n.child_by_field_name("value")?,
            )),
            _ => None,
        }
    }

    fn function_scope(&self, n: Node) -> bool {
        matches!(
            n.kind(),
            "method_declaration"
                | "constructor_declaration"
                | "local_function_statement"
                | "lambda_expression"
                | "anonymous_method_expression"
        )
    }

    fn string_literal<'s>(&self, n: Node, src: &'s [u8]) -> Option<Cow<'s, str>> {
        match n.kind() {
            "string_literal" => unquote(text(n, src)?, false).map(Cow::Borrowed),
            "verbatim_string_literal" => {
                unquote(text(n, src)?.strip_prefix('@')?, false).map(Cow::Borrowed)
            }
            _ => None,
        }
    }
}
