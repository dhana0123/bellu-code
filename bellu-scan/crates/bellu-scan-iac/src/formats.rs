//! More configuration formats (Requirement 24.10, task 21.52): docker-compose,
//! Ansible, ARM (and compiled Bicep), Pulumi, Serverless Framework, OpenAPI,
//! Crossplane and Knative.
//!
//! Like the CI loaders, every document stays the file as written, so a rule
//! can read any key and its result path is a real path into the file. The
//! loader adds normalized lists whose entries carry `at`, the path tokens of
//! the value in the file:
//!
//! - docker-compose: `compose_env` `{service, name, value, at}` and
//!   `compose_ports` `{service, host_ip, published, target, protocol, at}`.
//! - Ansible: the plays are wrapped as `{plays, ansible_tasks}`; a task is
//!   `{module, key, args, cmd, name, task, at}` with `ansible.builtin.` removed.
//! - ARM: `arm_resources`, every resource including child resources and
//!   nested templates, with the full `type`. A `[expression]` string becomes
//!   the unknown value, so no finding depends on it (Req 23.5).
//! - Pulumi: `pulumi_resources` `{name, token, provider, module, kind,
//!   properties, options, at}` and `pulumi_config` `{key, value, secure, at}`.
//! - Crossplane: `crossplane_resources` `{group, provider, service, kind,
//!   name, for_provider, at}` for managed resources and Composition bases.
//! - Knative: `knative_containers` `{kind, name, container, at}`.
//!
//! Serverless and OpenAPI documents are used as written.
use serde_json::{Map, Value, json};

use crate::IacFormat;
use crate::span::{Span, SpanIndex};

type Path = Vec<Value>;

fn child(base: &Path, tok: impl Into<Value>) -> Path {
    let mut p = base.clone();
    p.push(tok.into());
    p
}

fn at(p: &Path) -> Value {
    Value::Array(p.clone())
}

fn lower_base(name: &str) -> String {
    let n = name.replace('\\', "/").to_ascii_lowercase();
    n.rsplit('/').next().unwrap_or(&n).to_owned()
}

fn path_has_dir(name: &str, dirs: &[&str]) -> bool {
    let n = name.replace('\\', "/").to_ascii_lowercase();
    let mut parts: Vec<&str> = n.split('/').collect();
    parts.pop();
    parts.iter().any(|p| dirs.contains(p))
}

/// Cheap candidate formats from raw text of a YAML or JSON file. The real
/// decision is made by [`classify`] and [`k8s_extra`].
#[must_use]
pub fn sniff_text(name: &str, text: &str) -> Vec<IacFormat> {
    let base = lower_base(name);
    let mut out = Vec::new();
    let named = base.starts_with("docker-compose") || base.starts_with("compose.");
    if named || (text.contains("services") && (text.contains("image") || text.contains("build"))) {
        out.push(IacFormat::DockerCompose);
    }
    if text.contains("hosts")
        || text.contains("import_playbook")
        || path_has_dir(name, &["tasks", "handlers"])
    {
        out.push(IacFormat::Ansible);
    }
    if text.contains("contentVersion") || text.contains("deploymentTemplate") {
        out.push(IacFormat::Arm);
    }
    if text.contains("runtime") || text.contains("config") || base.starts_with("pulumi.") {
        out.push(IacFormat::Pulumi);
    }
    if text.contains("provider") && text.contains("service") {
        out.push(IacFormat::Serverless);
    }
    if text.contains("openapi") || text.contains("swagger") {
        out.push(IacFormat::OpenApi);
    }
    if text.contains("crossplane.io") || text.contains("upbound.io") {
        out.push(IacFormat::Crossplane);
    }
    if text.contains("knative.dev") {
        out.push(IacFormat::Knative);
    }
    out
}

fn has_any_key(v: &Value, keys: &[&str]) -> bool {
    v.as_object()
        .is_some_and(|m| keys.iter().any(|k| m.contains_key(*k)))
}

fn scalar_text(v: &Value) -> Option<String> {
    match v {
        Value::String(s) => Some(s.clone()),
        Value::Number(n) => Some(n.to_string()),
        Value::Bool(b) => Some(b.to_string()),
        _ => None,
    }
}

