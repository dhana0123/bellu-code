//! Terraform HCL loader with a bounded evaluator.
//!
//! * Variables (defaults, `terraform.tfvars`, `*.auto.tfvars`, module inputs),
//!   locals and local modules are evaluated as a fixed point (at most
//!   [`MAX_PASSES`] passes) so values that refer to each other out of order
//!   converge. Whatever does not converge, or cannot be evaluated (unknown
//!   variable, resource attribute, unsupported function), is the unknown
//!   sentinel and never an error (Req 23.5).
//! * Local modules (`./` or `../`) are evaluated recursively with a cycle
//!   guard. Any other source is never fetched: outputs are unknown and a
//!   warning names the module (Req 23.6).
//! * Only directories that no other scanned directory references as a module
//!   are evaluated as roots.
//!
//! Output value: `{ "resources": [ { "format": "terraform", "type", "name",
//! "address", "mode", "attributes", "__expanded_unknown__"? } ], "modules":
//! [ { "address", "source", "local" } ] }`. Nested blocks are arrays under the
//! block name. Resource spans are recorded at `/resources/N`.

use std::collections::{BTreeSet, HashMap};
use std::path::{Path, PathBuf};

use hcl::Expression;
use hcl::eval::{Context, Evaluate, FuncArgs, FuncDef, ParamType};
use hcl::structure::{Block, Body, Structure};
use serde_json::{Map, Value, json};

use crate::span::{Span, SpanIndex};
use crate::{IacDoc, IacFormat, LoadOutcome, Warning, contains_unknown, is_unknown, unknown};

/// Cap on fixed-point passes for locals, variables and module inputs.
pub const MAX_PASSES: usize = 32;
const MAX_MODULE_DEPTH: usize = 16;
const MAX_INSTANCES: usize = 256;
const MAX_TF_BYTES: u64 = 4 * 1024 * 1024;

struct TfBlock {
    ident: String,
    labels: Vec<String>,
    block: Block,
    file: String,
    span: Option<(usize, usize)>,
}

struct ParsedDir {
    blocks: Vec<TfBlock>,
}

struct Loader {
    base: PathBuf,
    /// `*.tf` files to read per canonical dir; other dirs read all of theirs.
    kept: HashMap<PathBuf, Vec<PathBuf>>,
    cache: HashMap<PathBuf, std::rc::Rc<ParsedDir>>,
    warnings: Vec<Warning>,
}

fn display(base: &Path, p: &Path) -> String {
    p.strip_prefix(base)
        .unwrap_or(p)
        .to_string_lossy()
        .replace('\\', "/")
}

fn tf_files(dir: &Path) -> Vec<PathBuf> {
    let Ok(rd) = std::fs::read_dir(dir) else {
        return Vec::new();
    };
    let mut v: Vec<PathBuf> = rd
        .filter_map(Result::ok)
        .map(|e| e.path())
        .filter(|p| p.is_file() && p.extension().is_some_and(|e| e == "tf"))
        .collect();
    v.sort();
    v
}

