//! The pattern matcher (task 13.3): rule patterns compiled to a [`Matcher`]
//! tree and evaluated against one parsed file.
//!
//! Leaf matchers read node lists collected by a single walk of the tree
//! ([`FileCtx`]), so the tree is walked once per file whatever the number of
//! rules. Composition uses the match algebra in [`crate::algebra`].
//!
//! Semantics worth knowing:
//! - A call's callee is compared against its alias-resolved path and its
//!   written path (Go `net/http` is also tried as `net.http`).
//! - `$X` as a whole callee or name segment binds one path segment.
//! - `args.positional` matches the first N arguments; extra arguments are
//!   allowed. `args.keyword` applies to Python keyword arguments only.
//! - `not` outside `all`, and `inside` outside `all` (where it equals its
//!   inner pattern), are accepted but carry no extra meaning.
use std::collections::HashMap;

use bellu_scan_rules::{
    ArgPattern, ArgsPattern, LiteralKind, Metavar, NamePattern, Pattern, compile_regex,
};
use regex::Regex;
use tree_sitter::Node;

use crate::adapter::{AliasTable, Call, LangAdapter, adapter_for};
use crate::algebra::{
    self, Bindings, Match, keep_inside, merge, normalize, remove_inside, remove_overlapping,
};
use crate::cond::MetaCond;
use crate::lang::Language;
use crate::parse::ParsedFile;
use crate::prefilter::Required;
use crate::taint::subscript_base;

// ---- per-file context ----

/// Node lists for one file, built by one walk of the tree.
pub struct FileCtx<'a> {
    pub src: &'a [u8],
    pub language: Language,
    pub(crate) adapter: &'static dyn LangAdapter,
    aliases: AliasTable,
    /// Python relative imports, for cross-file resolution only.
    relative: AliasTable,
    pub(crate) calls: Vec<Call<'a>>,
    members: Vec<(Node<'a>, String)>,
    pub(crate) functions: Vec<Node<'a>>,
    assigns: Vec<(Node<'a>, Node<'a>, Node<'a>)>,
    literals: Vec<Node<'a>>,
    exprs: Vec<Node<'a>>,
    complete: bool,
}

const MEMBER_KINDS: &[&str] = &[
    "member_expression",
    "attribute",
    "selector_expression",
    "field_access",
    "scoped_identifier",
    "member_access_expression",
    "field_expression",
    "navigation_expression",
    "qualified_identifier",
];
const STRING_KINDS: &[&str] = &[
    "string",
    "template_string",
    "interpreted_string_literal",
    "raw_string_literal",
    "string_literal",
    "encapsed_string",
    "verbatim_string_literal",
    "multiline_string_literal",
    "concatenated_string",
    // Swift, Bash and Groovy.
    "line_string_literal",
    "multi_line_string_literal",
    "raw_string",
    "character_literal",
];
const NUMBER_KINDS: &[&str] = &[
    "number",
    "integer",
    "float",
    "int_literal",
    "float_literal",
    "imaginary_literal",
    "decimal_integer_literal",
    "hex_integer_literal",
    "octal_integer_literal",
    "binary_integer_literal",
    "decimal_floating_point_literal",
    "hex_floating_point_literal",
    "integer_literal",
    "real_literal",
    "number_literal",
];
const OTHER_LITERAL_KINDS: &[&str] = &[
    "true",
    "false",
    "none",
    "null",
    "nil",
    "null_literal",
    "undefined",
    "boolean",
    "boolean_literal",
    "nullptr",
];

/// Kinds a standalone `$X` does not bind: statements, blocks, lists of
/// arguments and the like. Everything else that is a named node counts as
/// an expression.
fn is_expr_kind(kind: &str) -> bool {
    const SUFFIXES: &[&str] = &[
        "statement",
        "declaration",
        "definition",
        "block",
        "clause",
        "arguments",
        "argument_list",
        "parameters",
        "formal_parameters",
        "comment",
        "body",
        "expression_list",
    ];
    const EXACT: &[&str] = &[
        "program",
        "module",
        "source_file",
        "ERROR",
        "import_specifier",
        "named_imports",
    ];
    !EXACT.contains(&kind) && !SUFFIXES.iter().any(|s| kind.ends_with(s))
}

impl<'a> FileCtx<'a> {
    /// Walks the tree once. `needs_exprs` asks for the list of all
    /// expression nodes, which only a standalone metavariable uses.
    pub fn new(file: &'a ParsedFile, src: &'a [u8], needs_exprs: bool) -> Self {
        let adapter = adapter_for(file.language);
        let mut ctx = FileCtx {
            src,
            language: file.language,
            adapter,
            aliases: adapter.imports(file.root(), src),
            relative: if file.language == Language::Python {
                crate::adapter::python_relative_imports(file.root(), src)
            } else {
                AliasTable::new()
            },
            calls: Vec::new(),
            members: Vec::new(),
            functions: Vec::new(),
            assigns: Vec::new(),
            literals: Vec::new(),
            exprs: Vec::new(),
            complete: true,
        };
        let walked = file.visit_valid(|n| {
            if !n.is_named() || n.is_extra() {
                return std::ops::ControlFlow::Continue(());
            }
            let kind = n.kind();
            if let Some(c) = adapter.call_parts(n, src) {
                ctx.calls.push(c);
            }
            if MEMBER_KINDS.contains(&kind)
                && let Some(p) = path_of(n, src)
            {
                ctx.members.push((n, p));
            }
            // A bare decorator or annotation name (`@csrf_exempt`,
            // `[IgnoreAntiforgeryToken]`, `@Deprecated`) is a name use that no
            // call or member node covers, so `attribute` patterns see it too.
            if let Some(name) = annotation_name(n)
                && let Some(p) = path_of(name, src)
            {
                ctx.members.push((name, p));
            }
            if adapter.function_scope(n) {
                ctx.functions.push(n);
            }
            if let Some((l, r)) = adapter.assignment(n) {
                ctx.assigns.push((n, unwrap_single(l), unwrap_single(r)));
            }
            if STRING_KINDS.contains(&kind)
                || NUMBER_KINDS.contains(&kind)
                || OTHER_LITERAL_KINDS.contains(&kind)
            {
                ctx.literals.push(n);
            }
            if needs_exprs && is_expr_kind(kind) {
                ctx.exprs.push(n);
            }
            std::ops::ControlFlow::Continue(())
        });
        ctx.complete = walked;
        ctx
    }

    /// False when the deadline passed during the walk: the lists are partial.
    pub fn complete(&self) -> bool {
        self.complete
    }

    pub(crate) fn text(&self, n: Node) -> &'a str {
        n.utf8_text(self.src).unwrap_or("")
    }

    /// `path` with its first segment replaced through the import table, as
    /// recorded (module paths keep `/`). `None` when the first segment is not
    /// an import. Used to resolve calls into other files.
    pub(crate) fn raw_target(&self, path: &str) -> Option<String> {
        let (first, rest) = match path.split_once('.') {
            Some((f, r)) => (f, Some(r)),
            None => (path, None),
        };
        let target = self
            .aliases
            .get(first)
            .or_else(|| self.relative.get(first))?;
        Some(match rest {
            Some(r) => format!("{target}.{r}"),
            None => target.clone(),
        })
    }

    /// The names a dotted path can be known by: resolved through the alias
    /// table, then as written.
    pub(crate) fn candidates(&self, path: &str) -> Vec<String> {
        let (first, rest) = match path.split_once('.') {
            Some((f, r)) => (f, Some(r)),
            None => (path, None),
        };
        let mut out = Vec::new();
        if let Some(target) = self.aliases.get(first) {
            let target = target.strip_suffix(".default").unwrap_or(target);
            let join = |t: &str| match rest {
                Some(r) => format!("{t}.{r}"),
                None => t.to_owned(),
            };
            out.push(join(&target.replace('/', ".")));
            // Go rules name a package by its last path segment (`http.Get`),
            // which is what an unrenamed import gives, so a renamed import
            // (`h "net/http"`) must resolve to that spelling as well.
            if self.language == Language::Go
                && let Some((_, last)) = target.rsplit_once('/')
            {
                out.push(join(last));
            }
        }
        if !out.iter().any(|c| c == path) {
            out.push(path.to_owned());
        }
        out
    }
}

