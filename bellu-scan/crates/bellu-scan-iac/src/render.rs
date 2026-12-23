//! Helm charts and Kustomize overlays rendered into Kubernetes documents
//! (Req 24.2 to 24.4).
//!
//! Two paths per target:
//! - **External binary.** `helm template` or `kustomize build` runs only when
//!   the binary is found on an absolute `PATH` entry. It runs without a
//!   shell, in a cleared environment with a private `HOME`, no usable `PATH`,
//!   a dead proxy and no cluster, in its own process group that is killed
//!   after 30 s. Remote bases and chart dependencies are never fetched.
//! - **Built-in renderer.** Without the binary a Go template subset
//!   ([`crate::gotpl`]) renders charts and a small Kustomize subset builds
//!   overlays. Whatever it cannot evaluate becomes the unknown value and one
//!   `iac_render_limited` warning per template (Req 23.5).
//!
//! A failure, a timeout or a remote reference never stops the scan. It
//! becomes a warning that names the chart or overlay path and the error.
use std::collections::{BTreeSet, HashMap};
use std::ffi::OsString;
use std::io::Read;
use std::path::{Component, Path, PathBuf};
use std::process::{Command, Stdio};
use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::mpsc;
use std::time::{Duration, Instant};

use serde_json::{Map, Value, json};

use bellu_scan_walker::Exclusions;

use crate::discover::{Flow, TreeLimits, is_excluded, walk_tree};
use crate::gotpl::{self, Engine, PLACEHOLDER};
use crate::kubernetes::{is_kubernetes, with_pod_specs};
use crate::span::{Span, SpanIndex};
use crate::yaml::parse_yaml;
use crate::{IacDoc, IacFormat, is_unknown, unknown};

/// The built-in renderer could not evaluate part of the input.
pub const WARN_LIMITED: &str = "iac_render_limited";
/// Rendering failed or timed out.
pub const WARN_ERROR: &str = "iac_render_error";
/// Time allowed per chart or overlay (Req 24.4).
pub const RENDER_TIMEOUT: Duration = Duration::from_secs(30);

const MAX_TOOL_OUTPUT: usize = 32 * 1024 * 1024;
const MAX_DIRS: usize = 5_000;
const MAX_DEPTH: usize = 32;
const MAX_SUBCHART_DEPTH: usize = 4;
const MAX_FILE: u64 = 4 * 1024 * 1024;
const KUSTOMIZATION_NAMES: [&str; 3] = ["kustomization.yaml", "kustomization.yml", "Kustomization"];

/// A problem found while rendering. `file` is relative to the Target root.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct RenderWarning {
    pub code: &'static str,
    pub file: String,
    pub message: String,
}

#[derive(Debug, Default)]
pub struct RenderOutcome {
    pub docs: Vec<IacDoc>,
    pub warnings: Vec<RenderWarning>,
}

impl RenderOutcome {
    /// Re-attributes docs from index `docs` and warnings from index `warns`
    /// on that name a file or dir `excl` skips to `file` (Requirement 1.11,
    /// 1.12).
    fn reattribute_from(&mut self, docs: usize, warns: usize, excl: &Exclusions, file: &str) {
        let mut seen: HashMap<String, bool> = HashMap::new();
        let mut check = |f: &str| {
            *seen
                .entry(f.to_owned())
                .or_insert_with(|| is_excluded(excl, f))
        };
        for d in &mut self.docs[docs..] {
            let mut names: BTreeSet<&str> = d
                .spans
                .iter()
                .filter_map(|(_, s)| s.file.as_deref())
                .collect();
            names.insert(&d.file);
            if names.into_iter().any(&mut check) {
                d.reattribute(file);
            }
        }
        for w in &mut self.warnings[warns..] {
            if check(&w.file) {
                file.clone_into(&mut w.file);
            }
        }
    }
    fn warn(&mut self, code: &'static str, file: &str, message: impl Into<String>) {
        self.warnings.push(RenderWarning {
            code,
            file: file.to_owned(),
            message: message.into(),
        });
    }
}

/// True for a Helm template file (`templates/` with `{{` actions). Those are
/// not YAML until rendered, so the per-file loader must skip them.
#[must_use]
pub fn is_helm_template(name: &str, text: &str) -> bool {
    name.split(['/', '\\'])
        .rev()
        .skip(1)
        .any(|c| c == "templates")
        && text.contains("{{")
}

/// Renders charts and overlays below a Target root.
pub struct Renderer {
    search: Vec<PathBuf>,
    timeout: Duration,
}

impl Renderer {
    /// Binaries are looked up in the absolute entries of `PATH`.
    #[must_use]
    pub fn from_env() -> Self {
        let search = std::env::var_os("PATH")
            .map(|p| std::env::split_paths(&p).collect())
            .unwrap_or_default();
        Renderer::new(search, RENDER_TIMEOUT)
    }

    #[must_use]
    pub fn new(search: Vec<PathBuf>, timeout: Duration) -> Self {
        Renderer { search, timeout }
    }

    /// Discover and render every chart and overlay below `root`, skipping
    /// what `excl` skips. `excl` must be built for the same `root`.
    #[must_use]
    pub fn render(&self, root: &Path, excl: &Exclusions) -> RenderOutcome {
        let mut out = RenderOutcome::default();
        let Ok(root) = root.canonicalize() else {
            return out;
        };
        let (charts, kusts) = discover(&root, excl);
        for dir in charts {
            let (docs, warns) = (out.docs.len(), out.warnings.len());
            self.helm(&root, &dir, &mut out);
            // Templates of an excluded subchart count as the parent chart's.
            let chart = format!("{}/Chart.yaml", rel(&root, &dir));
            let chart = chart.trim_start_matches('/');
            out.reattribute_from(docs, warns, excl, chart);
        }
        for dir in overlay_roots(&kusts) {
            let (docs, warns) = (out.docs.len(), out.warnings.len());
            self.kustomize(&root, &dir, &mut out);
            // Resources from an excluded base count as the overlay's.
            let kfile = kustomization_file(&root, &dir);
            out.reattribute_from(docs, warns, excl, &kfile);
        }
        out
    }

    fn helm(&self, root: &Path, dir: &Path, out: &mut RenderOutcome) {
        let shown = rel(root, dir);
        if let Some(bin) = find_in_path("helm", &self.search) {
            match self.helm_external(root, dir, &bin) {
                Ok(docs) => out.docs.extend(docs),
                Err(e) => out.warn(
                    WARN_ERROR,
                    &shown,
                    format!("helm template failed for {shown}: {e}"),
                ),
            }
            return;
        }
        let deadline = Instant::now() + self.timeout;
        let mut st = ChartState {
            root,
            out,
            deadline,
        };
        render_chart(&mut st, dir, None, &Value::Object(Map::new()), 0);
    }