/// Lines of each top-level `{ ... }` block in HCL source, in source order.
/// Understands comments, quoted strings with `${}` templates, and heredocs.
#[must_use]
pub fn top_level_block_lines(src: &str) -> Vec<(usize, usize)> {
    #[derive(Clone, Copy)]
    enum M {
        Str,
        Interp(usize),
    }
    let b: Vec<char> = src.chars().collect();
    let mut stack: Vec<M> = Vec::new();
    let (mut line, mut depth) = (1usize, 0usize);
    let mut header: Option<usize> = None;
    let mut start = 0usize;
    let mut out = Vec::new();
    let mut i = 0;
    while i < b.len() {
        let c = b[i];
        if c == '\n' {
            line += 1;
            if depth == 0 && stack.is_empty() {
                header = None;
            }
            i += 1;
            continue;
        }
        match stack.last().copied() {
            Some(M::Str) => {
                if c == '\\' {
                    i += 1;
                } else if c == '"' {
                    stack.pop();
                } else if (c == '$' || c == '%') && b.get(i + 1) == Some(&'{') {
                    stack.push(M::Interp(0));
                    i += 1;
                } else if c == '$' && b.get(i + 1) == Some(&'$') && b.get(i + 2) == Some(&'{') {
                    i += 2;
                }
            }
            Some(M::Interp(n)) => match c {
                '"' => stack.push(M::Str),
                '{' => *stack.last_mut().unwrap() = M::Interp(n + 1),
                '}' if n == 0 => {
                    stack.pop();
                }
                '}' => *stack.last_mut().unwrap() = M::Interp(n - 1),
                _ => {}
            },
            None => {
                if c == '#' || (c == '/' && b.get(i + 1) == Some(&'/')) {
                    while i < b.len() && b[i] != '\n' {
                        i += 1;
                    }
                    continue;
                }
                if c == '/' && b.get(i + 1) == Some(&'*') {
                    i += 2;
                    while i + 1 < b.len() && !(b[i] == '*' && b[i + 1] == '/') {
                        if b[i] == '\n' {
                            line += 1;
                        }
                        i += 1;
                    }
                    i += 2;
                    continue;
                }
                if !c.is_whitespace() && depth == 0 && header.is_none() {
                    header = Some(line);
                }
                match c {
                    '"' => stack.push(M::Str),
                    '{' => {
                        if depth == 0 {
                            start = header.unwrap_or(line);
                        }
                        depth += 1;
                    }
                    '}' => {
                        depth = depth.saturating_sub(1);
                        if depth == 0 {
                            out.push((start, line));
                            header = None;
                        }
                    }
                    '<' if b.get(i + 1) == Some(&'<') => {
                        let mut j = i + 2;
                        if b.get(j) == Some(&'-') {
                            j += 1;
                        }
                        let mut tag = String::new();
                        while j < b.len() && (b[j].is_alphanumeric() || b[j] == '_') {
                            tag.push(b[j]);
                            j += 1;
                        }
                        if !tag.is_empty() {
                            // Skip to the end of the terminator line; the main
                            // loop then counts that line's own newline.
                            let mut p = j;
                            while p < b.len() && b[p] != '\n' {
                                p += 1;
                            }
                            while p < b.len() {
                                line += 1;
                                let k = p + 1;
                                let mut le = k;
                                while le < b.len() && b[le] != '\n' {
                                    le += 1;
                                }
                                let text: String = b[k.min(b.len())..le].iter().collect();
                                p = le;
                                if text.trim() == tag {
                                    break;
                                }
                            }
                            i = p;
                            continue;
                        }
                    }
                    _ => {}
                }
            }
        }
        i += 1;
    }
    out
}

impl Loader {
    fn parse_dir(&mut self, dir: &Path) -> std::rc::Rc<ParsedDir> {
        if let Some(p) = self.cache.get(dir) {
            return p.clone();
        }
        let mut blocks = Vec::new();
        let files = self.kept.get(dir).cloned().unwrap_or_else(|| tf_files(dir));
        for f in files {
            let name = display(&self.base, &f);
            let text = match std::fs::metadata(&f) {
                Ok(m) if m.len() > MAX_TF_BYTES => {
                    self.warn(
                        &name,
                        format!("skipped: file larger than {MAX_TF_BYTES} bytes"),
                    );
                    continue;
                }
                Ok(_) => match std::fs::read_to_string(&f) {
                    Ok(t) => t,
                    Err(e) => {
                        self.warn(&name, format!("cannot read file: {e}"));
                        continue;
                    }
                },
                Err(e) => {
                    self.warn(&name, format!("cannot read file: {e}"));
                    continue;
                }
            };
            let body = match hcl::parse(&text) {
                Ok(b) => b,
                Err(e) => {
                    self.warn(&name, format!("HCL parse error: {e}"));
                    continue;
                }
            };
            let lines = top_level_block_lines(&text);
            let parsed: Vec<&Block> = body
                .iter()
                .filter_map(|s| match s {
                    Structure::Block(b) => Some(b),
                    Structure::Attribute(_) => None,
                })
                .collect();
            let aligned = lines.len() == parsed.len();
            for (i, b) in parsed.into_iter().enumerate() {
                blocks.push(TfBlock {
                    ident: b.identifier().to_owned(),
                    labels: b.labels().iter().map(|l| l.as_str().to_owned()).collect(),
                    block: b.clone(),
                    file: name.clone(),
                    span: aligned.then(|| lines[i]),
                });
            }
        }
        let rc = std::rc::Rc::new(ParsedDir { blocks });
        self.cache.insert(dir.to_path_buf(), rc.clone());
        rc
    }