/// Decide which of the non-Kubernetes formats of this module `doc` is, and
/// return the document with its normalized lists. `None` when it is none.
#[must_use]
pub fn classify(
    name: &str,
    doc: &Value,
    spans: &SpanIndex,
) -> Option<(IacFormat, Value, SpanIndex)> {
    if doc.is_array() {
        return load_ansible(name, doc, spans);
    }
    let m = doc.as_object()?;
    if is_arm(doc) {
        return Some((IacFormat::Arm, load_arm(doc.clone()), spans.clone()));
    }
    if is_openapi(m) {
        return Some((IacFormat::OpenApi, doc.clone(), spans.clone()));
    }
    if is_serverless(m) {
        return Some((IacFormat::Serverless, doc.clone(), spans.clone()));
    }
    if let Some(v) = load_pulumi(name, doc) {
        return Some((IacFormat::Pulumi, v, spans.clone()));
    }
    if is_compose(name, m) {
        return Some((
            IacFormat::DockerCompose,
            load_compose(doc.clone()),
            spans.clone(),
        ));
    }
    None
}

// ------------------------------------------------------------ docker-compose

fn is_compose(name: &str, m: &Map<String, Value>) -> bool {
    let Some(services) = m.get("services").and_then(Value::as_object) else {
        return false;
    };
    if m.contains_key("apiVersion") {
        return false;
    }
    let base = lower_base(name);
    let named = base.starts_with("docker-compose") || base.starts_with("compose.");
    services.values().all(|s| s.is_object() || s.is_null())
        && (named
            || services
                .values()
                .any(|s| has_any_key(s, &["image", "build"])))
}

/// Split a short-syntax port such as `127.0.0.1:8080:80/tcp`.
fn parse_short_port(text: &str) -> Option<(String, String, String, String)> {
    if text.contains('$') {
        return None;
    }
    let (rest, proto) = match text.split_once('/') {
        Some((r, p)) => (r, p),
        None => (text, "tcp"),
    };
    let (host_ip, tail) = if let Some(stripped) = rest.strip_prefix('[') {
        let end = stripped.find(']')?;
        (
            stripped[..end].to_owned(),
            stripped[end + 1..].trim_start_matches(':'),
        )
    } else {
        let parts = rest.split(':').count();
        if parts >= 3 {
            let i = rest.find(':')?;
            (rest[..i].to_owned(), &rest[i + 1..])
        } else {
            (String::new(), rest)
        }
    };
    let (published, target) = match tail.rsplit_once(':') {
        Some((p, t)) => (p.to_owned(), t.to_owned()),
        None => (String::new(), tail.to_owned()),
    };
    let first = |s: String| s.split('-').next().unwrap_or("").to_owned();
    Some((host_ip, first(published), first(target), proto.to_owned()))
}

fn load_compose(mut doc: Value) -> Value {
    let mut env = Vec::new();
    let mut ports = Vec::new();
    if let Some(services) = doc.get("services").and_then(Value::as_object) {
        for (sname, svc) in services {
            let base: Path = vec![json!("services"), json!(sname)];
            match svc.get("environment") {
                Some(Value::Object(m)) => {
                    for (k, v) in m {
                        let value = scalar_text(v).map_or(Value::Null, Value::String);
                        let p = child(&child(&base, "environment"), k.as_str());
                        env.push(
                            json!({"service": sname, "name": k, "value": value, "at": at(&p)}),
                        );
                    }
                }
                Some(Value::Array(a)) => {
                    for (i, e) in a.iter().enumerate() {
                        let Some(text) = e.as_str() else { continue };
                        let (k, v) = match text.split_once('=') {
                            Some((k, v)) => (k, Value::String(v.to_owned())),
                            None => (text, Value::Null),
                        };
                        let p = child(&child(&base, "environment"), i);
                        env.push(json!({"service": sname, "name": k, "value": v, "at": at(&p)}));
                    }
                }
                _ => {}
            }
            if let Some(list) = svc.get("ports").and_then(Value::as_array) {
                for (i, e) in list.iter().enumerate() {
                    let p = at(&child(&child(&base, "ports"), i));
                    let entry = match e {
                        Value::String(_) | Value::Number(_) => {
                            let text = scalar_text(e).unwrap_or_default();
                            parse_short_port(&text)
                        }
                        Value::Object(o) => {
                            let g = |k: &str| o.get(k).and_then(scalar_text).unwrap_or_default();
                            Some((g("host_ip"), g("published"), g("target"), {
                                let p = g("protocol");
                                if p.is_empty() { "tcp".to_owned() } else { p }
                            }))
                        }
                        _ => None,
                    };
                    if let Some((host_ip, published, target, protocol)) = entry {
                        ports.push(
                            json!({"service": sname, "host_ip": host_ip, "published": published,
                            "target": target, "protocol": protocol, "at": p}),
                        );
                    }
                }
            }
        }
    }
    if let Value::Object(m) = &mut doc {
        m.insert("compose_env".into(), Value::Array(env));
        m.insert("compose_ports".into(), Value::Array(ports));
    }
    doc
}