    fn helm_external(&self, root: &Path, dir: &Path, bin: &Path) -> Result<Vec<IacDoc>, String> {
        let args = [
            OsString::from("template"),
            OsString::from("release-name"),
            dir.as_os_str().to_owned(),
        ];
        let text = run_tool(bin, &args, dir, true, self.timeout).map_err(|e| e.to_string())?;
        let mut docs = Vec::new();
        let mut index = 0;
        for (source, chunk) in split_helm_output(&text) {
            let template = source
                .as_deref()
                .and_then(|s| s.split_once('/').map(|(_, r)| dir.join(r)))
                .filter(|p| p.starts_with(dir) && p.is_file())
                .unwrap_or_else(|| dir.join("Chart.yaml"));
            let file = rel(root, &template);
            let src_lines: Vec<String> = read_text(&template)
                .unwrap_or_default()
                .lines()
                .map(|l| l.trim().to_owned())
                .collect();
            let rendered: Vec<&str> = chunk.lines().collect();
            let map = line_matcher(&rendered, &src_lines);
            docs.extend(
                k8s_docs(&chunk, &file, &|l| map(l), &mut index)
                    .map_err(|e| format!("cannot parse output: {e}"))?,
            );
        }
        Ok(docs)
    }

    fn kustomize(&self, root: &Path, dir: &Path, out: &mut RenderOutcome) {
        let shown = rel(root, dir);
        let mut b = KBuild {
            root,
            warns: Vec::new(),
            remote: false,
            deadline: Instant::now() + self.timeout,
            nodes: 0,
        };
        let built = b.build(dir, 0, &mut Vec::new());
        let bin = find_in_path("kustomize", &self.search);
        if let (Some(bin), false) = (bin, b.remote) {
            // The built-in result only supplies source lines and files.
            let args = [
                OsString::from("build"),
                dir.as_os_str().to_owned(),
                OsString::from("--load-restrictor=LoadRestrictionsRootOnly"),
            ];
            // Warnings name the kustomization file, which the Walker scans; the dir itself is never a scanned file.
            let kfile = kustomization_file(root, dir);
            match run_tool(&bin, &args, dir, false, self.timeout).map_err(|e| e.to_string()) {
                Ok(text) => match kustomize_external_docs(root, dir, &text, &built) {
                    Ok(docs) => out.docs.extend(docs),
                    Err(e) => out.warn(
                        WARN_ERROR,
                        &kfile,
                        format!("kustomize build output for {shown}: {e}"),
                    ),
                },
                Err(e) => out.warn(
                    WARN_ERROR,
                    &kfile,
                    format!("kustomize build failed for {shown}: {e}"),
                ),
            }
            return;
        }
        out.warnings.append(&mut b.warns);
        for r in built {
            out.docs.push(IacDoc {
                format: IacFormat::Kubernetes,
                file: r.file,
                doc_index: r.index,
                value: with_pod_specs(r.value),
                spans: r.spans,
            });
        }
    }
}

fn kustomize_external_docs(
    root: &Path,
    dir: &Path,
    text: &str,
    built: &[Res],
) -> Result<Vec<IacDoc>, String> {
    let fallback = kustomization_file(root, dir);
    let mut docs = Vec::new();
    for (i, d) in parse_yaml(text)?.into_iter().enumerate() {
        let value = resolve_unknown(d.value);
        if !is_kubernetes(&value) {
            continue;
        }
        let key = ident(&value);
        let known = built.iter().find(|r| ident(&r.value) == key);
        let (file, spans) = known.map_or_else(
            || (fallback.clone(), SpanIndex::new()),
            |r| (r.file.clone(), r.spans.clone()),
        );
        docs.push(IacDoc {
            format: IacFormat::Kubernetes,
            file,
            doc_index: i,
            value: with_pod_specs(value),
            spans,
        });
    }
    Ok(docs)
}

fn ident(v: &Value) -> (String, String) {
    (
        v.get("kind")
            .and_then(Value::as_str)
            .unwrap_or("")
            .to_owned(),
        v.pointer("/metadata/name")
            .and_then(Value::as_str)
            .unwrap_or("")
            .to_owned(),
    )
}

// ---------------------------------------------------------------- tools

#[derive(Debug)]
enum RunError {
    Timeout(Duration),
    Spawn(String),
    Failed(String),
    TooLarge,
}

impl std::fmt::Display for RunError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        match self {
            RunError::Timeout(d) => write!(f, "timed out after {} s", d.as_secs()),
            RunError::Spawn(e) => write!(f, "cannot start: {e}"),
            RunError::Failed(e) => write!(f, "{e}"),
            RunError::TooLarge => write!(f, "output is larger than {MAX_TOOL_OUTPUT} bytes"),
        }
    }
}

/// First executable `name` in the absolute entries of `search`. Relative
/// entries (such as `.`) are ignored so a Target cannot supply the binary.
#[must_use]
pub fn find_in_path(name: &str, search: &[PathBuf]) -> Option<PathBuf> {
    search
        .iter()
        .filter(|d| d.is_absolute())
        .map(|d| d.join(name))
        .find(|p| is_executable(p))
}

#[cfg(unix)]
fn is_executable(p: &Path) -> bool {
    use std::os::unix::fs::PermissionsExt;
    std::fs::metadata(p).is_ok_and(|m| m.is_file() && m.permissions().mode() & 0o111 != 0)
}

#[cfg(not(unix))]
fn is_executable(p: &Path) -> bool {
    p.is_file()
}

/// Runs an external tool without helm settings (used for `bicep build`).
pub(crate) fn run_external(
    bin: &Path,
    args: &[OsString],
    cwd: &Path,
    timeout: Duration,
) -> Result<String, String> {
    run_tool(bin, args, cwd, false, timeout).map_err(|e| e.to_string())
}

static SCRATCH: AtomicU64 = AtomicU64::new(0);

fn read_capped(mut r: impl Read, cap: usize) -> (Vec<u8>, bool) {
    let mut buf = Vec::new();
    let mut chunk = [0u8; 16 * 1024];
    let mut over = false;
    while let Ok(n) = r.read(&mut chunk) {
        if n == 0 {
            break;
        }
        if buf.len() + n > cap {
            over = true;
            continue;
        }
        buf.extend_from_slice(&chunk[..n]);
    }
    (buf, over)
}

#[cfg(unix)]
fn kill_group(child: &mut std::process::Child) {
    let pid = child.id();
    for kill in ["/bin/kill", "/usr/bin/kill"] {
        if Path::new(kill).is_file() {
            let _ = Command::new(kill)
                .args(["-KILL", "--"])
                .arg(format!("-{pid}"))
                .stdin(Stdio::null())
                .stdout(Stdio::null())
                .stderr(Stdio::null())
                .status();
            break;
        }
    }
    let _ = child.kill();
}

#[cfg(not(unix))]
fn kill_group(child: &mut std::process::Child) {
    let _ = child.kill();
}