    fn warn(&mut self, file: &str, message: String) {
        self.warnings.push(Warning {
            file: file.to_owned(),
            message,
        });
    }
}

// ---------------------------------------------------------------- evaluation

fn to_hcl(v: &Value) -> hcl::Value {
    serde_json::from_value(v.clone()).unwrap_or(hcl::Value::Null)
}

fn from_hcl(v: &hcl::Value) -> Value {
    serde_json::to_value(v).unwrap_or_else(|_| unknown())
}

fn str_arg(a: &FuncArgs, i: usize) -> Result<String, String> {
    match a.get(i) {
        Some(hcl::Value::String(s)) => Ok(s.clone()),
        _ => Err("expected string".into()),
    }
}

fn base_context() -> Context<'static> {
    let mut ctx = Context::new();
    ctx.declare_func(
        "lower",
        FuncDef::builder()
            .param(ParamType::String)
            .build(|a| Ok(hcl::Value::String(str_arg(&a, 0)?.to_lowercase()))),
    );
    ctx.declare_func(
        "upper",
        FuncDef::builder()
            .param(ParamType::String)
            .build(|a| Ok(hcl::Value::String(str_arg(&a, 0)?.to_uppercase()))),
    );
    ctx.declare_func(
        "length",
        FuncDef::builder()
            .param(ParamType::Any)
            .build(|a| match a.first() {
                Some(hcl::Value::String(s)) => Ok(hcl::Value::from(s.chars().count() as u64)),
                Some(hcl::Value::Array(v)) => Ok(hcl::Value::from(v.len() as u64)),
                Some(hcl::Value::Object(m)) => Ok(hcl::Value::from(m.len() as u64)),
                _ => Err("length of a non-collection".into()),
            }),
    );
    ctx.declare_func(
        "concat",
        FuncDef::builder()
            .variadic_param(ParamType::Array(Box::new(ParamType::Any)))
            .build(|a| {
                let mut out = Vec::new();
                for v in a.iter() {
                    if let hcl::Value::Array(x) = v {
                        out.extend(x.iter().cloned());
                    }
                }
                Ok(hcl::Value::Array(out))
            }),
    );
    ctx.declare_func(
        "merge",
        FuncDef::builder()
            .variadic_param(ParamType::Object(Box::new(ParamType::Any)))
            .build(|a| {
                let mut out = hcl::Map::new();
                for v in a.iter() {
                    if let hcl::Value::Object(m) = v {
                        for (k, x) in m {
                            out.insert(k.clone(), x.clone());
                        }
                    }
                }
                Ok(hcl::Value::Object(out))
            }),
    );
    ctx
}

/// Values visible to expressions. Only fully known values are declared, so a
/// reference to anything unknown fails to evaluate and becomes unknown.
#[derive(Default, Clone)]
struct Env {
    vars: Map<String, Value>,
    locals: Map<String, Value>,
    modules: Map<String, Value>,
}

fn known_only(m: &Map<String, Value>) -> Value {
    Value::Object(
        m.iter()
            .filter(|(_, v)| !contains_unknown(v))
            .map(|(k, v)| (k.clone(), v.clone()))
            .collect(),
    )
}

