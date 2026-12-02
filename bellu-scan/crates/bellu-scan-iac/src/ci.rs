//! CI pipeline files: GitHub Actions, GitLab CI, Azure Pipelines, CircleCI and
//! Bitbucket Pipelines (Requirement 24.5 to 24.9).
//!
//! The document stays the file as written, so a rule can read any key and its
//! result path is a real path into the file (and so has a line span). The
//! loader adds four normalized lists that the same rule can read for every
//! format. Each entry carries `at`, the path tokens of the value in the file:
//!
//! - `ci_scripts`: `{text, at}` for each shell command string.
//! - `ci_images`: `{kind, ref, at}` for container images (`image`, `service`,
//!   `container`, `machine`, `docker`), CI actions (`action`, `workflow`),
//!   orbs (`orb`) and Bitbucket pipes (`pipe`). Local actions are not listed.
//! - `ci_variables`: `{name, value, kind, at}` for literal variable values
//!   (`kind` is `string`, `number` or `bool`; numbers and booleans are text).
//! - `ci_includes`: GitLab `include:` entries as `{kind, target, ref, at}`.

use serde_json::{Map, Value, json};

use crate::IacFormat;

type Path = Vec<Value>;

fn child(base: &Path, tok: impl Into<Value>) -> Path {
    let mut p = base.clone();
    p.push(tok.into());
    p
}

fn at(p: &Path) -> Value {
    Value::Array(p.clone())
}

fn is_yaml_name(lower: &str) -> bool {
    lower.ends_with(".yml") || lower.ends_with(".yaml")
}

/// The format a file name implies, if any (`.github/workflows/*.yml`,
/// `.gitlab-ci.yml`, `azure-pipelines*.yml`, `.circleci/config.yml`,
/// `bitbucket-pipelines.yml`).
#[must_use]
pub fn format_by_name(name: &str) -> Option<IacFormat> {
    let lower = name.replace('\\', "/").to_ascii_lowercase();
    if !is_yaml_name(&lower) {
        return None;
    }
    let base = lower.rsplit('/').next().unwrap_or(&lower);
    let padded = format!("/{lower}");
    if padded.contains("/.github/workflows/") {
        Some(IacFormat::GithubActions)
    } else if base.starts_with(".gitlab-ci.") || base.ends_with(".gitlab-ci.yml") {
        Some(IacFormat::GitlabCi)
    } else if base.starts_with("azure-pipelines") {
        Some(IacFormat::AzurePipelines)
    } else if padded.contains("/.circleci/") && base.starts_with("config.") {
        Some(IacFormat::CircleCi)
    } else if base.starts_with("bitbucket-pipelines.") {
        Some(IacFormat::BitbucketPipelines)
    } else {
        None
    }
}

/// Cheap candidate check on raw text (used by [`crate::detect`]); the real
/// decision is [`classify`].
#[must_use]
pub fn sniff_text(name: &str, text: &str) -> Vec<IacFormat> {
    if !is_yaml_name(&name.to_ascii_lowercase()) {
        return Vec::new();
    }
    if let Some(f) = format_by_name(name) {
        return vec![f];
    }
    let mut out = Vec::new();
    if text.contains("jobs:") && (text.contains("runs-on") || text.contains("uses:")) {
        out.push(IacFormat::GithubActions);
    }
    if text.contains("script:") || text.contains("include:") {
        out.push(IacFormat::GitlabCi);
    }
    if text.contains("steps:") || text.contains("stages:") || text.contains("jobs:") {
        out.push(IacFormat::AzurePipelines);
    }
    if text.contains("version:") && (text.contains("jobs:") || text.contains("workflows:")) {
        out.push(IacFormat::CircleCi);
    }
    if text.contains("pipelines:") {
        out.push(IacFormat::BitbucketPipelines);
    }
    out
}

fn obj<'a>(v: &'a Value, key: &str) -> Option<&'a Map<String, Value>> {
    v.get(key).and_then(Value::as_object)
}

fn has_any_key(v: &Value, keys: &[&str]) -> bool {
    v.as_object()
        .is_some_and(|m| keys.iter().any(|k| m.contains_key(*k)))
}