/// Run `bin` without a shell in a cleared environment, in its own process
/// group, and kill the group when `timeout` passes. Returns stdout.
fn run_tool(
    bin: &Path,
    args: &[OsString],
    cwd: &Path,
    helm: bool,
    timeout: Duration,
) -> Result<String, RunError> {
    let n = SCRATCH.fetch_add(1, Ordering::Relaxed);
    let home = std::env::temp_dir().join(format!("bellu-render-{}-{n}", std::process::id()));
    let empty_bin = home.join("bin");
    std::fs::create_dir_all(&empty_bin).map_err(|e| RunError::Spawn(e.to_string()))?;
    let result = run_in(bin, args, cwd, &home, helm, timeout);
    let _ = std::fs::remove_dir_all(&home);
    result
}

fn run_in(
    bin: &Path,
    args: &[OsString],
    cwd: &Path,
    home: &Path,
    helm: bool,
    timeout: Duration,
) -> Result<String, RunError> {
    let mut cmd = Command::new(bin);
    cmd.args(args)
        .current_dir(cwd)
        .env_clear()
        .env("HOME", home)
        .env("PATH", home.join("bin"))
        .env("LC_ALL", "C")
        .env("TMPDIR", home)
        .env("XDG_CACHE_HOME", home.join("cache"))
        .env("XDG_CONFIG_HOME", home.join("config"))
        .env("XDG_DATA_HOME", home.join("data"))
        // A dead proxy and no cluster: nothing can be fetched by accident.
        .env("HTTP_PROXY", "http://127.0.0.1:9")
        .env("HTTPS_PROXY", "http://127.0.0.1:9")
        .env("NO_PROXY", "")
        .env("KUBECONFIG", home.join("none"))
        // .NET tools (Bicep) must not look for ICU libraries or phone home.
        .env("DOTNET_SYSTEM_GLOBALIZATION_INVARIANT", "1")
        .env("DOTNET_CLI_TELEMETRY_OPTOUT", "1")
        .stdin(Stdio::null())
        .stdout(Stdio::piped())
        .stderr(Stdio::piped());
    if helm {
        cmd.env("HELM_CACHE_HOME", home.join("helm-cache"))
            .env("HELM_CONFIG_HOME", home.join("helm-config"))
            .env("HELM_DATA_HOME", home.join("helm-data"))
            .env("HELM_PLUGINS", home.join("helm-plugins"))
            .env("HELM_NO_PLUGINS", "1");
    }
    #[cfg(unix)]
    {
        use std::os::unix::process::CommandExt;
        cmd.process_group(0);
    }
    let mut child = cmd.spawn().map_err(|e| RunError::Spawn(e.to_string()))?;
    let stdout = child.stdout.take();
    let stderr = child.stderr.take();
    let (tx, rx) = mpsc::channel();
    let tx2 = tx.clone();
    std::thread::spawn(move || {
        let _ = tx.send((
            true,
            stdout
                .map(|s| read_capped(s, MAX_TOOL_OUTPUT))
                .unwrap_or_default(),
        ));
    });
    std::thread::spawn(move || {
        let _ = tx2.send((
            false,
            stderr
                .map(|s| read_capped(s, 64 * 1024))
                .unwrap_or_default(),
        ));
    });
    let deadline = Instant::now() + timeout;
    let status = loop {
        match child.try_wait() {
            Ok(Some(s)) => break s,
            Ok(None) if Instant::now() >= deadline => {
                kill_group(&mut child);
                let _ = child.wait();
                return Err(RunError::Timeout(timeout));
            }
            Ok(None) => std::thread::sleep(Duration::from_millis(10)),
            Err(e) => {
                kill_group(&mut child);
                return Err(RunError::Failed(e.to_string()));
            }
        }
    };
    let (mut out, mut err) = ((Vec::new(), false), (Vec::new(), false));
    for _ in 0..2 {
        match rx.recv_timeout(Duration::from_secs(5)) {
            Ok((true, o)) => out = o,
            Ok((false, e)) => err = e,
            Err(_) => break,
        }
    }
    if !status.success() {
        let msg = String::from_utf8_lossy(&err.0).trim().to_owned();
        let msg: String = msg.chars().take(500).collect();
        return Err(RunError::Failed(if msg.is_empty() {
            format!("exit status {status}")
        } else {
            msg
        }));
    }
    if out.1 {
        return Err(RunError::TooLarge);
    }
    Ok(String::from_utf8_lossy(&out.0).into_owned())
}

/// Split `helm template` output on `---`, keeping each `# Source:` value.
fn split_helm_output(text: &str) -> Vec<(Option<String>, String)> {
    let mut out: Vec<(Option<String>, String)> = Vec::new();
    let mut cur = String::new();
    let mut source = None;
    for line in text.lines() {
        if line.trim_end() == "---" {
            if !cur.trim().is_empty() {
                out.push((source.take(), std::mem::take(&mut cur)));
            }
            cur.clear();
            source = None;
        } else {
            if let Some(s) = line.strip_prefix("# Source:") {
                source = Some(s.trim().to_owned());
            }
            cur.push_str(line);
            cur.push('\n');
        }
    }
    if !cur.trim().is_empty() {
        out.push((source, cur));
    }
    out
}

/// Map a rendered line to a template line by matching the `key:` text of
/// the rendered line, scanning forward. Used for output of an external tool,
/// where the true line mapping is not available.
fn line_matcher<'a>(rendered: &'a [&'a str], source: &'a [String]) -> impl Fn(usize) -> usize + 'a {
    let mut map = Vec::with_capacity(rendered.len());
    let mut at = 0usize;
    let mut last = 1usize;
    for r in rendered {
        let t = r.trim().trim_start_matches("- ");
        let key = t.split_once(':').map_or(t, |(k, _)| k);
        if !key.is_empty() && !key.starts_with('#') {
            let probe = format!("{key}:");
            if let Some(off) = source[at.min(source.len())..]
                .iter()
                .position(|s| s.trim_start_matches("- ").starts_with(&probe))
            {
                at += off + 1;
                last = at;
            }
        }
        map.push(last);
    }
    move |l: usize| map.get(l.saturating_sub(1)).copied().unwrap_or(1)
}

// ------------------------------------------------------------ discovery

/// Chart directories and kustomization directories below `root`, found
/// through [`walk_tree`] so excluded dirs and files are never reported. A
/// chart dir is not descended. At most [`MAX_DIRS`] dirs are found.
pub(crate) fn discover(root: &Path, excl: &Exclusions) -> (Vec<PathBuf>, Vec<PathBuf>) {
    let (mut charts, mut kusts) = (BTreeSet::new(), BTreeSet::new());
    let limits = TreeLimits {
        max_depth: MAX_DEPTH,
        max_dirs: usize::MAX,
        max_files: usize::MAX,
    };
    walk_tree(root, excl, limits, &mut |dir, files| {
        let has = |n: &str| files.iter().any(|f| f.file_name().is_some_and(|f| f == n));
        let flow = if has("Chart.yaml") {
            charts.insert(dir.to_path_buf());
            Flow::Prune
        } else {
            if KUSTOMIZATION_NAMES.iter().any(|n| has(n)) {
                kusts.insert(dir.to_path_buf());
            }
            Flow::Descend
        };
        if charts.len() + kusts.len() >= MAX_DIRS {
            Flow::Stop
        } else {
            flow
        }
    });
    (charts.into_iter().collect(), kusts.into_iter().collect())
}