fn make_ctx(env: &Env, extras: &[(String, Value)]) -> Context<'static> {
    let mut ctx = base_context();
    ctx.declare_var("var", to_hcl(&known_only(&env.vars)));
    ctx.declare_var("local", to_hcl(&known_only(&env.locals)));
    ctx.declare_var("module", to_hcl(&known_only(&env.modules)));
    ctx.declare_var(
        "path",
        to_hcl(&json!({"module": ".", "root": ".", "cwd": "."})),
    );
    for (k, v) in extras {
        if !contains_unknown(v) {
            ctx.declare_var(k.as_str(), to_hcl(v));
        }
    }
    ctx
}

fn eval_expr(e: &Expression, ctx: &Context) -> Value {
    match e {
        Expression::Array(a) => Value::Array(a.iter().map(|x| eval_expr(x, ctx)).collect()),
        Expression::Object(o) => {
            let mut m = Map::new();
            for (k, v) in o {
                let key = match k {
                    hcl::expr::ObjectKey::Identifier(i) => i.as_str().to_owned(),
                    hcl::expr::ObjectKey::Expression(Expression::String(s)) => s.clone(),
                    hcl::expr::ObjectKey::Expression(x) => match eval_expr(x, ctx) {
                        Value::String(s) => s,
                        _ => return unknown(),
                    },
                    _ => return unknown(),
                };
                m.insert(key, eval_expr(v, ctx));
            }
            Value::Object(m)
        }
        Expression::Parenthesis(x) => eval_expr(x, ctx),
        other => other
            .evaluate(ctx)
            .map_or_else(|_| unknown(), |v| from_hcl(&v)),
    }
}

const RESOURCE_META: [&str; 6] = [
    "count",
    "for_each",
    "depends_on",
    "provider",
    "lifecycle",
    "provisioner",
];

fn body_to_json(
    body: &Body,
    ctx: &Context,
    env: &Env,
    extras: &[(String, Value)],
    top: bool,
) -> Map<String, Value> {
    let mut attrs = Map::new();
    let mut blocks: Map<String, Value> = Map::new();
    for s in body.iter() {
        match s {
            Structure::Attribute(a) => {
                if top && RESOURCE_META.contains(&a.key()) {
                    continue;
                }
                attrs.insert(a.key().to_owned(), eval_expr(a.expr(), ctx));
            }
            Structure::Block(b) => {
                let id = b.identifier();
                if top && (RESOURCE_META.contains(&id) || id == "connection") {
                    continue;
                }
                if id == "dynamic" {
                    dynamic_block(b, ctx, env, extras, &mut blocks);
                    continue;
                }
                let child = body_to_json(b.body(), ctx, env, extras, false);
                push_block(&mut blocks, id, Value::Object(child));
            }
        }
    }
    for (k, v) in blocks {
        attrs.insert(k, v);
    }
    attrs
}

fn push_block(blocks: &mut Map<String, Value>, name: &str, v: Value) {
    match blocks.get_mut(name) {
        Some(Value::Array(a)) => a.push(v),
        // An earlier unknown marker from a dynamic block stays unknown.
        Some(_) => {}
        None => {
            blocks.insert(name.to_owned(), Value::Array(vec![v]));
        }
    }
}