/// The name node of a Python decorator, a Java annotation or a C# attribute
/// that is a plain identifier.
fn annotation_name(n: Node) -> Option<Node> {
    let name = match n.kind() {
        "decorator" => n.named_child(0)?,
        "marker_annotation" | "annotation" | "attribute" => n.child_by_field_name("name")?,
        _ => return None,
    };
    (name.kind() == "identifier").then_some(name)
}

/// Dotted text of a name chain (`a.b.c`), `None` for anything computed.
pub(crate) fn path_of(n: Node, src: &[u8]) -> Option<String> {
    let k = n.kind();
    if matches!(
        k,
        "identifier"
            | "property_identifier"
            | "field_identifier"
            | "package_identifier"
            | "type_identifier"
            | "this"
            | "super"
            | "variable_name"
            | "instance_variable"
            | "constant"
            | "name"
            | "self"
            | "namespace_identifier"
            | "simple_identifier"
            | "self_expression"
    ) {
        return n.utf8_text(src).ok().map(str::to_owned);
    }
    if k == "navigation_expression" && n.child_by_field_name("target").is_some() {
        // Swift: `target` and a `navigation_suffix` that holds the member.
        let o = path_of(n.child_by_field_name("target")?, src)?;
        let s = n.child_by_field_name("suffix")?;
        let m = s.child_by_field_name("suffix").unwrap_or(s);
        return Some(format!("{o}.{}", m.utf8_text(src).ok()?));
    }
    if k == "navigation_expression" {
        return kotlin_path(n, src);
    }
    let (obj, name) = match k {
        "member_expression" => ("object", "property"),
        "attribute" => ("object", "attribute"),
        "selector_expression" => ("operand", "field"),
        "field_access" => ("object", "field"),
        // Rust names the prefix `path`, Java `scope`.
        "scoped_identifier" if n.child_by_field_name("scope").is_none() => ("path", "name"),
        "scoped_identifier" => ("scope", "name"),
        "qualified_identifier" => ("scope", "name"),
        // Rust names the object `value`, C and C++ `argument`.
        "field_expression" if n.child_by_field_name("value").is_some() => ("value", "field"),
        "field_expression" => ("argument", "field"),
        // PHP names the object `object`, C# names it `expression`.
        "member_access_expression" if n.child_by_field_name("object").is_some() => {
            ("object", "name")
        }
        "member_access_expression" => ("expression", "name"),
        _ => return None,
    };
    let o = path_of(n.child_by_field_name(obj)?, src)?;
    let m = n.child_by_field_name(name)?.utf8_text(src).ok()?;
    Some(format!("{o}.{m}"))
}