/// Overlays that no other kustomization lists as a resource.
fn overlay_roots(kusts: &[PathBuf]) -> Vec<PathBuf> {
    let mut referenced = BTreeSet::new();
    for k in kusts {
        let Some(doc) = read_kustomization(k).map(|(_, v, _)| v) else {
            continue;
        };
        for key in ["resources", "bases"] {
            for e in doc.get(key).and_then(Value::as_array).into_iter().flatten() {
                if let Some(p) = e.as_str().and_then(|s| k.join(s).canonicalize().ok())
                    && p.is_dir()
                {
                    referenced.insert(p);
                }
            }
        }
    }
    kusts
        .iter()
        .filter(|k| !referenced.contains(*k))
        .cloned()
        .collect()
}

/// The kustomization file of `dir` relative to `root`, else `dir` itself.
fn kustomization_file(root: &Path, dir: &Path) -> String {
    KUSTOMIZATION_NAMES
        .iter()
        .map(|n| dir.join(n))
        .find(|p| p.is_file())
        .map_or_else(|| rel(root, dir), |p| rel(root, &p))
}
fn read_kustomization(dir: &Path) -> Option<(PathBuf, Value, SpanIndex)> {
    let path = KUSTOMIZATION_NAMES
        .iter()
        .map(|n| dir.join(n))
        .find(|p| p.is_file())?;
    let text = read_text(&path)?;
    let d = parse_yaml(&text).ok()?.into_iter().next()?;
    d.value.is_object().then_some((path, d.value, d.spans))
}

// ---------------------------------------------------------------- shared

fn rel(root: &Path, p: &Path) -> String {
    let r = p.strip_prefix(root).unwrap_or(p);
    let parts: Vec<String> = r
        .components()
        .filter_map(|c| match c {
            Component::Normal(s) => Some(s.to_string_lossy().into_owned()),
            _ => None,
        })
        .collect();
    parts.join("/")
}

/// UTF-8 text of a regular file (not a symlink) up to [`MAX_FILE`] bytes.
fn read_text(p: &Path) -> Option<String> {
    let m = std::fs::symlink_metadata(p).ok()?;
    if !m.is_file() || m.len() > MAX_FILE {
        return None;
    }
    String::from_utf8(std::fs::read(p).ok()?).ok()
}

/// Strings that hold the placeholder become unknown; map keys that hold it
/// are dropped.
fn resolve_unknown(v: Value) -> Value {
    match v {
        Value::String(s) if s.contains(PLACEHOLDER) => unknown(),
        Value::Array(a) => Value::Array(a.into_iter().map(resolve_unknown).collect()),
        Value::Object(m) if is_unknown(&Value::Object(m.clone())) => Value::Object(m),
        Value::Object(m) => Value::Object(
            m.into_iter()
                .filter(|(k, _)| !k.contains(PLACEHOLDER))
                .map(|(k, v)| (k, resolve_unknown(v)))
                .collect(),
        ),
        other => other,
    }
}

fn remap(spans: &SpanIndex, file: &str, map: &dyn Fn(usize) -> usize) -> SpanIndex {
    let mut out = SpanIndex::new();
    for (p, s) in spans.iter() {
        let start = map(s.start);
        out.insert(
            p.clone(),
            Span {
                file: Some(file.to_owned()),
                start,
                end: map(s.end).max(start),
            },
        );
    }
    out
}

/// Kubernetes documents of rendered `text`; `map` turns rendered lines into
/// lines of `file`.
fn k8s_docs(
    text: &str,
    file: &str,
    map: &dyn Fn(usize) -> usize,
    index: &mut usize,
) -> Result<Vec<IacDoc>, String> {
    let mut docs = Vec::new();
    for d in parse_yaml(text)? {
        let i = *index;
        *index += 1;
        let value = resolve_unknown(d.value);
        if is_kubernetes(&value) {
            docs.push(IacDoc {
                format: IacFormat::Kubernetes,
                file: file.to_owned(),
                doc_index: i,
                value: with_pod_specs(value),
                spans: remap(&d.spans, file, map),
            });
        }
    }
    Ok(docs)
}

fn merge_values(base: &mut Value, over: &Value) {
    match (base, over) {
        (Value::Object(b), Value::Object(o)) => {
            for (k, v) in o {
                match b.get_mut(k) {
                    Some(slot) if slot.is_object() && v.is_object() => merge_values(slot, v),
                    _ => {
                        b.insert(k.clone(), v.clone());
                    }
                }
            }
        }
        (b, o) => *b = o.clone(),
    }
}

fn yaml_object(path: &Path) -> Option<Value> {
    let d = parse_yaml(&read_text(path)?).ok()?.into_iter().next()?;
    d.value.is_object().then_some(d.value)
}

// ------------------------------------------------------- built-in Helm

struct ChartState<'a> {
    root: &'a Path,
    out: &'a mut RenderOutcome,
    deadline: Instant,
}

fn capitalize(k: &str) -> String {
    if k == "apiVersion" {
        return "APIVersion".into();
    }
    let mut c = k.chars();
    c.next()
        .map_or_else(String::new, |f| f.to_uppercase().chain(c).collect())
}

fn template_files(dir: &Path, depth: usize, out: &mut Vec<PathBuf>) {
    if depth > 8 {
        return;
    }
    let Ok(rd) = std::fs::read_dir(dir) else {
        return;
    };
    let mut entries: Vec<_> = rd.filter_map(Result::ok).collect();
    entries.sort_by_key(std::fs::DirEntry::file_name);
    for e in entries {
        let Ok(t) = e.file_type() else { continue };
        if t.is_dir() {
            template_files(&e.path(), depth + 1, out);
        } else if t.is_file() {
            out.push(e.path());
        }
    }
}