fn dynamic_block(
    b: &Block,
    ctx: &Context,
    env: &Env,
    extras: &[(String, Value)],
    blocks: &mut Map<String, Value>,
) {
    let Some(name) = b.labels().first().map(|l| l.as_str().to_owned()) else {
        return;
    };
    let mut for_each = None;
    let mut iterator = name.clone();
    let mut content = None;
    for s in b.body().iter() {
        match s {
            Structure::Attribute(a) if a.key() == "for_each" => {
                for_each = Some(eval_expr(a.expr(), ctx))
            }
            Structure::Attribute(a) if a.key() == "iterator" => {
                iterator = match a.expr() {
                    Expression::Variable(v) => v.as_str().to_owned(),
                    Expression::String(s) => s.clone(),
                    _ => iterator,
                };
            }
            Structure::Block(c) if c.identifier() == "content" => content = Some(c),
            _ => {}
        }
    }
    let items: Option<Vec<(Value, Value)>> = match for_each {
        Some(Value::Array(a)) => Some(
            a.into_iter()
                .enumerate()
                .map(|(i, v)| (json!(i), v))
                .collect(),
        ),
        Some(Value::Object(m)) if !is_unknown(&Value::Object(m.clone())) => {
            Some(m.into_iter().map(|(k, v)| (Value::String(k), v)).collect())
        }
        _ => None,
    };
    let (Some(items), Some(content)) = (items, content) else {
        // Unknown iterator: the whole nested attribute is unknown.
        blocks.insert(name, unknown());
        return;
    };
    for (k, v) in items.into_iter().take(MAX_INSTANCES) {
        let mut ex = extras.to_vec();
        ex.push((iterator.clone(), json!({ "key": k, "value": v })));
        let c2 = make_ctx(env, &ex);
        let child = body_to_json(content.body(), &c2, env, &ex, false);
        push_block(blocks, &name, Value::Object(child));
    }
    blocks
        .entry(name)
        .or_insert_with(|| Value::Array(Vec::new()));
}

struct ModOut {
    resources: Vec<(Value, Option<Span>)>,
    outputs: Map<String, Value>,
    modules: Vec<Value>,
}

struct ModCall {
    name: String,
    file: String,
    source: Option<String>,
    inputs_expr: Vec<(String, Expression)>,
}

const MODULE_META: [&str; 6] = [
    "source",
    "version",
    "count",
    "for_each",
    "providers",
    "depends_on",
];

struct ModState {
    inputs: Map<String, Value>,
    out: Option<ModOut>,
}

fn local_module_dir(parent: &Path, source: &str) -> Option<PathBuf> {
    if source == "." || source == ".." || source.starts_with("./") || source.starts_with("../") {
        std::fs::canonicalize(parent.join(source)).ok()
    } else {
        None
    }
}

fn module_calls(parsed: &ParsedDir) -> Vec<ModCall> {
    let ctx = base_context();
    parsed
        .blocks
        .iter()
        .filter(|b| b.ident == "module" && !b.labels.is_empty())
        .map(|b| {
            let mut source = None;
            let mut inputs_expr = Vec::new();
            for s in b.block.body().iter() {
                if let Structure::Attribute(a) = s {
                    if a.key() == "source" {
                        if let Value::String(x) = eval_expr(a.expr(), &ctx) {
                            source = Some(x);
                        }
                    } else if !MODULE_META.contains(&a.key()) {
                        inputs_expr.push((a.key().to_owned(), a.expr().clone()));
                    }
                }
            }
            ModCall {
                name: b.labels[0].clone(),
                file: b.file.clone(),
                source,
                inputs_expr,
            }
        })
        .collect()
}