// ------------------------------------------------------------------- Ansible

const TASK_KEYWORDS: &[&str] = &[
    "name",
    "when",
    "register",
    "become",
    "become_user",
    "become_method",
    "become_flags",
    "become_exe",
    "loop",
    "loop_control",
    "vars",
    "tags",
    "notify",
    "listen",
    "ignore_errors",
    "ignore_unreachable",
    "changed_when",
    "failed_when",
    "delegate_to",
    "delegate_facts",
    "run_once",
    "no_log",
    "environment",
    "args",
    "until",
    "retries",
    "delay",
    "async",
    "poll",
    "check_mode",
    "diff",
    "connection",
    "debugger",
    "module_defaults",
    "throttle",
    "any_errors_fatal",
    "remote_user",
    "port",
    "timeout",
    "collections",
    "block",
    "rescue",
    "always",
];

const PLAY_TASK_KEYS: [&str; 4] = ["tasks", "pre_tasks", "post_tasks", "handlers"];

fn load_ansible(
    name: &str,
    doc: &Value,
    spans: &SpanIndex,
) -> Option<(IacFormat, Value, SpanIndex)> {
    let items = doc.as_array()?;
    if items.is_empty() || !items.iter().all(Value::is_object) {
        return None;
    }
    let playbook = items.iter().any(|i| {
        i.get("import_playbook").is_some()
            || (i.get("hosts").is_some()
                && has_any_key(
                    i,
                    &[
                        "tasks",
                        "pre_tasks",
                        "post_tasks",
                        "handlers",
                        "roles",
                        "gather_facts",
                        "vars",
                        "become",
                        "connection",
                    ],
                ))
    });
    let tasks_file = !playbook && path_has_dir(name, &["tasks", "handlers"]);
    if !playbook && !tasks_file {
        return None;
    }
    let root: Path = vec![json!("plays")];
    let mut tasks = Vec::new();
    if playbook {
        for (i, play) in items.iter().enumerate() {
            let p = child(&root, i);
            for key in PLAY_TASK_KEYS {
                if let Some(list) = play.get(key) {
                    collect_tasks(list, &child(&p, key), 0, &mut tasks);
                }
            }
        }
    } else {
        collect_tasks(doc, &root, 0, &mut tasks);
    }
    let value = json!({"plays": doc, "ansible_tasks": tasks, "tasks_file": tasks_file});
    let mut remapped = SpanIndex::new();
    for (k, s) in spans.iter() {
        remapped.insert(format!("/plays{k}"), s.clone());
    }
    if let Some(whole) = spans.get("") {
        remapped.insert("", whole.clone());
    } else if let Some(s) = remapped.get("/plays").cloned() {
        remapped.insert("", Span { file: None, ..s });
    }
    Some((IacFormat::Ansible, value, remapped))
}

fn collect_tasks(list: &Value, base: &Path, depth: usize, out: &mut Vec<Value>) {
    let Some(items) = list.as_array() else { return };
    if depth > 8 {
        return;
    }
    for (i, t) in items.iter().enumerate() {
        let Some(obj) = t.as_object() else { continue };
        let p = child(base, i);
        if obj.contains_key("block") {
            for key in ["block", "rescue", "always"] {
                if let Some(l) = obj.get(key) {
                    collect_tasks(l, &child(&p, key), depth + 1, out);
                }
            }
        } else if let Some(entry) = task_entry(obj, &p) {
            out.push(entry);
        }
    }
}

fn strip_collection(m: &str) -> &str {
    m.strip_prefix("ansible.builtin.")
        .or_else(|| m.strip_prefix("ansible.legacy."))
        .unwrap_or(m)
}