fn render_chart(
    st: &mut ChartState<'_>,
    dir: &Path,
    parent_values: Option<&Value>,
    parent_global: &Value,
    depth: usize,
) {
    let shown = rel(st.root, dir);
    let Some(chart) = yaml_object(&dir.join("Chart.yaml")) else {
        st.out.warn(
            WARN_ERROR,
            &format!("{shown}/Chart.yaml"),
            format!("cannot read Chart.yaml of {shown}"),
        );
        return;
    };
    let name = chart
        .get("name")
        .and_then(Value::as_str)
        .unwrap_or("chart")
        .to_owned();
    let mut values =
        yaml_object(&dir.join("values.yaml")).unwrap_or_else(|| Value::Object(Map::new()));
    if let Some(p) = parent_values {
        merge_values(&mut values, p);
    }
    let mut global = Value::Object(Map::new());
    merge_values(&mut global, parent_global);
    if let Some(g) = values.get("global") {
        merge_values(&mut global, g);
    }
    if let Value::Object(m) = &mut values
        && global.as_object().is_some_and(|g| !g.is_empty())
    {
        m.insert("global".into(), global.clone());
    }
    let chart_obj: Map<String, Value> = chart.as_object().map_or_else(Map::new, |m| {
        m.iter().map(|(k, v)| (capitalize(k), v.clone())).collect()
    });
    // Templates: every file is parsed for `define`; only `*.yaml`/`*.yml`
    // files that do not start with `_` produce manifests.
    let mut files = Vec::new();
    template_files(&dir.join("templates"), 0, &mut files);
    let mut parsed: Vec<(PathBuf, gotpl::Template)> = Vec::new();
    for f in files {
        let base = f
            .file_name()
            .map(|n| n.to_string_lossy().into_owned())
            .unwrap_or_default();
        if base == "NOTES.txt" {
            continue;
        }
        let Some(text) = read_text(&f) else { continue };
        match gotpl::parse(&text) {
            Ok(t) => parsed.push((f, t)),
            Err(e) => st.out.warn(
                WARN_LIMITED,
                &rel(st.root, &f),
                format!("built-in Helm renderer cannot parse this template: {}", e.0),
            ),
        }
    }
    let templates: Vec<gotpl::Template> = parsed.iter().map(|(_, t)| t.clone()).collect();
    let mut engine = Engine::new(&templates, st.deadline);
    for (path, tpl) in &parsed {
        let base = path
            .file_name()
            .map(|n| n.to_string_lossy().into_owned())
            .unwrap_or_default();
        let lower = base.to_ascii_lowercase();
        if base.starts_with('_') || !(lower.ends_with(".yaml") || lower.ends_with(".yml")) {
            continue;
        }
        let file = rel(st.root, path);
        let tname = format!("{name}/{}", rel(dir, path));
        let data = json!({
            "Values": values,
            "Release": {"Name": "release-name", "Namespace": "default", "Service": "Helm",
                        "IsInstall": true, "IsUpgrade": false, "Revision": 1},
            "Chart": Value::Object(chart_obj.clone()),
            "Capabilities": {"KubeVersion": {"Version": "v1.30.0", "GitVersion": "v1.30.0",
                             "Major": "1", "Minor": "30"}, "APIVersions": unknown(),
                             "HelmVersion": unknown()},
            "Template": {"Name": tname, "BasePath": format!("{name}/templates")},
            "Files": unknown(),
            "Subcharts": unknown(),
        });
        let rendered = match engine.render(tpl, &data) {
            Ok(r) => r,
            Err(e) => {
                st.out.warn(
                    WARN_ERROR,
                    &file,
                    format!("rendering {file} failed: {}", e.0),
                );
                continue;
            }
        };
        if !rendered.limited.is_empty() {
            let why: Vec<&str> = rendered
                .limited
                .iter()
                .take(5)
                .map(String::as_str)
                .collect();
            let more = rendered.limited.len().saturating_sub(5);
            let tail = if more > 0 {
                format!(" (and {more} more)")
            } else {
                String::new()
            };
            st.out.warn(
                WARN_LIMITED,
                &file,
                format!(
                    "built-in Helm renderer could not evaluate: {}{tail}; those values are unknown",
                    why.join("; ")
                ),
            );
        }
        // A line that holds only the placeholder is a structural gap: blank it.
        let text: String = rendered
            .text
            .split('\n')
            .map(|l| if l.trim() == PLACEHOLDER { "" } else { l })
            .collect::<Vec<_>>()
            .join("\n");
        if text.trim().is_empty() {
            continue;
        }
        let lines = rendered.lines;
        let map = move |l: usize| lines.get(l.saturating_sub(1)).copied().unwrap_or(1);
        let mut index = 0;
        match k8s_docs(&text, &file, &map, &mut index) {
            Ok(docs) => st.out.docs.extend(docs),
            Err(e) => {
                let code = if rendered.limited.is_empty() {
                    WARN_ERROR
                } else {
                    WARN_LIMITED
                };
                st.out.warn(
                    code,
                    &file,
                    format!("rendered {file} is not valid YAML: {e}"),
                );
            }
        }
    }
    subcharts(st, dir, &chart, &values, &global, depth);
}

fn dependency_enabled(dep: &Value, parent_values: &Value) -> bool {
    let Some(cond) = dep.get("condition").and_then(Value::as_str) else {
        return true;
    };
    for path in cond.split(',') {
        let mut cur = Some(parent_values);
        for seg in path.trim().split('.') {
            cur = cur.and_then(|c| c.get(seg));
        }
        if let Some(b) = cur.and_then(Value::as_bool) {
            return b;
        }
    }
    true
}

fn subcharts(
    st: &mut ChartState<'_>,
    dir: &Path,
    chart: &Value,
    values: &Value,
    global: &Value,
    depth: usize,
) {
    let shown = rel(st.root, dir);
    let charts_dir = dir.join("charts");
    let mut done = BTreeSet::new();
    for dep in chart
        .get("dependencies")
        .and_then(Value::as_array)
        .into_iter()
        .flatten()
    {
        let Some(name) = dep.get("name").and_then(Value::as_str) else {
            continue;
        };
        let alias = dep.get("alias").and_then(Value::as_str).unwrap_or(name);
        if !dependency_enabled(dep, values) {
            done.insert(name.to_owned());
            continue;
        }
        let local = charts_dir.join(name);
        if local.join("Chart.yaml").is_file() && local.is_dir() {
            done.insert(name.to_owned());
            if depth >= MAX_SUBCHART_DEPTH {
                st.out.warn(
                    WARN_LIMITED,
                    &shown,
                    format!("subchart {name} nests deeper than {MAX_SUBCHART_DEPTH}; not rendered"),
                );
                continue;
            }
            let own = values.get(alias).cloned().unwrap_or(Value::Null);
            render_chart(
                st,
                &local,
                own.is_object().then_some(&own),
                global,
                depth + 1,
            );
        } else {
            st.out.warn(
                WARN_LIMITED,
                &format!("{shown}/Chart.yaml"),
                format!("dependency {name} is not vendored in charts/ and remote charts are never fetched; its manifests are not scanned"),
            );
        }
    }
    // Vendored charts that Chart.yaml does not list still render, as in Helm.
    let Ok(rd) = std::fs::read_dir(&charts_dir) else {
        return;
    };
    let mut entries: Vec<_> = rd.filter_map(Result::ok).collect();
    entries.sort_by_key(std::fs::DirEntry::file_name);
    for e in entries {
        let n = e.file_name().to_string_lossy().into_owned();
        let Ok(t) = e.file_type() else { continue };
        if t.is_dir()
            && !done.contains(&n)
            && e.path().join("Chart.yaml").is_file()
            && depth < MAX_SUBCHART_DEPTH
        {
            let own = values.get(&n).cloned().unwrap_or(Value::Null);
            render_chart(
                st,
                &e.path(),
                own.is_object().then_some(&own),
                global,
                depth + 1,
            );
        } else if t.is_file() && (n.ends_with(".tgz") || n.ends_with(".tar.gz")) {
            st.out.warn(
                WARN_LIMITED,
                &rel(st.root, &e.path()),
                format!("chart archive {n} is not unpacked; its manifests are not scanned"),
            );
        }
    }
}