/// Path of a Kotlin `a.b` or `a?.b`: the grammar gives the object and the
/// member as two unnamed-field children.
fn kotlin_path(n: Node, src: &[u8]) -> Option<String> {
    if n.named_child_count() != 2 {
        return None;
    }
    let obj = n.named_child(0)?;
    let member = n.named_child(1)?;
    if member.kind() != "identifier" {
        return None;
    }
    let mut obj = obj;
    // `a!!.b` and `a?.b`: the postfix is not part of the name.
    while obj.kind() == "unary_expression" && obj.utf8_text(src).is_ok_and(|t| t.ends_with("!!")) {
        obj = obj
            .child_by_field_name("argument")
            .or_else(|| obj.named_child(0))?;
    }
    let o = if obj.kind() == "this_expression" {
        "this".to_owned()
    } else {
        path_of(obj, src)?
    };
    Some(format!("{o}.{}", member.utf8_text(src).ok()?))
}
/// Go wraps single targets and values in an `expression_list`.
pub(crate) fn unwrap_single(n: Node) -> Node {
    if matches!(n.kind(), "expression_list" | "pattern_list") && n.named_child_count() == 1 {
        return n.named_child(0).unwrap_or(n);
    }
    n
}

/// Name of the method a call invokes; `None` without a receiver.
pub(crate) fn method_name<'a>(c: &Call<'a>, src: &'a [u8]) -> Option<&'a str> {
    let r = c.receiver?;
    let node = if c.callee.start_byte() >= r.end_byte() {
        c.callee
    } else {
        ["property", "attribute", "field", "name"]
            .iter()
            .find_map(|f| c.callee.child_by_field_name(f))?
    };
    node.utf8_text(src).ok()
}

fn first_identifier(n: Node) -> Option<Node> {
    if matches!(
        n.kind(),
        "identifier" | "variable_name" | "simple_identifier"
    ) {
        return Some(n);
    }
    let mut cur = n.walk();
    n.named_children(&mut cur).find_map(first_identifier)
}

/// The identifier nodes that name the parameters of a function node.
pub(crate) fn param_names<'a>(f: Node<'a>) -> Vec<Node<'a>> {
    // Swift and Solidity list each parameter as a direct child.
    let mut cur0 = f.walk();
    let direct: Vec<Node<'a>> = f
        .named_children(&mut cur0)
        .filter(|c| c.kind() == "parameter")
        .collect();
    if !direct.is_empty() {
        return direct
            .into_iter()
            .filter_map(|p| {
                let mut c = p.walk();
                p.children_by_field_name("name", &mut c)
                    .filter(|n| matches!(n.kind(), "identifier" | "simple_identifier"))
                    .last()
            })
            .collect();
    }
    let Some(params) = parameter_list(f) else {
        return Vec::new();
    };
    if params.kind() == "identifier" {
        return vec![params];
    }
    let mut out = Vec::new();
    let mut cur = params.walk();
    for p in params.named_children(&mut cur) {
        if p.kind() == "identifier" {
            out.push(p);
            continue;
        }
        // Go lists several names in one declaration.
        let mut names: Vec<Node> = Vec::new();
        let mut c2 = p.walk();
        names.extend(p.children_by_field_name("name", &mut c2));
        if names.is_empty() {
            names.extend(
                ["pattern", "left"]
                    .iter()
                    .find_map(|f| p.child_by_field_name(f)),
            );
        }
        if names.is_empty() {
            names.extend(first_identifier(p));
        }
        out.extend(names.into_iter().filter_map(|n| {
            if matches!(
                n.kind(),
                "identifier" | "variable_name" | "simple_identifier"
            ) {
                Some(n)
            } else {
                first_identifier(n)
            }
        }));
    }
    out
}