fn task_entry(obj: &Map<String, Value>, p: &Path) -> Option<Value> {
    let key = obj
        .keys()
        .find(|k| !TASK_KEYWORDS.contains(&k.as_str()) && !k.starts_with("with_"))?;
    let val = &obj[key];
    let (module, mut args, raw): (String, Map<String, Value>, Option<String>) = match key.as_str() {
        "action" | "local_action" => match val {
            Value::Object(m) => {
                let module = m
                    .get("module")
                    .and_then(Value::as_str)
                    .unwrap_or("")
                    .to_owned();
                let mut rest = m.clone();
                rest.remove("module");
                (module, rest, None)
            }
            Value::String(s) => {
                let (m, rest) = s
                    .split_once(char::is_whitespace)
                    .unwrap_or((s.as_str(), ""));
                (m.to_owned(), Map::new(), Some(rest.trim().to_owned()))
            }
            _ => return None,
        },
        k => match val {
            Value::Object(m) => (k.to_owned(), m.clone(), None),
            Value::String(s) => (k.to_owned(), Map::new(), Some(s.clone())),
            _ => (k.to_owned(), Map::new(), None),
        },
    };
    if let Some(Value::Object(extra)) = obj.get("args") {
        for (k, v) in extra {
            args.insert(k.clone(), v.clone());
        }
    }
    if let Some(r) = &raw {
        args.insert("_raw_params".into(), Value::String(r.clone()));
    }
    let cmd = args
        .get("cmd")
        .or_else(|| args.get("_raw_params"))
        .and_then(Value::as_str)
        .unwrap_or("")
        .to_owned();
    let mut task = obj.clone();
    task.remove(key);
    Some(json!({
        "module": strip_collection(&module),
        "key": key,
        "args": args,
        "cmd": cmd,
        "name": obj.get("name").and_then(Value::as_str).unwrap_or(""),
        "task": task,
        "at": at(p),
    }))
}

// ----------------------------------------------------------------------- ARM

fn is_arm(doc: &Value) -> bool {
    let schema = doc.get("$schema").and_then(Value::as_str).unwrap_or("");
    if schema.to_ascii_lowercase().contains("deploymenttemplate") {
        return true;
    }
    doc.get("contentVersion").is_some_and(Value::is_string)
        && (doc
            .get("resources")
            .is_some_and(|r| r.is_array() || r.is_object()))
}

/// `[concat(...)]` is an ARM expression; `[[x]` is an escaped literal.
fn is_arm_expression(s: &str) -> bool {
    let t = s.trim();
    t.starts_with('[') && t.ends_with(']') && !t.starts_with("[[")
}

fn resolve_expressions(v: Value) -> Value {
    match v {
        Value::String(s) if is_arm_expression(&s) => crate::unknown(),
        Value::Array(a) => Value::Array(a.into_iter().map(resolve_expressions).collect()),
        Value::Object(m) => Value::Object(
            m.into_iter()
                .map(|(k, v)| (k, resolve_expressions(v)))
                .collect(),
        ),
        other => other,
    }
}

/// Load an ARM template (also the output of `bicep build`).
#[must_use]
pub fn load_arm(doc: Value) -> Value {
    let mut doc = resolve_expressions(doc);
    let mut list = Vec::new();
    if let Some(res) = doc.get("resources") {
        collect_arm(res, &vec![json!("resources")], "", 0, &mut list);
    }
    if let Value::Object(m) = &mut doc {
        m.insert("arm_resources".into(), Value::Array(list));
    }
    doc
}

fn collect_arm(res: &Value, base: &Path, parent_type: &str, depth: usize, out: &mut Vec<Value>) {
    if depth > 8 {
        return;
    }
    let items: Vec<(Path, &Value)> = match res {
        Value::Array(a) => a
            .iter()
            .enumerate()
            .map(|(i, r)| (child(base, i), r))
            .collect(),
        Value::Object(m) => m
            .iter()
            .map(|(k, r)| (child(base, k.as_str()), r))
            .collect(),
        _ => return,
    };
    for (p, r) in items {
        let Some(obj) = r.as_object() else { continue };
        let mut full = obj
            .get("type")
            .and_then(Value::as_str)
            .unwrap_or("")
            .to_owned();
        if !parent_type.is_empty()
            && !full.is_empty()
            && !full
                .to_ascii_lowercase()
                .starts_with(&parent_type.to_ascii_lowercase())
            && !full.contains('.')
        {
            full = format!("{parent_type}/{full}");
        }
        let mut entry = obj.clone();
        entry.remove("resources");
        if obj.get("type").is_some_and(Value::is_string) {
            entry.insert("type".into(), Value::String(full.clone()));
        }
        entry.insert("at".into(), at(&p));
        out.push(Value::Object(entry));
        if let Some(children) = obj.get("resources") {
            collect_arm(children, &child(&p, "resources"), &full, depth + 1, out);
        }
        if let Some(inner) = r.pointer("/properties/template/resources") {
            let base = child(&child(&child(&p, "properties"), "template"), "resources");
            collect_arm(inner, &base, "", depth + 1, out);
        }
    }
}