// ------------------------------------------------- built-in Kustomize

struct Res {
    value: Value,
    spans: SpanIndex,
    file: String,
    index: usize,
    orig_name: String,
}

struct KBuild<'a> {
    root: &'a Path,
    warns: Vec<RenderWarning>,
    remote: bool,
    deadline: Instant,
    nodes: usize,
}

fn is_remote(entry: &str) -> bool {
    entry.contains("://")
        || entry.starts_with("git@")
        || entry.starts_with("git::")
        || entry.contains("?ref=")
        || entry.contains("?version=")
        || entry.starts_with("github.com/")
        || entry.starts_with("gitlab.com/")
}

const CLUSTER_SCOPED: [&str; 8] = [
    "Namespace",
    "ClusterRole",
    "ClusterRoleBinding",
    "CustomResourceDefinition",
    "PersistentVolume",
    "StorageClass",
    "PriorityClass",
    "ValidatingWebhookConfiguration",
];

impl KBuild<'_> {
    fn warn(&mut self, code: &'static str, file: &str, message: impl Into<String>) {
        self.warns.push(RenderWarning {
            code,
            file: file.to_owned(),
            message: message.into(),
        });
    }

    fn build(&mut self, dir: &Path, depth: usize, stack: &mut Vec<PathBuf>) -> Vec<Res> {
        let shown = rel(self.root, dir);
        if depth > 16 || stack.contains(&dir.to_path_buf()) || Instant::now() > self.deadline {
            self.warn(
                WARN_ERROR,
                &shown,
                format!("kustomization {shown} is nested too deeply, cyclic or timed out"),
            );
            return Vec::new();
        }
        let Some((kpath, k, _)) = read_kustomization(dir) else {
            self.warn(
                WARN_ERROR,
                &shown,
                format!("no readable kustomization file in {shown}"),
            );
            return Vec::new();
        };
        let kfile = rel(self.root, &kpath);
        stack.push(dir.to_path_buf());
        let mut res: Vec<Res> = Vec::new();
        let entries = ["resources", "bases"]
            .iter()
            .flat_map(|key| k.get(key).and_then(Value::as_array).into_iter().flatten())
            .filter_map(Value::as_str);
        for entry in entries {
            if is_remote(entry) {
                self.remote = true;
                self.warn(
                    WARN_LIMITED,
                    &kfile,
                    format!(
                        "remote resource {entry} is never fetched; its manifests are not scanned"
                    ),
                );
                continue;
            }
            let Some(path) = dir
                .join(entry)
                .canonicalize()
                .ok()
                .filter(|p| p.starts_with(self.root))
            else {
                self.warn(
                    WARN_ERROR,
                    &kfile,
                    format!("resource {entry} was not found inside the scan target"),
                );
                continue;
            };
            if path.is_dir() {
                res.extend(self.build(&path, depth + 1, stack));
            } else {
                self.load_file(&path, &mut res);
            }
        }
        stack.pop();
        for key in [
            "components",
            "generators",
            "transformers",
            "configMapGenerator",
            "secretGenerator",
            "helmCharts",
            "replacements",
            "crds",
        ] {
            if k.get(key)
                .is_some_and(|v| v.as_array().is_none_or(|a| !a.is_empty()))
            {
                self.warn(
                    WARN_LIMITED,
                    &kfile,
                    format!("`{key}` is not supported by the built-in renderer and is ignored"),
                );
            }
        }
        self.transform(&mut res, &k, dir, &kfile);
        res
    }

    fn load_file(&mut self, path: &Path, res: &mut Vec<Res>) {
        let file = rel(self.root, path);
        let Some(text) = read_text(path) else {
            self.warn(WARN_ERROR, &file, format!("cannot read {file}"));
            return;
        };
        match parse_yaml(&text) {
            Ok(docs) => {
                for (i, d) in docs.into_iter().enumerate() {
                    self.nodes += 1;
                    if is_kubernetes(&d.value) {
                        let spans = remap(&d.spans, &file, &|l| l);
                        let orig_name = ident(&d.value).1;
                        res.push(Res {
                            value: d.value,
                            spans,
                            file: file.clone(),
                            index: i,
                            orig_name,
                        });
                    }
                }
            }
            Err(e) => self.warn(WARN_ERROR, &file, format!("cannot parse {file}: {e}")),
        }
    }

    fn transform(&mut self, res: &mut [Res], k: &Value, dir: &Path, kfile: &str) {
        let list = |key: &str| {
            k.get(key)
                .and_then(Value::as_array)
                .cloned()
                .unwrap_or_default()
        };
        for item in list("patchesStrategicMerge") {
            self.patch(res, dir, kfile, &item, &Value::Null);
        }
        for item in list("patches") {
            let target = item.get("target").cloned().unwrap_or(Value::Null);
            let src = item
                .get("path")
                .or_else(|| item.get("patch"))
                .cloned()
                .unwrap_or(Value::Null);
            self.patch(res, dir, kfile, &src, &target);
        }
        for item in list("patchesJson6902") {
            let target = item.get("target").cloned().unwrap_or(Value::Null);
            let src = item
                .get("path")
                .or_else(|| item.get("patch"))
                .cloned()
                .unwrap_or(Value::Null);
            self.patch(res, dir, kfile, &src, &target);
        }
        for img in list("images") {
            for r in res.iter_mut() {
                set_images(&mut r.value, &img);
            }
        }
        for rep in list("replicas") {
            let (Some(n), Some(c)) = (rep.get("name").and_then(Value::as_str), rep.get("count"))
            else {
                continue;
            };
            for r in res.iter_mut().filter(|r| r.orig_name == n) {
                if r.value.pointer("/spec/replicas").is_some() || r.value.get("spec").is_some() {
                    set_path(&mut r.value, &["spec", "replicas"], c.clone());
                }
            }
        }
        let prefix = k.get("namePrefix").and_then(Value::as_str).unwrap_or("");
        let suffix = k.get("nameSuffix").and_then(Value::as_str).unwrap_or("");
        let ns = k.get("namespace").and_then(Value::as_str);
        let labels = k.get("commonLabels").cloned();
        let annotations = k.get("commonAnnotations").cloned();
        let extra_labels = list("labels");
        for r in res.iter_mut() {
            let kind = r
                .value
                .get("kind")
                .and_then(Value::as_str)
                .unwrap_or("")
                .to_owned();
            if (!prefix.is_empty() || !suffix.is_empty())
                && !matches!(kind.as_str(), "Namespace" | "CustomResourceDefinition")
                && let Some(Value::String(n)) = r.value.pointer_mut("/metadata/name")
            {
                *n = format!("{prefix}{n}{suffix}");
            }
            if let Some(ns) = ns
                && !CLUSTER_SCOPED.contains(&kind.as_str())
            {
                set_path(
                    &mut r.value,
                    &["metadata", "namespace"],
                    Value::String(ns.to_owned()),
                );
            }
            if let Some(Value::Object(l)) = &labels {
                add_map(&mut r.value, &["metadata", "labels"], l);
                if has_template(&kind) {
                    add_map(&mut r.value, &["spec", "template", "metadata", "labels"], l);
                    if r.value.pointer("/spec/selector/matchLabels").is_some() {
                        add_map(&mut r.value, &["spec", "selector", "matchLabels"], l);
                    }
                }
            }
            for entry in &extra_labels {
                if let Some(Value::Object(p)) = entry.get("pairs") {
                    add_map(&mut r.value, &["metadata", "labels"], p);
                    if entry.get("includeTemplates").and_then(Value::as_bool) == Some(true)
                        && has_template(&kind)
                    {
                        add_map(&mut r.value, &["spec", "template", "metadata", "labels"], p);
                    }
                }
            }
            if let Some(Value::Object(a)) = &annotations {
                add_map(&mut r.value, &["metadata", "annotations"], a);
            }
        }
    }

    fn patch(&mut self, res: &mut [Res], dir: &Path, kfile: &str, src: &Value, target: &Value) {
        let (text, from) = match src {
            Value::String(s)
                if !s.contains('\n')
                    && !s.trim_start().starts_with(['{', '[', '-'])
                    && !s.contains(": ") =>
            {
                let Some(p) = dir
                    .join(s)
                    .canonicalize()
                    .ok()
                    .filter(|p| p.starts_with(self.root))
                else {
                    self.warn(
                        WARN_ERROR,
                        kfile,
                        format!("patch file {s} was not found inside the scan target"),
                    );
                    return;
                };
                (read_text(&p), rel(self.root, &p))
            }
            Value::String(s) => (Some(s.clone()), kfile.to_owned()),
            _ => return,
        };
        let Some(doc) = text
            .and_then(|t| parse_yaml(&t).ok())
            .and_then(|d| d.into_iter().next())
        else {
            self.warn(WARN_ERROR, kfile, format!("patch in {from} cannot be read"));
            return;
        };
        let t_kind = target
            .get("kind")
            .and_then(Value::as_str)
            .map(str::to_owned);
        let t_name = target
            .get("name")
            .and_then(Value::as_str)
            .map(str::to_owned);
        let t_ns = target
            .get("namespace")
            .and_then(Value::as_str)
            .map(str::to_owned);
        if target.get("labelSelector").is_some() || target.get("annotationSelector").is_some() {
            self.warn(
                WARN_LIMITED,
                kfile,
                "patch selectors by label or annotation are not supported; patch skipped",
            );
            return;
        }
        if t_name
            .as_deref()
            .is_some_and(|n| n.contains(['*', '[', '(', '|', '\\', '+', '?', '^', '$']))
        {
            self.warn(
                WARN_LIMITED,
                kfile,
                "patch target names that are regular expressions are not supported; patch skipped",
            );
            return;
        }
        let ops = doc.value.as_array().cloned();
        let (kind, name) = match (&ops, &t_kind, &t_name) {
            (None, k, n) => (
                k.clone().or_else(|| {
                    doc.value
                        .get("kind")
                        .and_then(Value::as_str)
                        .map(str::to_owned)
                }),
                n.clone().or_else(|| {
                    doc.value
                        .pointer("/metadata/name")
                        .and_then(Value::as_str)
                        .map(str::to_owned)
                }),
            ),
            (Some(_), k, n) => (k.clone(), n.clone()),
        };
        if ops.is_some() && name.is_none() {
            self.warn(
                WARN_LIMITED,
                kfile,
                "JSON patch without a target name is not supported; patch skipped",
            );
            return;
        }
        let mut applied = false;
        for r in res.iter_mut() {
            let ok = kind
                .as_deref()
                .is_none_or(|k| r.value.get("kind").and_then(Value::as_str) == Some(k))
                && name.as_deref().is_none_or(|n| r.orig_name == n)
                && t_ns.as_deref().is_none_or(|n| {
                    r.value
                        .pointer("/metadata/namespace")
                        .and_then(Value::as_str)
                        == Some(n)
                });
            if !ok {
                continue;
            }
            applied = true;
            match &ops {
                Some(list) => {
                    if let Err(e) = json_patch(&mut r.value, list) {
                        self.warn(WARN_LIMITED, kfile, format!("JSON patch in {from}: {e}"));
                    }
                }
                None => strategic_merge(&mut r.value, &doc.value),
            }
        }
        if !applied {
            self.warn(
                WARN_LIMITED,
                kfile,
                format!("patch in {from} matches no resource"),
            );
        }
    }
}