#[allow(clippy::too_many_arguments)]
fn eval_module(
    ld: &mut Loader,
    dir: &Path,
    inputs: Option<&Map<String, Value>>,
    tfvars: &Map<String, Value>,
    prefix: &str,
    stack: &mut Vec<PathBuf>,
) -> ModOut {
    let parsed = ld.parse_dir(dir);
    stack.push(dir.to_path_buf());
    let empty = Env::default();
    let empty_ctx = make_ctx(&empty, &[]);
    let mut env = Env::default();
    for b in parsed
        .blocks
        .iter()
        .filter(|b| b.ident == "variable" && !b.labels.is_empty())
    {
        let name = &b.labels[0];
        let v = if let Some(i) = inputs {
            i.get(name).cloned().or_else(|| default_of(b, &empty_ctx))
        } else {
            tfvars
                .get(name)
                .cloned()
                .or_else(|| default_of(b, &empty_ctx))
        };
        env.vars.insert(name.clone(), v.unwrap_or_else(unknown));
    }
    let locals: Vec<(String, Expression)> = parsed
        .blocks
        .iter()
        .filter(|b| b.ident == "locals")
        .flat_map(|b| {
            b.block.body().iter().filter_map(|s| match s {
                Structure::Attribute(a) => Some((a.key().to_owned(), a.expr().clone())),
                Structure::Block(_) => None,
            })
        })
        .collect();
    let calls = module_calls(&parsed);
    let mut state: HashMap<String, ModState> = HashMap::new();
    for pass in 0..MAX_PASSES {
        let ctx = make_ctx(&env, &[]);
        let mut changed = false;
        let mut new_locals = Vec::new();
        for (n, e) in &locals {
            let v = eval_expr(e, &ctx);
            if env.locals.get(n) != Some(&v) {
                new_locals.push((n.clone(), v));
            }
        }
        let mut new_inputs = Vec::new();
        for c in &calls {
            let m: Map<String, Value> = c
                .inputs_expr
                .iter()
                .map(|(k, e)| (k.clone(), eval_expr(e, &ctx)))
                .collect();
            let stale = state.get(&c.name).is_none_or(|s| s.inputs != m);
            if stale {
                new_inputs.push((c, m));
            }
        }
        drop(ctx);
        for (n, v) in new_locals {
            env.locals.insert(n, v);
            changed = true;
        }
        for (c, m) in new_inputs {
            let out = c
                .source
                .as_deref()
                .and_then(|s| local_module_dir(dir, s))
                .filter(|d| !stack.contains(d) && stack.len() < MAX_MODULE_DEPTH)
                .map(|d| {
                    let p = format!("{prefix}module.{}.", c.name);
                    eval_module(ld, &d, Some(&m), &Map::new(), &p, stack)
                });
            if let Some(o) = &out {
                env.modules
                    .insert(c.name.clone(), Value::Object(o.outputs.clone()));
            }
            state.insert(c.name.clone(), ModState { inputs: m, out });
            changed = true;
        }
        if !changed || pass + 1 == MAX_PASSES {
            break;
        }
    }
    // Non-local, missing or cyclic module sources: warn, outputs unknown.
    let mut modules_meta = Vec::new();
    for c in &calls {
        let local = state.get(&c.name).is_some_and(|s| s.out.is_some());
        if !local {
            let why = match c.source.as_deref() {
                None => "its source is not a literal string".to_owned(),
                Some(s) if local_module_dir(dir, s).is_some() => {
                    "it is part of a module cycle or nested too deeply".to_owned()
                }
                Some(s) if s.starts_with('.') => "the local path does not exist".to_owned(),
                Some(s) => format!("source `{s}` is not a local path and is not downloaded"),
            };
            ld.warn(
                &c.file,
                format!(
                    "module `{}`: outputs treated as unknown because {why}",
                    c.name
                ),
            );
        }
        modules_meta.push(json!({
            "address": format!("{prefix}module.{}", c.name),
            "source": c.source,
            "local": local,
        }));
    }

    let ctx = make_ctx(&env, &[]);
    let mut outputs = Map::new();
    for b in parsed
        .blocks
        .iter()
        .filter(|b| b.ident == "output" && !b.labels.is_empty())
    {
        let v = b
            .block
            .body()
            .iter()
            .find_map(|s| match s {
                Structure::Attribute(a) if a.key() == "value" => Some(eval_expr(a.expr(), &ctx)),
                _ => None,
            })
            .unwrap_or_else(unknown);
        outputs.insert(b.labels[0].clone(), v);
    }
    let mut resources = Vec::new();
    for b in parsed
        .blocks
        .iter()
        .filter(|b| b.ident == "resource" && b.labels.len() == 2)
    {
        for inst in instances(b, &ctx, &env, prefix) {
            let span = b.span.map(|(s, e)| Span {
                file: Some(b.file.clone()),
                start: s,
                end: e,
            });
            resources.push((inst, span));
        }
    }
    drop(ctx);
    for c in &calls {
        if let Some(ModState { out: Some(o), .. }) = state.remove(&c.name) {
            resources.extend(o.resources);
            modules_meta.extend(o.modules);
        }
    }
    stack.pop();
    ModOut {
        resources,
        outputs,
        modules: modules_meta,
    }
}