fn any_descendant_key(v: &Value, keys: &[&str], depth: usize) -> bool {
    if depth > 12 {
        return false;
    }
    match v {
        Value::Object(m) => {
            keys.iter().any(|k| m.contains_key(*k))
                || m.values().any(|c| any_descendant_key(c, keys, depth + 1))
        }
        Value::Array(a) => a.iter().any(|c| any_descendant_key(c, keys, depth + 1)),
        _ => false,
    }
}

/// Decide which CI format (if any) a parsed document is. The file name wins
/// when it names a CI file; otherwise the structure decides, so a pipeline
/// stored under another name (or a fixture) is still found.
#[must_use]
pub fn classify(name: &str, doc: &Value) -> Option<IacFormat> {
    let m = doc.as_object()?;
    if let Some(f) = format_by_name(name) {
        return Some(f);
    }
    if let Some(p) = m.get("pipelines").and_then(Value::as_object)
        && [
            "default",
            "branches",
            "tags",
            "pull-requests",
            "custom",
            "bookmarks",
        ]
        .iter()
        .any(|k| p.contains_key(*k))
    {
        return Some(IacFormat::BitbucketPipelines);
    }
    let jobs_map = m.get("jobs").and_then(Value::as_object);
    if m.contains_key("version")
        && (m.contains_key("workflows")
            || m.contains_key("orbs")
            || jobs_map.is_some_and(|j| j.values().any(|v| v.get("steps").is_some())))
    {
        return Some(IacFormat::CircleCi);
    }
    if m.contains_key("on")
        && jobs_map.is_some_and(|j| {
            j.values()
                .any(|v| has_any_key(v, &["runs-on", "uses", "steps"]))
        })
    {
        return Some(IacFormat::GithubActions);
    }
    let list = |k: &str| m.get(k).and_then(Value::as_array);
    let azure_shape = list("steps").is_some()
        || list("jobs").is_some()
        || list("stages").is_some_and(|s| s.iter().any(Value::is_object));
    if azure_shape
        && any_descendant_key(
            doc,
            &[
                "task",
                "script",
                "bash",
                "powershell",
                "pwsh",
                "checkout",
                "job",
                "deployment",
                "stage",
                "template",
            ],
            0,
        )
    {
        return Some(IacFormat::AzurePipelines);
    }
    let gitlab_job = m
        .iter()
        .any(|(k, v)| !k.is_empty() && has_any_key(v, &["script", "trigger"]));
    if gitlab_job || (m.contains_key("stages") && m.contains_key("include")) {
        return Some(IacFormat::GitlabCi);
    }
    None
}

/// Lists collected from one document.
#[derive(Default)]
struct Out {
    scripts: Vec<Value>,
    images: Vec<Value>,
    variables: Vec<Value>,
    includes: Vec<Value>,
}

impl Out {
    fn script(&mut self, text: &str, p: &Path) {
        self.scripts.push(json!({ "text": text, "at": at(p) }));
    }

    fn image(&mut self, kind: &str, r: &str, p: &Path) {
        self.images
            .push(json!({ "kind": kind, "ref": r, "at": at(p) }));
    }

    fn variable(&mut self, name: &str, v: &Value, p: &Path) {
        let (text, kind) = match v {
            Value::String(s) => (s.clone(), "string"),
            Value::Number(n) => (n.to_string(), "number"),
            Value::Bool(b) => (b.to_string(), "bool"),
            _ => return,
        };
        self.variables
            .push(json!({ "name": name, "value": text, "kind": kind, "at": at(p) }));
    }

    /// `name: value` pairs of a map (each value a scalar).
    fn variable_map(&mut self, m: &Map<String, Value>, base: &Path) {
        for (k, v) in m {
            self.variable(k, v, &child(base, k.as_str()));
        }
    }

    /// A command that is a string, or a list of commands (possibly nested).
    fn commands(&mut self, v: &Value, p: &Path) {
        match v {
            Value::String(s) => self.script(s, p),
            Value::Array(a) => {
                for (i, c) in a.iter().enumerate() {
                    self.commands(c, &child(p, i));
                }
            }
            _ => {}
        }
    }