fn has_template(kind: &str) -> bool {
    matches!(
        kind,
        "Deployment" | "StatefulSet" | "DaemonSet" | "ReplicaSet" | "Job"
    )
}

fn set_path(v: &mut Value, path: &[&str], val: Value) {
    let mut cur = v;
    for (i, seg) in path.iter().enumerate() {
        let Value::Object(m) = cur else { return };
        if i + 1 == path.len() {
            m.insert((*seg).to_owned(), val);
            return;
        }
        cur = m
            .entry((*seg).to_owned())
            .or_insert_with(|| Value::Object(Map::new()));
    }
}

fn add_map(v: &mut Value, path: &[&str], add: &Map<String, Value>) {
    let mut existing = v
        .pointer(&format!("/{}", path.join("/")))
        .cloned()
        .unwrap_or(Value::Null);
    if !existing.is_object() {
        existing = Value::Object(Map::new());
    }
    if let Value::Object(m) = &mut existing {
        for (k, x) in add {
            m.insert(k.clone(), x.clone());
        }
    }
    set_path(v, path, existing);
}

fn set_images(v: &mut Value, img: &Value) {
    let Some(name) = img.get("name").and_then(Value::as_str) else {
        return;
    };
    match v {
        Value::Object(m) => {
            for (k, x) in m.iter_mut() {
                if matches!(
                    k.as_str(),
                    "containers" | "initContainers" | "ephemeralContainers"
                ) && let Value::Array(cs) = x
                {
                    for c in cs {
                        let Some(Value::String(cur)) = c.get("image").cloned() else {
                            continue;
                        };
                        let (repo, _) = split_image(&cur);
                        if repo != name {
                            continue;
                        }
                        let new_repo = img.get("newName").and_then(Value::as_str).unwrap_or(repo);
                        let mut out = new_repo.to_owned();
                        if let Some(d) = img.get("digest").and_then(Value::as_str) {
                            out = format!("{out}@{d}");
                        } else if let Some(t) = img.get("newTag").and_then(Value::as_str) {
                            out = format!("{out}:{t}");
                        } else if let Some(t) = split_image(&cur).1 {
                            out = format!("{out}{t}");
                        }
                        c["image"] = Value::String(out);
                    }
                } else {
                    set_images(x, img);
                }
            }
        }
        Value::Array(a) => a.iter_mut().for_each(|x| set_images(x, img)),
        _ => {}
    }
}

