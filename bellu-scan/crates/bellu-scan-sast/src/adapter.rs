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
        Language::Kotlin => &KotlinAdapter,
        Language::Rust => &RustAdapter,
        Language::C => &CAdapter,
        Language::Cpp => &CppAdapter,
        Language::Swift => &SwiftAdapter,
        Language::Scala => &ScalaAdapter,
        Language::Groovy => &GroovyAdapter,
        Language::Bash => &BashAdapter,
        Language::Solidity => &SolidityAdapter,
        Language::Apex => &ApexAdapter,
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
// ---- Kotlin ----
struct KotlinAdapter;
impl KotlinAdapter {
    /// Dotted text of a receiver chain: `a.b.c`, `this.x`, `a!!.b`. A call in
    /// the chain is known by its callee (`Runtime.getRuntime().exec` reads as
    /// `Runtime.getRuntime.exec`), the way `new X().M()` reads in C#.
    fn path(n: Node, src: &[u8]) -> Option<String> {
        match n.kind() {
            "identifier" | "this_expression" | "super_expression" => {
                text(n, src).map(str::to_owned)
            }
            "navigation_expression" => {
                let (obj, member) = Self::split(n)?;
                Some(format!("{}.{}", Self::path(obj, src)?, text(member, src)?))
            }
            // `a!!` and `a?` stand for `a`.
            "unary_expression" | "postfix_expression" => Self::path(
                n.child_by_field_name("argument")
                    .or_else(|| n.named_child(0))?,
                src,
            ),
            "parenthesized_expression" => Self::path(n.named_child(0)?, src),
            "call_expression" => {
                let callee = n.named_child(0)?;
                Self::path(callee, src)
            }
            _ => None,
        }
    }
    /// Object and member of `a.b`.
    fn split(n: Node) -> Option<(Node, Node)> {
        let mut cur = n.walk();
        let kids: Vec<Node> = n
            .named_children(&mut cur)
            .filter(|c| !c.kind().contains("comment"))
            .collect();
        (kids.len() == 2 && kids[1].kind() == "identifier").then(|| (kids[0], kids[1]))
    }
    fn args<'t>(list: Option<Node<'t>>, src: &[u8]) -> (Vec<Node<'t>>, Vec<(String, Node<'t>)>) {
        let (mut args, mut kwargs) = (Vec::new(), Vec::new());
        for a in named_args(list) {
            if a.kind() != "value_argument" {
                args.push(a);
                continue;
            }
            let Some(value) = last_named(a) else { continue };
            let label = a.named_child(0).filter(|l| l.kind() == "identifier");
            let named = has_child_kind(a, "=");
            match (named, label) {
                (true, Some(l)) if l.id() != value.id() => {
                    if let Some(k) = text(l, src) {
                        kwargs.push((k.to_owned(), value));
                    }
                }
                _ => args.push(value),
            }
        }
        (args, kwargs)
    }
}
impl LangAdapter for KotlinAdapter {
    fn call_parts<'t>(&self, n: Node<'t>, src: &[u8]) -> Option<Call<'t>> {
        if n.kind() != "call_expression" {
            return None;
        }
        let f = n.named_child(0)?;
        let mut cur = n.walk();
        let rest: Vec<Node<'t>> = n.named_children(&mut cur).skip(1).collect();
        let list = rest.iter().copied().find(|c| c.kind() == "value_arguments");
        let (mut args, kwargs) = Self::args(list, src);
        // A trailing lambda is the last argument.
        for l in rest.iter().filter(|c| c.kind() == "annotated_lambda") {
            args.push(*l);
        }
        let (callee, receiver) = match f.kind() {
            "navigation_expression" => match Self::split(f) {
                Some((obj, member)) => (member, Some(obj)),
                None => (f, None),
            },
            _ => (f, None),
        };
        Some(Call {
            node: n,
            callee,
            path: Self::path(f, src),
            receiver,
            args,
            kwargs,
        })
    }
    fn imports(&self, root: Node, src: &[u8]) -> AliasTable {
        let mut out = AliasTable::new();
        let mut cur = root.walk();
        for st in root.named_children(&mut cur) {
            if st.kind() != "import" {
                continue;
            }
            let Some(name) = child_of_kind(st, &["qualified_identifier", "identifier"])
                .and_then(|c| text(c, src))
            else {
                continue;
            };
            if has_child_kind(st, "*") || name.ends_with('*') {
                continue;
            }
            let name: String = name.split_whitespace().collect();
            let alias = {
                let mut k = st.walk();
                st.named_children(&mut k)
                    .filter(|c| c.kind() == "identifier")
                    .last()
                    .and_then(|c| text(c, src))
                    .filter(|a| *a != name)
                    .map(str::to_owned)
            };
            let local = alias.unwrap_or_else(|| last_segment(&name).to_owned());
            out.insert(local, name);
        }
        out
    }
    fn assignment<'t>(&self, n: Node<'t>) -> Option<(Node<'t>, Node<'t>)> {
        match n.kind() {
            "assignment" => Some((
                n.child_by_field_name("left")?,
                n.child_by_field_name("right")?,
            )),
            // `val x: T = value`: no field names, the value follows the `=`.
            "property_declaration" => {
                if !has_child_kind(n, "=") {
                    return None;
                }
                let target =
                    child_of_kind(n, &["variable_declaration", "multi_variable_declaration"])?;
                // The name alone, without the `: Type` of the declaration.
                let target = match target.kind() {
                    "variable_declaration" => {
                        child_of_kind(target, &["identifier"]).unwrap_or(target)
                    }
                    _ => target,
                };
                let value = last_named(n).filter(|v| v.id() != target.id())?;
                Some((target, value))
            }
            _ => None,
        }
    }
    fn function_scope(&self, n: Node) -> bool {
        matches!(
            n.kind(),
            "function_declaration" | "secondary_constructor" | "anonymous_function"
        )
    }
    fn string_literal<'s>(&self, n: Node, src: &'s [u8]) -> Option<Cow<'s, str>> {
        let t = text(n, src)?;
        // A `$` may start a template, which the grammar does not always parse.
        if t.contains('$') {
            return None;
        }
        match n.kind() {
            "string_literal" => unquote(t, false).map(Cow::Borrowed),
            "multiline_string_literal" => t
                .strip_prefix("\"\"\"")
                .and_then(|r| r.strip_suffix("\"\"\""))
                .map(Cow::Borrowed),
            _ => None,
        }
    }
}
// ---- Rust ----
struct RustAdapter;
const RUST_LEAVES: &[&str] = &["identifier", "type_identifier", "self", "super", "crate"];
impl RustAdapter {
    /// Dotted text of a name or field chain: `std::fs::read` reads as
    /// `std.fs.read`, `a.b.c` as `a.b.c`. A call in a chain is known by its
    /// callee (`Command::new("sh").arg(x)` reads as `Command.new.arg`).
    fn path(n: Node, src: &[u8]) -> Option<String> {
        let k = n.kind();
        if RUST_LEAVES.contains(&k) {
            return text(n, src).map(str::to_owned);
        }
        match k {
            "scoped_identifier" | "scoped_type_identifier" => {
                let o = match n.child_by_field_name("path") {
                    Some(p) => Self::path(p, src)?,
                    // `::name` has no path.
                    None => return text(n.child_by_field_name("name")?, src).map(str::to_owned),
                };
                Some(format!(
                    "{o}.{}",
                    text(n.child_by_field_name("name")?, src)?
                ))
            }
            "field_expression" => {
                let o = Self::path(n.child_by_field_name("value")?, src)?;
                Some(format!(
                    "{o}.{}",
                    text(n.child_by_field_name("field")?, src)?
                ))
            }
            "generic_function" => Self::path(n.child_by_field_name("function")?, src),
            "generic_type" => Self::path(n.child_by_field_name("type")?, src),
            "call_expression" => Self::path(n.child_by_field_name("function")?, src),
            "reference_expression"
            | "parenthesized_expression"
            | "try_expression"
            | "await_expression" => Self::path(n.named_child(0)?, src),
            _ => None,
        }
    }
    fn use_clause(n: Node, prefix: &str, src: &[u8], out: &mut AliasTable) {
        let join = |name: &str| {
            if prefix.is_empty() {
                name.to_owned()
            } else {
                format!("{prefix}.{name}")
            }
        };
        match n.kind() {
            "identifier" | "scoped_identifier" => {
                if let Some(p) = Self::path(n, src) {
                    let full = join(&p);
                    out.insert(last_segment(&full).to_owned(), full);
                }
            }
            "use_as_clause" => {
                if let (Some(p), Some(a)) = (
                    n.child_by_field_name("path")
                        .and_then(|p| Self::path(p, src)),
                    n.child_by_field_name("alias").and_then(|a| text(a, src)),
                ) {
                    out.insert(a.to_owned(), join(&p));
                }
            }
            "scoped_use_list" => {
                let base = n
                    .child_by_field_name("path")
                    .and_then(|p| Self::path(p, src))
                    .map(|p| join(&p))
                    .unwrap_or_else(|| prefix.to_owned());
                if let Some(list) = n.child_by_field_name("list") {
                    Self::use_clause(list, &base, src, out);
                }
            }
            "use_list" => {
                let mut cur = n.walk();
                for c in n.named_children(&mut cur) {
                    Self::use_clause(c, prefix, src, out);
                }
            }
            _ => {}
        }
    }
}
impl LangAdapter for RustAdapter {
    fn call_parts<'t>(&self, n: Node<'t>, src: &[u8]) -> Option<Call<'t>> {
        match n.kind() {
            "call_expression" => {
                let f = n.child_by_field_name("function")?;
                let args = named_args(n.child_by_field_name("arguments"));
                let (callee, receiver, path) = match f.kind() {
                    "field_expression" => {
                        let name = f.child_by_field_name("field")?;
                        (name, f.child_by_field_name("value"), Self::path(f, src))
                    }
                    "generic_function" => {
                        let inner = f.child_by_field_name("function")?;
                        match inner.kind() {
                            "field_expression" => (
                                inner.child_by_field_name("field")?,
                                inner.child_by_field_name("value"),
                                Self::path(inner, src),
                            ),
                            _ => (inner, None, Self::path(inner, src)),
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
                    kwargs: Vec::new(),
                })
            }
            // A macro call: its name with `!` is the path, the top-level tokens that
            // are expressions or literals are the arguments.
            "macro_invocation" => {
                let m = n.child_by_field_name("macro")?;
                let mut cur = n.walk();
                let args = n
                    .named_children(&mut cur)
                    .find(|c| c.kind() == "token_tree")
                    .map(|t| named_args(Some(t)))
                    .unwrap_or_default();
                Some(Call {
                    node: n,
                    callee: m,
                    // `name!` keeps a macro apart from a function of the same
                    // name (`sqlx::query!` checks its SQL at compile time).
                    path: Self::path(m, src).map(|p| format!("{p}!")),
                    receiver: None,
                    args,
                    kwargs: Vec::new(),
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
                    "use_declaration" => {
                        if let Some(a) = st.child_by_field_name("argument") {
                            RustAdapter::use_clause(a, "", src, out);
                        }
                    }
                    "mod_item" => {
                        if let Some(b) = st.child_by_field_name("body") {
                            walk(b, src, out);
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
            "assignment_expression" | "compound_assignment_expr" => Some((
                n.child_by_field_name("left")?,
                n.child_by_field_name("right")?,
            )),
            "let_declaration" => Some((
                n.child_by_field_name("pattern")?,
                n.child_by_field_name("value")?,
            )),
            "const_item" | "static_item" => Some((
                n.child_by_field_name("name")?,
                n.child_by_field_name("value")?,
            )),
            _ => None,
        }
    }
    fn function_scope(&self, n: Node) -> bool {
        // Closures run inline with the variables of their function.
        n.kind() == "function_item"
    }
    fn string_literal<'s>(&self, n: Node, src: &'s [u8]) -> Option<Cow<'s, str>> {
        match n.kind() {
            "string_literal" => unquote(text(n, src)?, false).map(Cow::Borrowed),
            "raw_string_literal" => {
                let mut cur = n.walk();
                let content = n
                    .named_children(&mut cur)
                    .find(|c| c.kind() == "string_content");
                match content {
                    Some(c) => text(c, src).map(Cow::Borrowed),
                    None => Some(Cow::Borrowed("")),
                }
            }
            _ => None,
        }
    }
}
// ---- C and C++ ----
struct CAdapter;
struct CppAdapter;
const C_LEAVES: &[&str] = &[
    "identifier",
    "field_identifier",
    "type_identifier",
    "namespace_identifier",
    "this",
];
/// Dotted text of a name chain: `a.b`, `a->b` (both read as `a.b`) and
/// `ns::f` (read as `ns.f`); template arguments are dropped.
fn c_path(n: Node, src: &[u8]) -> Option<String> {
    let k = n.kind();
    if C_LEAVES.contains(&k) {
        return text(n, src).map(str::to_owned);
    }
    match k {
        "field_expression" => {
            let o = c_path(n.child_by_field_name("argument")?, src)?;
            Some(format!(
                "{o}.{}",
                text(n.child_by_field_name("field")?, src)?
            ))
        }
        "qualified_identifier" => {
            let name = c_path(n.child_by_field_name("name")?, src)?;
            match n.child_by_field_name("scope") {
                Some(s) => Some(format!("{}.{name}", c_path(s, src)?)),
                None => Some(name),
            }
        }
        "template_function" | "template_type" => c_path(n.child_by_field_name("name")?, src),
        "parenthesized_expression" => c_path(n.named_child(0)?, src),
        _ => None,
    }
}
/// The identifier a declarator declares, through pointers, arrays and
/// references: `*p`, `buf[10]`, `&r` all name their identifier.
fn c_declared_name(n: Node) -> Node {
    let mut cur = n;
    loop {
        match cur.kind() {
            "pointer_declarator"
            | "array_declarator"
            | "reference_declarator"
            | "parenthesized_declarator"
            | "init_declarator" => {
                match cur
                    .child_by_field_name("declarator")
                    .or_else(|| cur.named_child(0))
                {
                    Some(inner) => cur = inner,
                    None => return cur,
                }
            }
            _ => return cur,
        }
    }
}
fn c_call<'t>(n: Node<'t>, src: &[u8]) -> Option<Call<'t>> {
    match n.kind() {
        "call_expression" => {
            let f = n.child_by_field_name("function")?;
            let args = named_args(n.child_by_field_name("arguments"));
            let (callee, receiver) = match f.kind() {
                "field_expression" => (
                    f.child_by_field_name("field")?,
                    f.child_by_field_name("argument"),
                ),
                "qualified_identifier" => (f.child_by_field_name("name").unwrap_or(f), None),
                _ => (f, None),
            };
            Some(Call {
                node: n,
                callee,
                path: c_path(f, src),
                receiver,
                args,
                kwargs: Vec::new(),
            })
        }
        "new_expression" => {
            let ty = n.child_by_field_name("type")?;
            Some(Call {
                node: n,
                callee: ty,
                path: c_path(ty, src),
                receiver: None,
                args: named_args(n.child_by_field_name("arguments")),
                kwargs: Vec::new(),
            })
        }
        _ => None,
    }
}
fn c_assignment<'t>(n: Node<'t>) -> Option<(Node<'t>, Node<'t>)> {
    match n.kind() {
        "assignment_expression" => Some((
            n.child_by_field_name("left")?,
            n.child_by_field_name("right")?,
        )),
        "init_declarator" => Some((
            c_declared_name(n.child_by_field_name("declarator")?),
            n.child_by_field_name("value")?,
        )),
        // A C++ member with a default value.
        "field_declaration" => Some((
            c_declared_name(n.child_by_field_name("declarator")?),
            n.child_by_field_name("default_value")?,
        )),
        _ => None,
    }
}
fn c_string<'s>(n: Node, src: &'s [u8]) -> Option<Cow<'s, str>> {
    match n.kind() {
        // An encoding prefix (`L`, `u8`) is dropped.
        "string_literal" => unquote(text(n, src)?, true).map(Cow::Borrowed),
        "raw_string_literal" => {
            let mut cur = n.walk();
            let content = n
                .named_children(&mut cur)
                .find(|c| c.kind() == "raw_string_content");
            match content {
                Some(c) => text(c, src).map(Cow::Borrowed),
                None => Some(Cow::Borrowed("")),
            }
        }
        _ => None,
    }
}
impl LangAdapter for CAdapter {
    fn call_parts<'t>(&self, n: Node<'t>, src: &[u8]) -> Option<Call<'t>> {
        c_call(n, src)
    }
    fn imports(&self, _root: Node, _src: &[u8]) -> AliasTable {
        // `#include` names no local identifier.
        AliasTable::new()
    }
    fn assignment<'t>(&self, n: Node<'t>) -> Option<(Node<'t>, Node<'t>)> {
        c_assignment(n)
    }
    fn function_scope(&self, n: Node) -> bool {
        n.kind() == "function_definition"
    }
    fn string_literal<'s>(&self, n: Node, src: &'s [u8]) -> Option<Cow<'s, str>> {
        c_string(n, src)
    }
}
impl CppAdapter {
    fn imports_in(n: Node, src: &[u8], out: &mut AliasTable) {
        let mut cur = n.walk();
        for st in n.named_children(&mut cur) {
            match st.kind() {
                // `using Alias = ns::Type;`
                "alias_declaration" => {
                    if let (Some(name), Some(ty)) = (
                        st.child_by_field_name("name").and_then(|a| text(a, src)),
                        st.child_by_field_name("type")
                            .and_then(|t| t.child_by_field_name("type"))
                            .and_then(|t| c_path(t, src)),
                    ) {
                        out.insert(name.to_owned(), ty);
                    }
                }
                // `using ns::name;` (`using namespace ns;` names nothing).
                "using_declaration" => {
                    if let Some(q) = child_of_kind(st, &["qualified_identifier"])
                        && let Some(p) = c_path(q, src)
                    {
                        out.insert(last_segment(&p).to_owned(), p);
                    }
                }
                // `namespace fs = std::filesystem;`
                "namespace_alias_definition" => {
                    let name = st.child_by_field_name("name");
                    let mut k = st.walk();
                    let target = st
                        .named_children(&mut k)
                        .find(|c| {
                            name.is_none_or(|a| a.id() != c.id())
                                && matches!(
                                    c.kind(),
                                    "qualified_identifier"
                                        | "namespace_identifier"
                                        | "nested_namespace_specifier"
                                )
                        })
                        .and_then(|c| text(c, src))
                        .map(|t| t.split_whitespace().collect::<String>().replace("::", "."));
                    if let (Some(name), Some(t)) = (name.and_then(|a| text(a, src)), target) {
                        out.insert(name.to_owned(), t);
                    }
                }
                "namespace_definition" => {
                    if let Some(b) = st.child_by_field_name("body") {
                        Self::imports_in(b, src, out);
                    }
                }
                _ => {}
            }
        }
    }
}
/// `Type name(args);` and `Type name{args};` construct an object: they are
/// calls of `Type`. A single plain name in the parentheses (`Type name(a);`)
/// parses as a function declaration with an unnamed parameter of type `a`;
/// that shape is read as a call with the variable `a` as argument.
fn cpp_construction<'t>(n: Node<'t>, src: &[u8]) -> Option<Call<'t>> {
    if n.kind() != "declaration" {
        return None;
    }
    let ty = n.child_by_field_name("type")?;
    if !matches!(
        ty.kind(),
        "type_identifier" | "qualified_identifier" | "template_type"
    ) {
        return None;
    }
    let d = n.child_by_field_name("declarator")?;
    let args: Vec<Node<'t>> = match d.kind() {
        "init_declarator" => {
            let v = d.child_by_field_name("value")?;
            if !matches!(v.kind(), "argument_list" | "initializer_list") {
                return None;
            }
            named_args(Some(v))
        }
        "function_declarator" => {
            let params = d.child_by_field_name("parameters")?;
            let mut out = Vec::new();
            let mut cur = params.walk();
            for p in params.named_children(&mut cur) {
                if p.kind() != "parameter_declaration"
                    || p.child_by_field_name("declarator").is_some()
                {
                    return None;
                }
                let t = p.child_by_field_name("type")?;
                if t.kind() != "type_identifier" {
                    return None;
                }
                out.push(t);
            }
            if out.is_empty() {
                return None;
            }
            out
        }
        _ => return None,
    };
    Some(Call {
        node: n,
        callee: ty,
        path: c_path(ty, src),
        receiver: None,
        args,
        kwargs: Vec::new(),
    })
}
impl LangAdapter for CppAdapter {
    fn call_parts<'t>(&self, n: Node<'t>, src: &[u8]) -> Option<Call<'t>> {
        c_call(n, src).or_else(|| cpp_construction(n, src))
    }
    fn imports(&self, root: Node, src: &[u8]) -> AliasTable {
        let mut out = AliasTable::new();
        Self::imports_in(root, src, &mut out);
        out
    }
    fn assignment<'t>(&self, n: Node<'t>) -> Option<(Node<'t>, Node<'t>)> {
        c_assignment(n)
    }
    fn function_scope(&self, n: Node) -> bool {
        // Lambdas run inline with the variables of their function.
        n.kind() == "function_definition"
    }
    fn string_literal<'s>(&self, n: Node, src: &'s [u8]) -> Option<Cow<'s, str>> {
        c_string(n, src)
    }
}