fn default_of(b: &TfBlock, ctx: &Context) -> Option<Value> {
    b.block.body().iter().find_map(|s| match s {
        Structure::Attribute(a) if a.key() == "default" => Some(eval_expr(a.expr(), ctx)),
        _ => None,
    })
}

fn instances(b: &TfBlock, ctx: &Context, env: &Env, prefix: &str) -> Vec<Value> {
    let (ty, name) = (&b.labels[0], &b.labels[1]);
    let base = format!("{prefix}{ty}.{name}");
    let attr = |k: &str| {
        b.block.body().iter().find_map(|s| match s {
            Structure::Attribute(a) if a.key() == k => Some(eval_expr(a.expr(), ctx)),
            _ => None,
        })
    };
    let make = |address: String, extras: Vec<(String, Value)>, unk: bool| {
        let c = if extras.is_empty() {
            None
        } else {
            Some(make_ctx(env, &extras))
        };
        let attrs = body_to_json(
            b.block.body(),
            c.as_ref().unwrap_or(ctx),
            env,
            &extras,
            true,
        );
        let mut v = json!({
            "format": "terraform",
            "type": ty,
            "name": name,
            "address": address,
            "mode": "managed",
            "attributes": Value::Object(attrs),
        });
        if unk {
            v["__expanded_unknown__"] = Value::Bool(true);
        }
        v
    };
    if let Some(c) = attr("count") {
        return match c.as_u64() {
            Some(n) => (0..n.min(MAX_INSTANCES as u64))
                .map(|i| {
                    make(
                        format!("{base}[{i}]"),
                        vec![("count".into(), json!({ "index": i }))],
                        false,
                    )
                })
                .collect(),
            None => vec![make(base, Vec::new(), true)],
        };
    }
    if let Some(f) = attr("for_each") {
        let items: Option<Vec<(String, Value)>> = match f {
            Value::Object(m) if !m.contains_key("__unknown__") => Some(m.into_iter().collect()),
            Value::Array(a) if a.iter().all(Value::is_string) => Some(
                a.into_iter()
                    .filter_map(|v| v.as_str().map(|s| (s.to_owned(), v.clone())))
                    .collect(),
            ),
            _ => None,
        };
        return match items {
            Some(items) => items
                .into_iter()
                .take(MAX_INSTANCES)
                .map(|(k, v)| {
                    make(
                        format!("{base}[\"{k}\"]"),
                        vec![("each".into(), json!({ "key": k, "value": v }))],
                        false,
                    )
                })
                .collect(),
            None => vec![make(base, Vec::new(), true)],
        };
    }
    vec![make(base, Vec::new(), false)]
}

// ------------------------------------------------------------------- entry

fn load_tfvars(ld: &mut Loader, dir: &Path) -> Map<String, Value> {
    let mut files: Vec<PathBuf> = Vec::new();
    let main = dir.join("terraform.tfvars");
    if main.is_file() {
        files.push(main);
    }
    if let Ok(rd) = std::fs::read_dir(dir) {
        let mut auto: Vec<PathBuf> = rd
            .filter_map(Result::ok)
            .map(|e| e.path())
            .filter(|p| {
                p.is_file()
                    && p.file_name()
                        .is_some_and(|n| n.to_string_lossy().ends_with(".auto.tfvars"))
            })
            .collect();
        auto.sort();
        files.extend(auto);
    }
    let ctx = make_ctx(&Env::default(), &[]);
    let mut out = Map::new();
    for f in files {
        let name = display(&ld.base, &f);
        match std::fs::read_to_string(&f)
            .map_err(|e| e.to_string())
            .and_then(|t| hcl::parse(&t).map_err(|e| e.to_string()))
        {
            Ok(body) => {
                for s in body.iter() {
                    if let Structure::Attribute(a) = s {
                        out.insert(a.key().to_owned(), eval_expr(a.expr(), &ctx));
                    }
                }
            }
            Err(e) => ld.warn(&name, format!("tfvars parse error: {e}")),
        }
    }
    out
}