/// The parameter list of a function node. C and C++ keep it on the function
/// declarator, Kotlin has no field name for it.
fn parameter_list(f: Node) -> Option<Node> {
    if let Some(p) = f
        .child_by_field_name("parameters")
        .or_else(|| f.child_by_field_name("parameter"))
    {
        return Some(p);
    }
    if let Some(mut d) = f.child_by_field_name("declarator") {
        // `int *f(int a)` wraps the function declarator in a pointer.
        while matches!(
            d.kind(),
            "pointer_declarator" | "reference_declarator" | "parenthesized_declarator"
        ) {
            d = d
                .child_by_field_name("declarator")
                .or_else(|| d.named_child(0))?;
        }
        return d.child_by_field_name("parameters");
    }
    let mut cur = f.walk();
    f.named_children(&mut cur)
        .find(|c| c.kind() == "function_value_parameters")
}
/// The body of a function node: the block or the expression it evaluates.
pub(crate) fn function_body(f: Node) -> Option<Node> {
    if let Some(b) = f.child_by_field_name("body") {
        return Some(b);
    }
    // Kotlin: `function_body` wraps a block or `= expression`.
    let mut cur = f.walk();
    let wrapper = f
        .named_children(&mut cur)
        .find(|c| c.kind() == "function_body")?;
    wrapper.named_child(0)
}
fn is_bytes_literal(text: &str) -> bool {
    let prefix: String = text
        .chars()
        .take_while(|c| c.is_ascii_alphabetic())
        .collect();
    prefix.chars().any(|c| c == 'b' || c == 'B')
}

// ---- names ----

#[derive(Debug, Clone)]
pub(crate) enum Seg {
    Lit(String),
    Meta(String),
    Any,
    Alt(Vec<String>),
}

/// A compiled [`NamePattern`].
#[derive(Debug, Clone)]
pub(crate) enum Name {
    Regex(Regex),
    Path(Vec<Seg>),
}

impl Name {
    pub(crate) fn new(p: &NamePattern) -> Result<Name, String> {
        let s = p.as_str();
        if p.is_regex() {
            return compile_regex(&s[1..s.len() - 1]).map(Name::Regex);
        }
        Ok(Name::Path(
            s.split('.')
                .map(|seg| {
                    if seg == "*" {
                        Seg::Any
                    } else if seg.starts_with('$') {
                        Seg::Meta(seg.to_owned())
                    } else if let Some(inner) =
                        seg.strip_prefix('(').and_then(|r| r.strip_suffix(')'))
                    {
                        Seg::Alt(inner.split('|').map(str::to_owned).collect())
                    } else {
                        Seg::Lit(seg.to_owned())
                    }
                })
                .collect(),
        ))
    }

    /// Bindings when `s` fits the pattern.
    pub(crate) fn matches(&self, s: &str) -> Option<Bindings> {
        match self {
            Name::Regex(re) => re.is_match(s).then(Bindings::new),
            Name::Path(segs) => {
                let parts: Vec<&str> = s.split('.').collect();
                if parts.len() != segs.len() {
                    return None;
                }
                let mut b = Bindings::new();
                for (seg, part) in segs.iter().zip(parts) {
                    match seg {
                        Seg::Lit(l) if l == part => {}
                        Seg::Any => {}
                        Seg::Alt(alts) if alts.iter().any(|a| a == part) => {}
                        Seg::Meta(m) => {
                            if b.get(m).is_some_and(|old| old != part) {
                                return None;
                            }
                            b.insert(m.clone(), part.to_owned());
                        }
                        _ => return None,
                    }
                }
                Some(b)
            }
        }
    }

    /// First binding set over several spellings of the same name.
    pub(crate) fn matches_any(&self, names: &[String]) -> Vec<Bindings> {
        let mut out: Vec<Bindings> = Vec::new();
        for n in names {
            if let Some(b) = self.matches(n)
                && !out.contains(&b)
            {
                out.push(b);
            }
        }
        out
    }

    pub(crate) fn required(&self) -> Required {
        match self {
            Name::Regex(_) => Required::Always,
            Name::Path(segs) => match segs.last() {
                Some(Seg::Lit(l)) => Required::Lit(l.clone()),
                Some(Seg::Alt(a)) => Required::or(a.iter().cloned().map(Required::Lit).collect()),
                _ => Required::Always,
            },
        }
    }
}

// ---- arguments ----

#[derive(Debug, Clone)]
pub(crate) enum ArgM {
    /// `...` matches any argument.
    Wild,
    /// Source text with metavariables.
    Text {
        re: Regex,
        vars: Vec<String>,
    },
    Node(Box<Matcher>),
}