/// Python relative imports (`from .h import run`, `from .. import h`): local
/// name to the dotted path with its leading dots. They have no canonical
/// path, so rules never see them; cross-file resolution does (task 21.26).
pub(crate) fn python_relative_imports(root: Node, src: &[u8]) -> AliasTable {
    let mut out = AliasTable::new();
    let mut cur = root.walk();
    for st in root.named_children(&mut cur) {
        if st.kind() != "import_from_statement" {
            continue;
        }
        let Some(m) = st.child_by_field_name("module_name") else {
            continue;
        };
        if m.kind() != "relative_import" {
            continue;
        }
        let Some(module) = text(m, src) else { continue };
        let module: String = module.split_whitespace().collect();
        let join = |n: &str| {
            if module.ends_with('.') {
                format!("{module}{n}")
            } else {
                format!("{module}.{n}")
            }
        };
        let mut k = st.walk();
        for c in st.children_by_field_name("name", &mut k) {
            let (name, local) = match c.kind() {
                "dotted_name" => (text(c, src), text(c, src)),
                "aliased_import" => (
                    c.child_by_field_name("name").and_then(|x| text(x, src)),
                    c.child_by_field_name("alias").and_then(|x| text(x, src)),
                ),
                _ => (None, None),
            };
            if let (Some(n), Some(l)) = (name, local) {
                out.insert(l.to_owned(), join(n));
            }
        }
    }
    out
}