// -------------------------------------------------------------------- Pulumi

const STACK_KEYS: [&str; 5] = [
    "config",
    "secretsprovider",
    "encryptionsalt",
    "encryptedkey",
    "backend",
];

fn load_pulumi(name: &str, doc: &Value) -> Option<Value> {
    let m = doc.as_object()?;
    let project = m.get("runtime").is_some() && m.get("name").is_some_and(Value::is_string);
    let named = lower_base(name).starts_with("pulumi.");
    let stack = !project
        && m.contains_key("config")
        && m.keys().all(|k| STACK_KEYS.contains(&k.as_str()))
        && m.get("config")
            .and_then(Value::as_object)
            .is_some_and(|c| !c.is_empty() && (named || c.keys().all(|k| k.contains(':'))));
    if !project && !stack {
        return None;
    }
    let mut resources = Vec::new();
    if let Some(res) = m.get("resources").and_then(Value::as_object) {
        for (rname, r) in res {
            let Some(token) = r.get("type").and_then(Value::as_str) else {
                continue;
            };
            let mut segs = token.split(':');
            let provider = segs.next().unwrap_or("").to_ascii_lowercase();
            let module = segs
                .next()
                .unwrap_or("")
                .split('/')
                .next()
                .unwrap_or("")
                .to_ascii_lowercase();
            let kind = token.rsplit(':').next().unwrap_or("").to_ascii_lowercase();
            resources.push(json!({
                "name": rname, "token": token, "provider": provider, "module": module,
                "kind": kind,
                "properties": r.get("properties").cloned().unwrap_or_else(|| json!({})),
                "options": r.get("options").cloned().unwrap_or_else(|| json!({})),
                "at": ["resources", rname],
            }));
        }
    }
    let mut config = Vec::new();
    if let Some(c) = m.get("config").and_then(Value::as_object) {
        for (k, v) in c {
            let (value, secure) = match v {
                Value::Object(o) if o.contains_key("secure") => (None, true),
                Value::Object(o) if project => (
                    o.get("default").and_then(scalar_text),
                    o.get("secret").and_then(Value::as_bool) == Some(true),
                ),
                Value::Object(o) => (o.get("value").and_then(scalar_text), false),
                other => (scalar_text(other), false),
            };
            config.push(json!({
                "key": k, "value": value.map_or(Value::Null, Value::String),
                "secure": secure, "at": ["config", k],
            }));
        }
    }
    let mut out = doc.clone();
    if let Value::Object(o) = &mut out {
        o.insert("pulumi_resources".into(), Value::Array(resources));
        o.insert("pulumi_config".into(), Value::Array(config));
    }
    Some(out)
}

// ---------------------------------------------------------------- Serverless

fn is_serverless(m: &Map<String, Value>) -> bool {
    let service = m
        .get("service")
        .is_some_and(|s| s.is_string() || s.is_object());
    let provider = m
        .get("provider")
        .and_then(Value::as_object)
        .is_some_and(|p| p.contains_key("name") || p.contains_key("runtime"));
    service && provider
}

// ------------------------------------------------------------------- OpenAPI

fn is_openapi(m: &Map<String, Value>) -> bool {
    let version = |k: &str, prefix: &str| {
        m.get(k)
            .and_then(scalar_text)
            .is_some_and(|v| v.starts_with(prefix))
    };
    (version("openapi", "3") || version("swagger", "2"))
        && (m.get("paths").is_some() || m.get("info").is_some() || m.get("components").is_some())
}

// ------------------------------------------------- Crossplane and Knative

fn api_group(doc: &Value) -> Option<&str> {
    let api = doc.get("apiVersion")?.as_str()?;
    Some(api.split_once('/').map_or("", |(g, _)| g))
}