impl ArgM {
    fn compile(p: &ArgPattern) -> Result<ArgM, String> {
        match p {
            ArgPattern::Node(n) => Ok(ArgM::Node(Box::new(Matcher::compile(n)?))),
            ArgPattern::Text(t) => {
                let t = t.trim();
                if t == "..." {
                    return Ok(ArgM::Wild);
                }
                let mut re = String::from("^");
                let mut vars = Vec::new();
                let bytes = t.as_bytes();
                let mut i = 0;
                while i < t.len() {
                    if bytes[i] == b'$' {
                        let mut j = i + 1;
                        while j < t.len()
                            && (bytes[j].is_ascii_uppercase()
                                || bytes[j].is_ascii_digit()
                                || bytes[j] == b'_')
                        {
                            j += 1;
                        }
                        if Metavar::is_valid(&t[i..j]) {
                            re.push_str("(.+?)");
                            vars.push(t[i..j].to_owned());
                            i = j;
                            continue;
                        }
                    }
                    let ch = t[i..].chars().next().unwrap_or(' ');
                    if !ch.is_whitespace() {
                        re.push_str(&regex::escape(ch.encode_utf8(&mut [0; 4])));
                    }
                    i += ch.len_utf8();
                }
                re.push('$');
                let re = Regex::new(&re).map_err(|e| format!("argument text `{t}`: {e}"))?;
                Ok(ArgM::Text { re, vars })
            }
        }
    }

    fn required(&self) -> Required {
        match self {
            ArgM::Node(m) => m.required(),
            _ => Required::Always,
        }
    }

    fn uses_exprs(&self) -> bool {
        matches!(self, ArgM::Node(m) if m.uses_exprs())
    }
}

fn strip_ws(s: &str) -> String {
    s.chars().filter(|c| !c.is_whitespace()).collect()
}

/// Pre-evaluated argument matchers of one call leaf.
struct ArgEval<'m> {
    m: &'m ArgM,
    /// Span to bindings, for `ArgM::Node`.
    set: Option<HashMap<(usize, usize), Vec<Bindings>>>,
}

impl ArgEval<'_> {
    fn options(&self, arg: Node, ctx: &FileCtx) -> Vec<Bindings> {
        match self.m {
            ArgM::Wild => vec![Bindings::new()],
            ArgM::Text { re, vars } => {
                let text = strip_ws(ctx.text(arg));
                let Some(caps) = re.captures(&text) else {
                    return Vec::new();
                };
                let mut b = Bindings::new();
                for (i, v) in vars.iter().enumerate() {
                    let val = caps.get(i + 1).map_or("", |m| m.as_str());
                    // Whitespace was stripped for the comparison; bind the
                    // original text when the whole argument is the variable.
                    let val = if vars.len() == 1 && re.as_str() == "^(.+?)$" {
                        ctx.text(arg).trim()
                    } else {
                        val
                    };
                    if b.get(v).is_some_and(|old| old != val) {
                        return Vec::new();
                    }
                    b.insert(v.clone(), val.to_owned());
                }
                vec![b]
            }
            ArgM::Node(_) => self
                .set
                .as_ref()
                .and_then(|s| s.get(&(arg.start_byte(), arg.end_byte())))
                .cloned()
                .unwrap_or_default(),
        }
    }
}

#[derive(Debug, Clone, Default)]
pub(crate) struct Args {
    positional: Vec<ArgM>,
    keyword: Vec<(String, ArgM)>,
}

impl Args {
    fn compile(a: &Option<ArgsPattern>) -> Result<Option<Args>, String> {
        let Some(a) = a else { return Ok(None) };
        Ok(Some(Args {
            positional: a
                .positional
                .iter()
                .map(ArgM::compile)
                .collect::<Result<_, _>>()?,
            keyword: a
                .keyword
                .iter()
                .map(|(k, v)| Ok((k.clone(), ArgM::compile(v)?)))
                .collect::<Result<_, String>>()?,
        }))
    }

    fn all(&self) -> impl Iterator<Item = &ArgM> {
        self.positional
            .iter()
            .chain(self.keyword.iter().map(|(_, m)| m))
    }

    fn required(&self) -> Required {
        let mut parts: Vec<Required> = self
            .keyword
            .iter()
            .map(|(k, _)| Required::Lit(k.clone()))
            .collect();
        parts.extend(self.all().map(ArgM::required));
        Required::and(parts)
    }

    fn prepare(&self, ctx: &FileCtx) -> Vec<ArgEval<'_>> {
        self.all()
            .map(|m| ArgEval {
                m,
                set: match m {
                    ArgM::Node(inner) => {
                        let mut map: HashMap<(usize, usize), Vec<Bindings>> = HashMap::new();
                        for x in inner.eval(ctx) {
                            map.entry((x.start, x.end)).or_default().push(x.bindings);
                        }
                        Some(map)
                    }
                    _ => None,
                },
            })
            .collect()
    }

    /// Binding sets under which the call's arguments fit; empty = no fit.
    fn fit(&self, call: &Call, evals: &[ArgEval], ctx: &FileCtx) -> Vec<Bindings> {
        let mut acc = vec![Bindings::new()];
        let step = |acc: Vec<Bindings>, arg: Option<Node>, ev: &ArgEval| -> Vec<Bindings> {
            let Some(arg) = arg else { return Vec::new() };
            let opts = ev.options(arg, ctx);
            let mut next = Vec::new();
            for a in &acc {
                for o in &opts {
                    if let Some(m) = merge(a, o) {
                        next.push(m);
                    }
                }
            }
            next.sort();
            next.dedup();
            next
        };
        for (i, ev) in evals.iter().take(self.positional.len()).enumerate() {
            acc = step(acc, call.args.get(i).copied(), ev);
            if acc.is_empty() {
                return acc;
            }
        }
        for ((name, _), ev) in self.keyword.iter().zip(&evals[self.positional.len()..]) {
            let arg = call.kwargs.iter().find(|(k, _)| k == name).map(|(_, n)| *n);
            acc = step(acc, arg, ev);
            if acc.is_empty() {
                return acc;
            }
        }
        acc
    }
}