    /// `image: name` or `image: {name: name}`.
    fn image_field(&mut self, kind: &str, v: &Value, p: &Path) {
        match v {
            Value::String(s) => self.image(kind, s, p),
            Value::Object(m) => {
                if let Some(Value::String(s)) = m.get("name") {
                    self.image(kind, s, &child(p, "name"));
                }
            }
            _ => {}
        }
    }
}

/// Load a CI document: the file as written plus the normalized lists.
#[must_use]
pub fn load(format: IacFormat, doc: Value) -> Value {
    let mut out = Out::default();
    match format {
        IacFormat::GithubActions => github(&doc, &mut out),
        IacFormat::GitlabCi => gitlab(&doc, &mut out),
        IacFormat::AzurePipelines => azure(&doc, &mut out),
        IacFormat::CircleCi => circleci(&doc, &mut out),
        IacFormat::BitbucketPipelines => bitbucket(&doc, &mut out),
        _ => {}
    }
    let mut doc = doc;
    if let Value::Object(m) = &mut doc {
        m.insert("ci_scripts".into(), Value::Array(out.scripts));
        m.insert("ci_images".into(), Value::Array(out.images));
        m.insert("ci_variables".into(), Value::Array(out.variables));
        m.insert("ci_includes".into(), Value::Array(out.includes));
    }
    doc
}

/// True when `uses` (an action or reusable workflow reference) is pinned to
/// a full 40-character commit SHA after the last `@`.
#[must_use]
pub fn is_full_sha_ref(uses: &str) -> bool {
    uses.rsplit_once('@')
        .is_some_and(|(_, r)| r.len() == 40 && r.bytes().all(|b| b.is_ascii_hexdigit()))
}

fn github_uses(out: &mut Out, uses: &str, kind: &str, p: &Path) {
    if uses.starts_with("./") || uses.starts_with(".\\") {
        return;
    }
    if let Some(img) = uses.strip_prefix("docker://") {
        out.image("docker", img, p);
    } else {
        out.image(kind, uses, p);
    }
}

fn github(doc: &Value, out: &mut Out) {
    let root: Path = Vec::new();
    if let Some(env) = obj(doc, "env") {
        out.variable_map(env, &child(&root, "env"));
    }
    let Some(jobs) = obj(doc, "jobs") else { return };
    for (id, job) in jobs {
        let base = child(&child(&root, "jobs"), id.as_str());
        if let Some(Value::String(u)) = job.get("uses") {
            github_uses(out, u, "workflow", &child(&base, "uses"));
        }
        if let Some(c) = job.get("container") {
            out.image_field("container", c, &child(&base, "container"));
            // `container: {image: x}` uses `image`, not `name`.
            if let Some(Value::String(s)) = c.get("image") {
                out.image("container", s, &child(&child(&base, "container"), "image"));
            }
        }
        if let Some(services) = obj(job, "services") {
            for (name, svc) in services {
                let sp = child(&child(&base, "services"), name.as_str());
                match svc {
                    Value::String(s) => out.image("service", s, &sp),
                    Value::Object(m) => {
                        if let Some(Value::String(s)) = m.get("image") {
                            out.image("service", s, &child(&sp, "image"));
                        }
                    }
                    _ => {}
                }
            }
        }
        if let Some(env) = obj(job, "env") {
            out.variable_map(env, &child(&base, "env"));
        }
        let Some(steps) = job.get("steps").and_then(Value::as_array) else {
            continue;
        };
        for (i, step) in steps.iter().enumerate() {
            let sp = child(&child(&base, "steps"), i);
            let uses = step.get("uses").and_then(Value::as_str);
            if let Some(u) = uses {
                github_uses(out, u, "action", &child(&sp, "uses"));
            }
            if let Some(Value::String(run)) = step.get("run") {
                out.script(run, &child(&sp, "run"));
            }
            if uses.is_some_and(|u| u.starts_with("actions/github-script"))
                && let Some(Value::String(s)) = step.get("with").and_then(|w| w.get("script"))
            {
                out.script(s, &child(&child(&sp, "with"), "script"));
            }
            if let Some(env) = obj(step, "env") {
                out.variable_map(env, &child(&sp, "env"));
            }
        }
    }
}