/// Repository and the `:tag` or `@digest` tail (with its separator).
fn split_image(s: &str) -> (&str, Option<&str>) {
    if let Some(i) = s.find('@') {
        return (&s[..i], Some(&s[i..]));
    }
    match s.rfind(':') {
        Some(i) if !s[i..].contains('/') => (&s[..i], Some(&s[i..])),
        _ => (s, None),
    }
}

/// Strategic merge subset: maps merge, lists of named objects merge by key,
/// other lists are replaced, `null` deletes, `$patch: delete` removes.
fn strategic_merge(base: &mut Value, patch: &Value) {
    match (base, patch) {
        (Value::Object(b), Value::Object(p)) => {
            for (k, v) in p {
                if k == "$patch" {
                    continue;
                }
                if v.is_null() {
                    b.remove(k);
                } else if let Some(slot) = b.get_mut(k) {
                    strategic_merge(slot, v);
                } else {
                    b.insert(k.clone(), v.clone());
                }
            }
        }
        (Value::Array(b), Value::Array(p)) => {
            let key = ["name", "containerPort", "mountPath"]
                .into_iter()
                .find(|k| b.iter().chain(p.iter()).all(|e| e.get(k).is_some()));
            let Some(key) = key else {
                *b = p.clone();
                return;
            };
            for item in p {
                let id = item.get(key);
                let delete = item.get("$patch").and_then(Value::as_str) == Some("delete");
                match b.iter().position(|e| e.get(key) == id) {
                    Some(i) if delete => {
                        b.remove(i);
                    }
                    Some(i) => strategic_merge(&mut b[i], item),
                    None if !delete => b.push(item.clone()),
                    None => {}
                }
            }
        }
        (b, p) => *b = p.clone(),
    }
}

fn pointer_tokens(path: &str) -> Vec<String> {
    path.split('/')
        .skip(1)
        .map(|t| t.replace("~1", "/").replace("~0", "~"))
        .collect()
}

fn json_patch(doc: &mut Value, ops: &[Value]) -> Result<(), String> {
    for op in ops {
        let kind = op.get("op").and_then(Value::as_str).unwrap_or("");
        let path = op
            .get("path")
            .and_then(Value::as_str)
            .ok_or("operation without path")?;
        let toks = pointer_tokens(path);
        let Some((last, parents)) = toks.split_last() else {
            return Err("operation on the document root is not supported".into());
        };
        let mut cur = &mut *doc;
        for t in parents {
            cur = match cur {
                Value::Object(m) => m.get_mut(t),
                Value::Array(a) => t.parse::<usize>().ok().and_then(|i| a.get_mut(i)),
                _ => None,
            }
            .ok_or_else(|| format!("path {path} does not exist"))?;
        }
        let val = op.get("value").cloned().unwrap_or(Value::Null);
        match (kind, cur) {
            ("add" | "replace", Value::Object(m)) => {
                m.insert(last.clone(), val);
            }
            ("add", Value::Array(a)) => {
                let i = if last == "-" {
                    a.len()
                } else {
                    last.parse::<usize>().map_err(|e| e.to_string())?
                };
                if i > a.len() {
                    return Err(format!("index out of range in {path}"));
                }
                a.insert(i, val);
            }
            ("replace", Value::Array(a)) => {
                let i = last.parse::<usize>().map_err(|e| e.to_string())?;
                *a.get_mut(i)
                    .ok_or_else(|| format!("index out of range in {path}"))? = val;
            }
            ("remove", Value::Object(m)) => {
                m.remove(last);
            }
            ("remove", Value::Array(a)) => {
                let i = last.parse::<usize>().map_err(|e| e.to_string())?;
                if i < a.len() {
                    a.remove(i);
                }
            }
            (other, _) => return Err(format!("operation `{other}` is not supported")),
        }
    }
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn helm_template_detection() {
        assert!(is_helm_template("chart/templates/dep.yaml", "a: {{ .x }}"));
        assert!(!is_helm_template("chart/templates/dep.yaml", "a: 1"));
        assert!(!is_helm_template("chart/values.yaml", "a: {{ x }}"));
    }

    #[test]
    fn relative_path_entries_are_ignored() {
        assert!(find_in_path("sh", &[PathBuf::from("bin"), PathBuf::from(".")]).is_none());
    }

    #[test]
    fn strategic_merge_by_name_and_json_patch() {
        let mut v = json!({"spec": {"containers": [{"name": "a", "image": "x"}, {"name": "b"}]}});
        strategic_merge(
            &mut v,
            &json!({"spec": {"containers": [{"name": "a", "image": "y"}, {"name": "c"}]}}),
        );
        assert_eq!(v["spec"]["containers"][0]["image"], "y");
        assert_eq!(v["spec"]["containers"].as_array().unwrap().len(), 3);
        json_patch(
            &mut v,
            &[json!({"op": "replace", "path": "/spec/containers/1/name", "value": "z"})],
        )
        .unwrap();
        assert_eq!(v["spec"]["containers"][1]["name"], "z");
        assert!(json_patch(&mut v, &[json!({"op": "copy", "path": "/a", "from": "/b"})]).is_err());
    }

    #[test]
    fn image_split() {
        assert_eq!(split_image("reg:5000/app:1"), ("reg:5000/app", Some(":1")));
        assert_eq!(split_image("reg:5000/app"), ("reg:5000/app", None));
        assert_eq!(split_image("app@sha256:ab"), ("app", Some("@sha256:ab")));
    }

    #[cfg(unix)]
    #[test]
    fn timeout_kills_the_process_group() {
        let start = Instant::now();
        let args = [
            OsString::from("-c"),
            OsString::from("(while :; do :; done) & while :; do :; done"),
        ];
        let r = run_tool(
            Path::new("/bin/sh"),
            &args,
            Path::new("/"),
            false,
            Duration::from_millis(300),
        );
        assert!(matches!(r, Err(RunError::Timeout(_))));
        assert!(start.elapsed() < Duration::from_secs(10));
    }
}