// ---- the matcher tree ----

/// A compiled pattern.
#[derive(Debug, Clone)]
pub(crate) enum Matcher {
    Any(Vec<Matcher>),
    All(Vec<Matcher>),
    Not(Box<Matcher>),
    Inside(Box<Matcher>),
    Call {
        callee: Name,
        args: Option<Args>,
    },
    Method {
        name: Name,
        args: Option<Args>,
    },
    ReceiverCall {
        receiver: Name,
        method: Name,
        args: Option<Args>,
    },
    Attribute(Name),
    Param(Name),
    Literal(LiteralKind),
    Assign {
        target: Option<Name>,
        value: Option<Box<Matcher>>,
    },
    Function {
        name: Option<Name>,
        params: Vec<Name>,
    },
    Metavar(String),
}

impl Matcher {
    /// Compiles a rule pattern. Errors name the bad regex or argument text.
    pub fn compile(p: &Pattern) -> Result<Matcher, String> {
        let list = |v: &[Pattern]| {
            v.iter()
                .map(Matcher::compile)
                .collect::<Result<Vec<_>, _>>()
        };
        Ok(match p {
            Pattern::Any(v) => Matcher::Any(list(v)?),
            Pattern::All(v) => Matcher::All(list(v)?),
            Pattern::Not(b) => Matcher::Not(Box::new(Matcher::compile(b)?)),
            Pattern::Inside(b) => Matcher::Inside(Box::new(Matcher::compile(b)?)),
            Pattern::Call(c) => Matcher::Call {
                callee: Name::new(&c.callee)?,
                args: Args::compile(&c.args)?,
            },
            Pattern::Method(m) => Matcher::Method {
                name: Name::new(&m.name)?,
                args: Args::compile(&m.args)?,
            },
            Pattern::ReceiverCall(r) => Matcher::ReceiverCall {
                receiver: Name::new(&r.receiver)?,
                method: Name::new(&r.method)?,
                args: Args::compile(&r.args)?,
            },
            Pattern::Attribute(n) => Matcher::Attribute(Name::new(n)?),
            Pattern::Param(n) => Matcher::Param(Name::new(n)?),
            Pattern::Literal(k) => Matcher::Literal(*k),
            Pattern::Assign(a) => Matcher::Assign {
                target: a.target.as_ref().map(Name::new).transpose()?,
                value: a
                    .value
                    .as_ref()
                    .map(|v| Matcher::compile(v).map(Box::new))
                    .transpose()?,
            },
            Pattern::Function(f) => Matcher::Function {
                name: f.name.as_ref().map(Name::new).transpose()?,
                params: f.params.iter().map(Name::new).collect::<Result<_, _>>()?,
            },
            Pattern::Metavar(m) => Matcher::Metavar(m.as_str().to_owned()),
        })
    }

    /// Literals a file must contain for this pattern to match (prefilter).
    pub fn required(&self) -> Required {
        let args = |a: &Option<Args>| a.as_ref().map_or(Required::Always, Args::required);
        match self {
            Matcher::Any(v) => Required::or(v.iter().map(Matcher::required).collect()),
            Matcher::All(v) => Required::and(
                v.iter()
                    .filter(|m| !matches!(m, Matcher::Not(_)))
                    .map(Matcher::required)
                    .collect(),
            ),
            Matcher::Not(_) => Required::Always,
            Matcher::Inside(m) => m.required(),
            Matcher::Call { callee, args: a } => Required::and(vec![callee.required(), args(a)]),
            Matcher::Method { name, args: a } => Required::and(vec![name.required(), args(a)]),
            Matcher::ReceiverCall {
                receiver,
                method,
                args: a,
            } => Required::and(vec![receiver.required(), method.required(), args(a)]),
            Matcher::Attribute(n) | Matcher::Param(n) => n.required(),
            Matcher::Literal(_) | Matcher::Metavar(_) => Required::Always,
            Matcher::Assign { target, value } => Required::and(vec![
                target.as_ref().map_or(Required::Always, Name::required),
                value.as_ref().map_or(Required::Always, |v| v.required()),
            ]),
            Matcher::Function { name, params } => {
                let mut parts = vec![name.as_ref().map_or(Required::Always, Name::required)];
                parts.extend(params.iter().map(Name::required));
                Required::and(parts)
            }
        }
    }