const GITLAB_RESERVED: [&str; 8] = [
    "image",
    "services",
    "stages",
    "variables",
    "include",
    "workflow",
    "cache",
    "default",
];

fn gitlab_container(c: &Value, base: &Path, out: &mut Out) {
    if let Some(i) = c.get("image") {
        out.image_field("image", i, &child(base, "image"));
    }
    if let Some(Value::Array(s)) = c.get("services") {
        for (i, svc) in s.iter().enumerate() {
            let sp = child(&child(base, "services"), i);
            match svc {
                Value::String(r) => out.image("service", r, &sp),
                Value::Object(m) => {
                    for key in ["name", "image"] {
                        if let Some(Value::String(r)) = m.get(key) {
                            out.image("service", r, &child(&sp, key));
                            break;
                        }
                    }
                }
                _ => {}
            }
        }
    }
    for key in ["before_script", "script", "after_script"] {
        if let Some(v) = c.get(key) {
            out.commands(v, &child(base, key));
        }
    }
    if let Some(Value::Object(vars)) = c.get("variables") {
        let vp = child(base, "variables");
        for (k, v) in vars {
            let p = child(&vp, k.as_str());
            match v {
                Value::Object(m) => {
                    if let Some(val) = m.get("value") {
                        out.variable(k, val, &child(&p, "value"));
                    }
                }
                other => out.variable(k, other, &p),
            }
        }
    }
}

fn gitlab_include(item: &Value, p: &Path, out: &mut Out) {
    let mut push = |kind: &str, target: &str, r: Option<&str>| {
        out.includes.push(json!({
            "kind": kind, "target": target, "ref": r, "at": at(p)
        }));
    };
    match item {
        Value::String(s) => {
            let kind = if s.starts_with("http://") || s.starts_with("https://") {
                "remote"
            } else {
                "local"
            };
            push(kind, s, None);
        }
        Value::Object(m) => {
            let s = |k: &str| m.get(k).and_then(Value::as_str);
            if let Some(proj) = s("project") {
                push("project", proj, s("ref"));
            } else if let Some(u) = s("remote") {
                push("remote", u, None);
            } else if let Some(c) = s("component") {
                push("component", c, c.rsplit_once('@').map(|(_, v)| v));
            } else if let Some(t) = s("template") {
                push("template", t, None);
            } else if let Some(l) = s("local") {
                push("local", l, None);
            }
        }
        _ => {}
    }
}

fn gitlab(doc: &Value, out: &mut Out) {
    let Some(m) = doc.as_object() else { return };
    let root: Path = Vec::new();
    gitlab_container(doc, &root, out);
    if let Some(d) = m.get("default") {
        gitlab_container(d, &child(&root, "default"), out);
    }
    for (k, v) in m {
        if GITLAB_RESERVED.contains(&k.as_str()) || !v.is_object() {
            continue;
        }
        gitlab_container(v, &child(&root, k.as_str()), out);
    }
    match m.get("include") {
        Some(Value::Array(a)) => {
            for (i, item) in a.iter().enumerate() {
                gitlab_include(item, &child(&child(&root, "include"), i), out);
            }
        }
        Some(other) => gitlab_include(other, &child(&root, "include"), out),
        None => {}
    }
}

fn azure(doc: &Value, out: &mut Out) {
    let root: Path = Vec::new();
    if let Some(Value::Array(cs)) = doc.get("resources").and_then(|r| r.get("containers")) {
        for (i, c) in cs.iter().enumerate() {
            if let Some(Value::String(img)) = c.get("image") {
                let p = child(&child(&child(&root, "resources"), "containers"), i);
                out.image("container", img, &child(&p, "image"));
            }
        }
    }
    azure_walk(doc, &root, out, 0);
}