/// A Kubernetes document that is also a Crossplane or Knative object gives a
/// second document of that format; the Kubernetes document is kept as is.
#[must_use]
pub fn k8s_extra(doc: &Value) -> Option<(IacFormat, Value)> {
    let group = api_group(doc)?;
    if group.ends_with("knative.dev") {
        Some((IacFormat::Knative, load_knative(doc.clone())))
    } else if group.ends_with("crossplane.io") || group.ends_with("upbound.io") {
        Some((IacFormat::Crossplane, load_crossplane(doc.clone())))
    } else {
        None
    }
}

fn load_knative(mut doc: Value) -> Value {
    let kind = doc
        .get("kind")
        .and_then(Value::as_str)
        .unwrap_or("")
        .to_owned();
    let name = doc
        .pointer("/metadata/name")
        .and_then(Value::as_str)
        .unwrap_or("")
        .to_owned();
    let base: Option<Path> = match kind.as_str() {
        "Service" | "Configuration" => Some(vec![json!("spec"), json!("template"), json!("spec")]),
        "Revision" => Some(vec![json!("spec")]),
        _ => None,
    };
    let mut list = Vec::new();
    if let Some(base) = base {
        let spec = base
            .iter()
            .try_fold(&doc, |cur, t| cur.get(t.as_str().unwrap_or("")));
        for key in ["containers", "initContainers"] {
            if let Some(cs) = spec.and_then(|s| s.get(key)).and_then(Value::as_array) {
                for (i, c) in cs.iter().enumerate() {
                    if c.is_object() {
                        let p = child(&child(&base, key), i);
                        list.push(
                            json!({"kind": kind, "name": name, "container": c, "at": at(&p)}),
                        );
                    }
                }
            }
        }
    }
    if let Value::Object(m) = &mut doc {
        m.insert("knative_containers".into(), Value::Array(list));
    }
    doc
}

fn xp_entry(obj: &Value, base: &Path) -> Option<Value> {
    let group = api_group(obj)?;
    let managed = (group.ends_with(".upbound.io") || group.ends_with(".crossplane.io"))
        && !group.starts_with("pkg.")
        && !group.starts_with("apiextensions.");
    if !managed {
        return None;
    }
    let for_provider = obj.pointer("/spec/forProvider").filter(|v| v.is_object())?;
    let provider = ["aws", "azure", "gcp"]
        .iter()
        .find(|p| group.contains(&format!(".{p}.")))
        .copied()
        .unwrap_or("");
    let p = child(&child(base, "spec"), "forProvider");
    Some(json!({
        "group": group,
        "provider": provider,
        "service": group.split('.').next().unwrap_or(""),
        "kind": obj.get("kind").and_then(Value::as_str).unwrap_or(""),
        "name": obj.pointer("/metadata/name").and_then(Value::as_str).unwrap_or(""),
        "for_provider": for_provider,
        "at": at(&p),
    }))
}

fn load_crossplane(mut doc: Value) -> Value {
    let mut list = Vec::new();
    if let Some(e) = xp_entry(&doc, &Vec::new()) {
        list.push(e);
    }
    let mut bases: Vec<(Path, &Value)> = Vec::new();
    let spec: Path = vec![json!("spec")];
    if let Some(a) = doc.pointer("/spec/resources").and_then(Value::as_array) {
        for (i, r) in a.iter().enumerate() {
            if let Some(b) = r.get("base") {
                bases.push((child(&child(&child(&spec, "resources"), i), "base"), b));
            }
        }
    }
    if let Some(steps) = doc.pointer("/spec/pipeline").and_then(Value::as_array) {
        for (j, s) in steps.iter().enumerate() {
            if let Some(a) = s.pointer("/input/resources").and_then(Value::as_array) {
                for (i, r) in a.iter().enumerate() {
                    if let Some(b) = r.get("base") {
                        let p = child(&child(&child(&spec, "pipeline"), j), "input");
                        bases.push((child(&child(&child(&p, "resources"), i), "base"), b));
                    }
                }
            }
        }
    }
    for (p, b) in bases {
        if let Some(e) = xp_entry(b, &p) {
            list.push(e);
        }
    }
    if let Value::Object(m) = &mut doc {
        m.insert("crossplane_resources".into(), Value::Array(list));
    }
    doc
}