    /// True when a standalone metavariable occurs, which needs the
    /// expression list of [`FileCtx`].
    pub fn uses_exprs(&self) -> bool {
        match self {
            Matcher::Metavar(_) => true,
            Matcher::Any(v) | Matcher::All(v) => v.iter().any(Matcher::uses_exprs),
            Matcher::Not(m) | Matcher::Inside(m) => m.uses_exprs(),
            Matcher::Assign { value, .. } => value.as_ref().is_some_and(|v| v.uses_exprs()),
            Matcher::Call { args, .. }
            | Matcher::Method { args, .. }
            | Matcher::ReceiverCall { args, .. } => {
                args.as_ref().is_some_and(|a| a.all().any(ArgM::uses_exprs))
            }
            _ => false,
        }
    }

    /// The match set of this pattern over the file, normalized.
    pub fn eval(&self, ctx: &FileCtx) -> Vec<Match> {
        match self {
            Matcher::Any(v) => algebra::union(v.iter().map(|m| m.eval(ctx))),
            Matcher::All(v) => eval_all(v, ctx),
            Matcher::Not(_) => Vec::new(),
            Matcher::Inside(m) => m.eval(ctx),
            Matcher::Call { callee, args } => eval_calls(ctx, args.as_ref(), |c| {
                let Some(p) = &c.path else { return Vec::new() };
                callee.matches_any(&ctx.candidates(p))
            }),
            Matcher::Method { name, args } => eval_calls(ctx, args.as_ref(), |c| {
                method_name(c, ctx.src)
                    .and_then(|n| name.matches(n))
                    .into_iter()
                    .collect()
            }),
            Matcher::ReceiverCall {
                receiver,
                method,
                args,
            } => eval_calls(ctx, args.as_ref(), |c| {
                let (Some(r), Some(m)) = (c.receiver, method_name(c, ctx.src)) else {
                    return Vec::new();
                };
                let Some(rp) = path_of(r, ctx.src) else {
                    return Vec::new();
                };
                let Some(mb) = method.matches(m) else {
                    return Vec::new();
                };
                receiver
                    .matches_any(&ctx.candidates(&rp))
                    .into_iter()
                    .filter_map(|rb| merge(&rb, &mb))
                    .collect()
            }),
            Matcher::Attribute(name) => {
                let mut out = Vec::new();
                for (n, p) in &ctx.members {
                    for b in name.matches_any(&ctx.candidates(p)) {
                        out.push(Match::new(n.start_byte(), n.end_byte(), b));
                    }
                }
                normalize(out)
            }
            Matcher::Param(name) => {
                let mut out = Vec::new();
                for f in &ctx.functions {
                    for p in param_names(*f) {
                        if let Some(b) = name.matches(ctx.text(p)) {
                            out.push(Match::new(p.start_byte(), p.end_byte(), b));
                        }
                    }
                }
                normalize(out)
            }
            Matcher::Literal(kind) => normalize(
                ctx.literals
                    .iter()
                    .filter(|n| literal_fits(*kind, **n, ctx))
                    .map(|n| Match::new(n.start_byte(), n.end_byte(), Bindings::new()))
                    .collect(),
            ),
            Matcher::Assign { target, value } => {
                eval_assign(ctx, target.as_ref(), value.as_deref())
            }
            Matcher::Function { name, params } => eval_functions(ctx, name.as_ref(), params),
            Matcher::Metavar(v) => normalize(
                ctx.exprs
                    .iter()
                    .map(|n| {
                        let mut b = Bindings::new();
                        b.insert(v.clone(), ctx.text(*n).to_owned());
                        Match::new(n.start_byte(), n.end_byte(), b)
                    })
                    .collect(),
            ),
        }
    }
}

fn eval_all(terms: &[Matcher], ctx: &FileCtx) -> Vec<Match> {
    let mut cur: Option<Vec<Match>> = None;
    for t in terms
        .iter()
        .filter(|t| !matches!(t, Matcher::Not(_) | Matcher::Inside(_)))
    {
        let s = t.eval(ctx);
        cur = Some(match cur {
            None => s,
            Some(c) => algebra::join(&c, &s),
        });
        if cur.as_ref().is_some_and(Vec::is_empty) {
            return Vec::new();
        }
    }
    let mut cur = cur.unwrap_or_default();
    for t in terms {
        if let Matcher::Inside(inner) = t {
            cur = keep_inside(&cur, &inner.eval(ctx));
        }
    }
    for t in terms {
        if let Matcher::Not(inner) = t {
            cur = match &**inner {
                Matcher::Inside(p) => remove_inside(&cur, &p.eval(ctx)),
                other => remove_overlapping(&cur, &other.eval(ctx)),
            };
        }
        if cur.is_empty() {
            break;
        }
    }
    cur
}

fn eval_calls(
    ctx: &FileCtx,
    args: Option<&Args>,
    head: impl Fn(&Call) -> Vec<Bindings>,
) -> Vec<Match> {
    let evals = args.map(|a| a.prepare(ctx));
    let mut out = Vec::new();
    for c in &ctx.calls {
        let heads = head(c);
        if heads.is_empty() {
            continue;
        }
        let tails = match (args, &evals) {
            (Some(a), Some(e)) => a.fit(c, e, ctx),
            _ => vec![Bindings::new()],
        };
        for h in &heads {
            for t in &tails {
                if let Some(b) = merge(h, t) {
                    out.push(Match::new(c.node.start_byte(), c.node.end_byte(), b));
                }
            }
        }
    }
    normalize(out)
}