/// Load Terraform from `dirs` (directories that directly contain `*.tf`
/// files). Each root directory yields one [`IacDoc`]. `base` is only used to
/// shorten file names in spans and warnings.
#[must_use]
pub fn load_terraform(base: &Path, dirs: &[PathBuf]) -> LoadOutcome {
    load(base, dirs, HashMap::new())
}

/// Like [`load_terraform`], but given the `*.tf` files to load. Their dirs
/// are the dirs to load, and only the listed files of those dirs are read.
/// Dirs reached only through a module call still read all their `*.tf`
/// files.
#[must_use]
pub fn load_terraform_files(base: &Path, files: &[PathBuf]) -> LoadOutcome {
    let mut dirs: Vec<PathBuf> = Vec::new();
    let mut kept: HashMap<PathBuf, Vec<PathBuf>> = HashMap::new();
    for f in files {
        let (Some(dir), Some(name)) = (f.parent(), f.file_name()) else {
            continue;
        };
        if !dirs.iter().any(|d| d == dir) {
            dirs.push(dir.to_path_buf());
        }
        if let Ok(c) = std::fs::canonicalize(dir) {
            kept.entry(c.clone()).or_default().push(c.join(name));
        }
    }
    for v in kept.values_mut() {
        v.sort();
        v.dedup();
    }
    load(base, &dirs, kept)
}

fn load(base: &Path, dirs: &[PathBuf], kept: HashMap<PathBuf, Vec<PathBuf>>) -> LoadOutcome {
    let mut ld = Loader {
        base: std::fs::canonicalize(base).unwrap_or_else(|_| base.to_path_buf()),
        kept,
        cache: HashMap::new(),
        warnings: Vec::new(),
    };
    let mut canon: Vec<PathBuf> = Vec::new();
    for d in dirs {
        match std::fs::canonicalize(d) {
            Ok(c) => {
                if !canon.contains(&c) {
                    canon.push(c);
                }
            }
            Err(e) => {
                let n = display(&ld.base, d);
                ld.warn(&n, format!("cannot open directory: {e}"));
            }
        }
    }
    canon.sort();
    let mut referenced: BTreeSet<PathBuf> = BTreeSet::new();
    for d in &canon {
        let parsed = ld.parse_dir(d);
        for c in module_calls(&parsed) {
            if let Some(t) = c.source.as_deref().and_then(|s| local_module_dir(d, s))
                && &t != d
            {
                referenced.insert(t);
            }
        }
    }
    let mut roots: Vec<&PathBuf> = canon.iter().filter(|d| !referenced.contains(*d)).collect();
    if roots.is_empty() {
        roots = canon.iter().collect();
    }
    let mut docs = Vec::new();
    for d in roots {
        if ld.parse_dir(d).blocks.is_empty() {
            continue;
        }
        let tfvars = load_tfvars(&mut ld, d);
        let mut stack = Vec::new();
        let out = eval_module(&mut ld, d, None, &tfvars, "", &mut stack);
        let mut spans = SpanIndex::new();
        let mut resources = Vec::new();
        for (i, (r, s)) in out.resources.into_iter().enumerate() {
            if let Some(s) = s {
                spans.insert(format!("/resources/{i}"), s);
            }
            resources.push(r);
        }
        docs.push(IacDoc {
            format: IacFormat::Terraform,
            file: display(&ld.base, d),
            doc_index: 0,
            value: json!({ "resources": resources, "modules": out.modules }),
            spans,
        });
    }
    let mut seen = BTreeSet::new();
    let warnings = ld
        .warnings
        .into_iter()
        .filter(|w| seen.insert((w.file.clone(), w.message.clone())))
        .collect();
    LoadOutcome { docs, warnings }
}