fn azure_walk(v: &Value, p: &Path, out: &mut Out, depth: usize) {
    if depth > 40 {
        return;
    }
    match v {
        Value::Object(m) => {
            for (k, val) in m {
                let kp = child(p, k.as_str());
                match (k.as_str(), val) {
                    (
                        "script" | "bash" | "powershell" | "pwsh" | "inlineScript",
                        Value::String(s),
                    ) => {
                        out.script(s, &kp);
                    }
                    ("variables", Value::Object(vars)) => out.variable_map(vars, &kp),
                    ("variables", Value::Array(items)) => {
                        for (i, item) in items.iter().enumerate() {
                            if let (Some(Value::String(n)), Some(val)) =
                                (item.get("name"), item.get("value"))
                            {
                                out.variable(n, val, &child(&child(&kp, i), "value"));
                            }
                        }
                    }
                    _ => azure_walk(val, &kp, out, depth + 1),
                }
            }
        }
        Value::Array(a) => {
            for (i, c) in a.iter().enumerate() {
                azure_walk(c, &child(p, i), out, depth + 1);
            }
        }
        _ => {}
    }
}

fn circleci_steps(steps: &Value, p: &Path, out: &mut Out) {
    let Some(a) = steps.as_array() else { return };
    for (i, step) in a.iter().enumerate() {
        let rp = child(&child(p, i), "run");
        match step.get("run") {
            Some(Value::String(s)) => out.script(s, &rp),
            Some(Value::Object(m)) => {
                if let Some(Value::String(s)) = m.get("command") {
                    out.script(s, &child(&rp, "command"));
                }
            }
            _ => {}
        }
    }
}

fn circleci(doc: &Value, out: &mut Out) {
    let root: Path = Vec::new();
    if let Some(orbs) = obj(doc, "orbs") {
        for (name, v) in orbs {
            if let Value::String(s) = v {
                out.image("orb", s, &child(&child(&root, "orbs"), name.as_str()));
            }
        }
    }
    for section in ["jobs", "executors", "commands"] {
        let Some(items) = obj(doc, section) else {
            continue;
        };
        for (name, item) in items {
            let base = child(&child(&root, section), name.as_str());
            if let Some(Value::Array(dockers)) = item.get("docker") {
                for (i, d) in dockers.iter().enumerate() {
                    let dp = child(&child(&base, "docker"), i);
                    if let Some(Value::String(img)) = d.get("image") {
                        out.image("container", img, &child(&dp, "image"));
                    }
                    if let Some(env) = obj(d, "environment") {
                        out.variable_map(env, &child(&dp, "environment"));
                    }
                }
            }
            if let Some(Value::String(img)) = item.get("machine").and_then(|m| m.get("image")) {
                out.image("machine", img, &child(&child(&base, "machine"), "image"));
            }
            if let Some(env) = obj(item, "environment") {
                out.variable_map(env, &child(&base, "environment"));
            }
            if let Some(steps) = item.get("steps") {
                circleci_steps(steps, &child(&base, "steps"), out);
            }
        }
    }
}

fn bitbucket(doc: &Value, out: &mut Out) {
    bitbucket_walk(doc, &Vec::new(), out, 0);
}

fn bitbucket_walk(v: &Value, p: &Path, out: &mut Out, depth: usize) {
    if depth > 40 {
        return;
    }
    match v {
        Value::Object(m) => {
            for (k, val) in m {
                let kp = child(p, k.as_str());
                match (k.as_str(), val) {
                    ("image", _) => out.image_field("image", val, &kp),
                    ("script" | "after-script", Value::Array(items)) => {
                        for (i, item) in items.iter().enumerate() {
                            let ip = child(&kp, i);
                            match item {
                                Value::String(s) => out.script(s, &ip),
                                Value::Object(pm) => {
                                    if let Some(Value::String(pipe)) = pm.get("pipe") {
                                        out.image("pipe", pipe, &child(&ip, "pipe"));
                                    }
                                }
                                _ => {}
                            }
                        }
                    }
                    ("variables", Value::Object(vars)) => out.variable_map(vars, &kp),
                    _ => bitbucket_walk(val, &kp, out, depth + 1),
                }
            }
        }
        Value::Array(a) => {
            for (i, c) in a.iter().enumerate() {
                bitbucket_walk(c, &child(p, i), out, depth + 1);
            }
        }
        _ => {}
    }
}