fn literal_fits(kind: LiteralKind, n: Node, ctx: &FileCtx) -> bool {
    let k = n.kind();
    let is_string = STRING_KINDS.contains(&k);
    let bytes = is_string && is_bytes_literal(ctx.text(n));
    match kind {
        LiteralKind::String => {
            is_string && !bytes && ctx.adapter.string_literal(n, ctx.src).is_some()
        }
        LiteralKind::Bytes => bytes,
        LiteralKind::Number => NUMBER_KINDS.contains(&k),
        LiteralKind::Any => true,
    }
}

fn eval_assign(ctx: &FileCtx, target: Option<&Name>, value: Option<&Matcher>) -> Vec<Match> {
    let values: Option<HashMap<(usize, usize), Vec<Bindings>>> = value.map(|v| {
        let mut map: HashMap<(usize, usize), Vec<Bindings>> = HashMap::new();
        for m in v.eval(ctx) {
            map.entry((m.start, m.end)).or_default().push(m.bindings);
        }
        map
    });
    let mut out = Vec::new();
    for (n, l, r) in &ctx.assigns {
        let tb: Vec<Bindings> = match target {
            None => vec![Bindings::new()],
            Some(t) => {
                // `buf[i] = x` assigns to `buf`.
                let Some(p) = path_of(*l, ctx.src)
                    .or_else(|| subscript_base(*l).and_then(|b| path_of(b, ctx.src)))
                else {
                    continue;
                };
                t.matches_any(&ctx.candidates(&p))
            }
        };
        let vb: Vec<Bindings> = match &values {
            None => vec![Bindings::new()],
            Some(map) => map
                .get(&(r.start_byte(), r.end_byte()))
                .cloned()
                .unwrap_or_default(),
        };
        for a in &tb {
            for b in &vb {
                if let Some(m) = merge(a, b) {
                    out.push(Match::new(n.start_byte(), n.end_byte(), m));
                }
            }
        }
    }
    normalize(out)
}

fn eval_functions(ctx: &FileCtx, name: Option<&Name>, params: &[Name]) -> Vec<Match> {
    let mut out = Vec::new();
    for f in &ctx.functions {
        let mut acc: Vec<Bindings> = match name {
            None => vec![Bindings::new()],
            Some(n) => {
                let Some(id) = f.child_by_field_name("name") else {
                    continue;
                };
                n.matches(ctx.text(id)).into_iter().collect()
            }
        };
        if !params.is_empty() {
            let names: Vec<&str> = param_names(*f).iter().map(|p| ctx.text(*p)).collect();
            for pat in params {
                let opts: Vec<Bindings> = names.iter().filter_map(|n| pat.matches(n)).collect();
                let mut next = Vec::new();
                for a in &acc {
                    for o in &opts {
                        if let Some(m) = merge(a, o) {
                            next.push(m);
                        }
                    }
                }
                acc = next;
            }
        }
        for b in acc {
            out.push(Match::new(f.start_byte(), f.end_byte(), b));
        }
    }
    normalize(out)
}

// ---- compiled pattern rule ----

/// A pattern rule ready to run: matcher, prefilter formula and optional
/// metavariable conditions.
#[derive(Debug, Clone)]
pub struct PatternRule {
    matcher: Matcher,
    required: Required,
    conds: Vec<MetaCond>,
    needs_exprs: bool,
}

impl PatternRule {
    pub fn compile(p: &Pattern) -> Result<Self, String> {
        let matcher = Matcher::compile(p)?;
        Ok(PatternRule {
            required: matcher.required(),
            needs_exprs: matcher.uses_exprs(),
            matcher,
            conds: Vec::new(),
        })
    }

    /// Adds metavariable conditions. Each variable must be bound by a
    /// positive term of `pattern`, or the condition could never hold.
    pub fn with_conditions(
        mut self,
        pattern: &Pattern,
        conds: Vec<MetaCond>,
    ) -> Result<Self, String> {
        let bound = pattern.bound_metavars();
        for c in &conds {
            if !bound.contains(c.var()) {
                return Err(format!(
                    "condition on {} which no positive term of the pattern binds",
                    c.var()
                ));
            }
        }
        self.conds = conds;
        Ok(self)
    }

    pub fn required(&self) -> &Required {
        &self.required
    }

    pub fn needs_exprs(&self) -> bool {
        self.needs_exprs
    }

    /// Matches in the file that satisfy every condition, sorted by span.
    pub fn find(&self, ctx: &FileCtx) -> Vec<Match> {
        let mut v = self.matcher.eval(ctx);
        if !self.conds.is_empty() {
            v.retain(|m| self.conds.iter().all(|c| c.holds(&m.bindings)));
        }
        v
    }
}