// ---- Swift ----
struct SwiftAdapter;
impl SwiftAdapter {
    /// Dotted text of `a.b.c`, `self.x`, and of a call by its callee.
    fn path(n: Node, src: &[u8]) -> Option<String> {
        match n.kind() {
            "simple_identifier" | "self_expression" | "super_expression" => {
                text(n, src).map(str::to_owned)
            }
            "navigation_expression" => {
                let t = Self::path(n.child_by_field_name("target")?, src)?;
                let s = n.child_by_field_name("suffix")?;
                let s = s.child_by_field_name("suffix").unwrap_or(s);
                Some(format!("{t}.{}", text(s, src)?))
            }
            "call_expression" => Self::path(n.named_child(0)?, src),
            "postfix_expression" | "tuple_expression" => Self::path(n.named_child(0)?, src),
            _ => None,
        }
    }
}
impl LangAdapter for SwiftAdapter {
    fn call_parts<'t>(&self, n: Node<'t>, src: &[u8]) -> Option<Call<'t>> {
        if n.kind() != "call_expression" {
            return None;
        }
        let f = n.named_child(0)?;
        let mut cur = n.walk();
        let suffix = n
            .named_children(&mut cur)
            .find(|c| c.kind() == "call_suffix")?;
        let mut args = Vec::new();
        let mut kwargs = Vec::new();
        let mut k = suffix.walk();
        for c in suffix.named_children(&mut k) {
            match c.kind() {
                "value_arguments" => {
                    let mut k2 = c.walk();
                    for a in c.named_children(&mut k2) {
                        if a.kind() != "value_argument" {
                            continue;
                        }
                        let Some(v) = a.child_by_field_name("value") else {
                            continue;
                        };
                        // A label is part of the call, so the value stays
                        // positional and is also known by its label.
                        if let Some(l) = a.child_by_field_name("name").and_then(|l| text(l, src)) {
                            kwargs.push((l.to_owned(), v));
                        }
                        args.push(v);
                    }
                }
                "lambda_literal" => args.push(c),
                _ => {}
            }
        }
        let (callee, receiver) = match f.kind() {
            "navigation_expression" => match (
                f.child_by_field_name("suffix")
                    .map(|s| s.child_by_field_name("suffix").unwrap_or(s)),
                f.child_by_field_name("target"),
            ) {
                (Some(m), Some(o)) => (m, Some(o)),
                _ => (f, None),
            },
            _ => (f, None),
        };
        Some(Call {
            node: n,
            callee,
            path: Self::path(f, src),
            receiver,
            args,
            kwargs,
        })
    }
    fn imports(&self, root: Node, src: &[u8]) -> AliasTable {
        let mut out = AliasTable::new();
        let mut cur = root.walk();
        for st in root.named_children(&mut cur) {
            if st.kind() != "import_declaration" {
                continue;
            }
            if let Some(name) = child_of_kind(st, &["identifier"]).and_then(|c| text(c, src)) {
                let name: String = name.split_whitespace().collect();
                out.insert(last_segment(&name).to_owned(), name);
            }
        }
        out
    }
    fn assignment<'t>(&self, n: Node<'t>) -> Option<(Node<'t>, Node<'t>)> {
        match n.kind() {
            "assignment" => {
                let t = n.child_by_field_name("target")?;
                // `directly_assignable_expression` only wraps the target.
                let t = if t.kind() == "directly_assignable_expression" {
                    t.named_child(0).unwrap_or(t)
                } else {
                    t
                };
                Some((t, n.child_by_field_name("result")?))
            }
            "property_declaration" => {
                let name = n.child_by_field_name("name")?;
                let name = name.child_by_field_name("bound_identifier").unwrap_or(name);
                Some((name, n.child_by_field_name("value")?))
            }
            _ => None,
        }
    }
    fn function_scope(&self, n: Node) -> bool {
        matches!(
            n.kind(),
            "function_declaration" | "init_declaration" | "deinit_declaration"
        )
    }
    fn string_literal<'s>(&self, n: Node, src: &'s [u8]) -> Option<Cow<'s, str>> {
        if !matches!(
            n.kind(),
            "line_string_literal" | "multi_line_string_literal"
        ) {
            return None;
        }
        let mut cur = n.walk();
        if n.named_children(&mut cur)
            .any(|c| c.kind() == "interpolated_expression")
        {
            return None;
        }
        unquote(text(n, src)?, false).map(Cow::Borrowed)
    }
}
// ---- Scala ----
struct ScalaAdapter;
impl ScalaAdapter {
    fn path(n: Node, src: &[u8]) -> Option<String> {
        match n.kind() {
            "identifier" | "this" | "wildcard" => text(n, src).map(str::to_owned),
            "field_expression" => {
                let o = Self::path(n.child_by_field_name("value")?, src)?;
                Some(format!(
                    "{o}.{}",
                    text(n.child_by_field_name("field")?, src)?
                ))
            }
            "call_expression" => Self::path(n.child_by_field_name("function")?, src),
            "generic_function" => Self::path(n.child_by_field_name("function")?, src),
            _ => None,
        }
    }
}
impl LangAdapter for ScalaAdapter {
    fn call_parts<'t>(&self, n: Node<'t>, src: &[u8]) -> Option<Call<'t>> {
        if n.kind() == "instance_expression" {
            // `new File(x)` and `new java.io.File(x)`.
            let ty = n.named_child(0)?;
            let path = match ty.kind() {
                "type_identifier" => text(ty, src).map(str::to_owned),
                "stable_type_identifier" => text(ty, src).map(|t| t.split_whitespace().collect()),
                _ => None,
            };
            return Some(Call {
                node: n,
                callee: ty,
                path,
                receiver: None,
                args: named_args(n.child_by_field_name("arguments")),
                kwargs: Vec::new(),
            });
        }
        if n.kind() != "call_expression" {
            return None;
        }
        let f = n.child_by_field_name("function")?;
        let (mut args, mut kwargs) = (Vec::new(), Vec::new());
        for a in named_args(n.child_by_field_name("arguments")) {
            if a.kind() == "assignment_expression"
                && let (Some(l), Some(r)) = (
                    a.child_by_field_name("left").and_then(|l| text(l, src)),
                    a.child_by_field_name("right"),
                )
            {
                kwargs.push((l.to_owned(), r));
                continue;
            }
            args.push(a);
        }
        let (callee, receiver) = match f.kind() {
            "field_expression" => match (
                f.child_by_field_name("field"),
                f.child_by_field_name("value"),
            ) {
                (Some(m), Some(o)) => (m, Some(o)),
                _ => (f, None),
            },
            _ => (f, None),
        };
        Some(Call {
            node: n,
            callee,
            path: Self::path(f, src),
            receiver,
            args,
            kwargs,
        })
    }
    fn imports(&self, root: Node, src: &[u8]) -> AliasTable {
        let mut out = AliasTable::new();
        let mut cur = root.walk();
        for st in root.named_children(&mut cur) {
            if st.kind() != "import_declaration" {
                continue;
            }
            let mut k = st.walk();
            let path: Vec<&str> = st
                .children_by_field_name("path", &mut k)
                .filter(|p| p.is_named())
                .filter_map(|p| text(p, src))
                .collect();
            if path.is_empty() {
                continue;
            }
            let base = path.join(".");
            let mut k = st.walk();
            let sel = st
                .named_children(&mut k)
                .find(|c| c.kind() == "namespace_selectors");
            match sel {
                Some(sel) => {
                    let mut k = sel.walk();
                    for s in sel.named_children(&mut k) {
                        match s.kind() {
                            "identifier" => {
                                if let Some(t) = text(s, src) {
                                    out.insert(t.to_owned(), format!("{base}.{t}"));
                                }
                            }
                            "arrow_renamed_identifier" => {
                                if let (Some(a), Some(b)) = (
                                    s.child_by_field_name("name").and_then(|x| text(x, src)),
                                    s.child_by_field_name("alias").and_then(|x| text(x, src)),
                                ) && b != "_"
                                {
                                    out.insert(b.to_owned(), format!("{base}.{a}"));
                                }
                            }
                            _ => {}
                        }
                    }
                }
                None if has_child_kind(st, "namespace_wildcard") => {}
                None => {
                    out.insert(last_segment(&base).to_owned(), base.clone());
                }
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
            "val_definition" | "var_definition" => Some((
                n.child_by_field_name("pattern")?,
                n.child_by_field_name("value")?,
            )),
            _ => None,
        }
    }
    fn function_scope(&self, n: Node) -> bool {
        matches!(n.kind(), "function_definition" | "function_declaration")
    }
    fn string_literal<'s>(&self, n: Node, src: &'s [u8]) -> Option<Cow<'s, str>> {
        if n.kind() != "string" {
            return None;
        }
        unquote(text(n, src)?, false).map(Cow::Borrowed)
    }
}
// ---- Groovy (Java-shaped grammar) and Apex ----
struct GroovyAdapter;
impl LangAdapter for GroovyAdapter {
    fn call_parts<'t>(&self, n: Node<'t>, src: &[u8]) -> Option<Call<'t>> {
        let mut c = match n.kind() {
            // `sh "make"`: a call without parentheses.
            "juxt_function_call" => {
                let name = n.child_by_field_name("name")?;
                Call {
                    node: n,
                    callee: name,
                    path: text(name, src).map(str::to_owned),
                    receiver: None,
                    args: named_args(n.child_by_field_name("args")),
                    kwargs: Vec::new(),
                }
            }
            _ => JavaAdapter.call_parts(n, src)?,
        };
        // `sh(script: "x")`: named arguments are map items.
        let (items, rest): (Vec<Node<'t>>, Vec<Node<'t>>) =
            c.args.iter().copied().partition(|a| a.kind() == "map_item");
        for i in items {
            if let (Some(k), Some(v)) = (
                i.child_by_field_name("key").and_then(|k| text(k, src)),
                i.child_by_field_name("value"),
            ) {
                c.kwargs.push((k.to_owned(), v));
            }
        }
        c.args = rest;
        Some(c)
    }
    fn imports(&self, root: Node, src: &[u8]) -> AliasTable {
        let mut out = JavaAdapter.imports(root, src);
        // `import a.b.C as D`: the alias follows the name.
        let mut cur = root.walk();
        for st in root.named_children(&mut cur) {
            if st.kind() != "import_declaration" {
                continue;
            }
            let mut k = st.walk();
            let kids: Vec<Node> = st.named_children(&mut k).collect();
            if let [name, alias] = kids.as_slice()
                && alias.kind() == "identifier"
                && let (Some(n), Some(a)) = (text(*name, src), text(*alias, src))
            {
                out.insert(a.to_owned(), n.split_whitespace().collect());
            }
        }
        out
    }
    fn assignment<'t>(&self, n: Node<'t>) -> Option<(Node<'t>, Node<'t>)> {
        JavaAdapter.assignment(n)
    }
    fn function_scope(&self, n: Node) -> bool {
        matches!(
            n.kind(),
            "function_definition" | "method_declaration" | "constructor_declaration"
        )
    }
    fn string_literal<'s>(&self, n: Node, src: &'s [u8]) -> Option<Cow<'s, str>> {
        let t = text(n, src)?;
        match n.kind() {
            // A double-quoted string with `$` is a GString and interpolates.
            "string_literal" if t.contains('$') => None,
            "string_literal" | "character_literal" => unquote(t, false).map(Cow::Borrowed),
            _ => None,
        }
    }
}
/// Apex is Java-shaped and quotes strings with `'`.
struct ApexAdapter;
impl LangAdapter for ApexAdapter {
    fn call_parts<'t>(&self, n: Node<'t>, src: &[u8]) -> Option<Call<'t>> {
        JavaAdapter.call_parts(n, src)
    }
    fn imports(&self, _root: Node, _src: &[u8]) -> AliasTable {
        AliasTable::new()
    }
    fn assignment<'t>(&self, n: Node<'t>) -> Option<(Node<'t>, Node<'t>)> {
        JavaAdapter.assignment(n)
    }
    fn function_scope(&self, n: Node) -> bool {
        matches!(
            n.kind(),
            "method_declaration" | "constructor_declaration" | "trigger_declaration"
        )
    }
    fn string_literal<'s>(&self, n: Node, src: &'s [u8]) -> Option<Cow<'s, str>> {
        JavaAdapter.string_literal(n, src)
    }
}
// ---- Bash ----
struct BashAdapter;
impl LangAdapter for BashAdapter {
    fn call_parts<'t>(&self, n: Node<'t>, src: &[u8]) -> Option<Call<'t>> {
        if n.kind() != "command" {
            return None;
        }
        let name = n.child_by_field_name("name")?;
        let mut cur = n.walk();
        let args = n
            .children_by_field_name("argument", &mut cur)
            .filter(|c| c.is_named() && !c.kind().contains("comment"))
            .collect();
        // `/bin/sh` is known as `sh`.
        let path = text(name, src).map(|t| t.rsplit('/').next().unwrap_or(t).to_owned());
        Some(Call {
            node: n,
            callee: name,
            path,
            receiver: None,
            args,
            kwargs: Vec::new(),
        })
    }
    fn imports(&self, _root: Node, _src: &[u8]) -> AliasTable {
        AliasTable::new()
    }
    fn assignment<'t>(&self, n: Node<'t>) -> Option<(Node<'t>, Node<'t>)> {
        if n.kind() != "variable_assignment" {
            return None;
        }
        Some((
            n.child_by_field_name("name")?,
            n.child_by_field_name("value")?,
        ))
    }
    fn function_scope(&self, n: Node) -> bool {
        n.kind() == "function_definition"
    }
    fn string_literal<'s>(&self, n: Node, src: &'s [u8]) -> Option<Cow<'s, str>> {
        let t = text(n, src)?;
        match n.kind() {
            "raw_string" => unquote(t, false).map(Cow::Borrowed),
            "string" => {
                let mut cur = n.walk();
                if n.named_children(&mut cur)
                    .any(|c| c.kind() != "string_content")
                {
                    return None;
                }
                unquote(t, false).map(Cow::Borrowed)
            }
            _ => None,
        }
    }
}
// ---- Solidity ----
struct SolidityAdapter;
/// The grammar wraps most operands in an `expression` node.
fn sol_unwrap(n: Node) -> Node {
    let mut n = n;
    while matches!(n.kind(), "expression" | "call_argument") && n.named_child_count() == 1 {
        n = n.named_child(0).unwrap_or(n);
    }
    n
}
impl SolidityAdapter {
    fn path(n: Node, src: &[u8]) -> Option<String> {
        let n = sol_unwrap(n);
        match n.kind() {
            "identifier" => text(n, src).map(str::to_owned),
            "member_expression" => {
                let o = Self::path(n.child_by_field_name("object")?, src)?;
                Some(format!(
                    "{o}.{}",
                    text(n.child_by_field_name("property")?, src)?
                ))
            }
            // `a.call{value: v}(x)`: the options do not change the callee.
            "struct_expression" => Self::path(n.child_by_field_name("type")?, src),
            "call_expression" => Self::path(n.child_by_field_name("function")?, src),
            _ => None,
        }
    }
}
impl LangAdapter for SolidityAdapter {
    fn call_parts<'t>(&self, n: Node<'t>, src: &[u8]) -> Option<Call<'t>> {
        if n.kind() != "call_expression" {
            return None;
        }
        let f = sol_unwrap(n.child_by_field_name("function")?);
        let f = if f.kind() == "struct_expression" {
            sol_unwrap(f.child_by_field_name("type")?)
        } else {
            f
        };
        let mut cur = n.walk();
        let args = n
            .named_children(&mut cur)
            .filter(|c| c.kind() == "call_argument")
            .map(sol_unwrap)
            .collect();
        let (callee, receiver) = match f.kind() {
            "member_expression" => match (
                f.child_by_field_name("property"),
                f.child_by_field_name("object"),
            ) {
                (Some(m), Some(o)) => (m, Some(sol_unwrap(o))),
                _ => (f, None),
            },
            _ => (f, None),
        };
        Some(Call {
            node: n,
            callee,
            path: Self::path(f, src),
            receiver,
            args,
            kwargs: Vec::new(),
        })
    }
    fn imports(&self, _root: Node, _src: &[u8]) -> AliasTable {
        AliasTable::new()
    }
    fn assignment<'t>(&self, n: Node<'t>) -> Option<(Node<'t>, Node<'t>)> {
        match n.kind() {
            "assignment_expression" => Some((
                sol_unwrap(n.child_by_field_name("left")?),
                sol_unwrap(n.child_by_field_name("right")?),
            )),
            "variable_declaration_statement" => {
                let d = child_of_kind(n, &["variable_declaration"])?;
                Some((
                    d.child_by_field_name("name")?,
                    sol_unwrap(n.child_by_field_name("value")?),
                ))
            }
            "state_variable_declaration" => Some((
                n.child_by_field_name("name")?,
                sol_unwrap(n.child_by_field_name("value")?),
            )),
            _ => None,
        }
    }
    fn function_scope(&self, n: Node) -> bool {
        matches!(
            n.kind(),
            "function_definition" | "modifier_definition" | "constructor_definition"
        )
    }
    fn string_literal<'s>(&self, n: Node, src: &'s [u8]) -> Option<Cow<'s, str>> {
        if n.kind() != "string_literal" {
            return None;
        }
        unquote(text(n, src)?, false).map(Cow::Borrowed)
    }
}
