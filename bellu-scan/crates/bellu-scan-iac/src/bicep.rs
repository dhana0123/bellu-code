//! Bicep files (Requirement 24.10, task 21.52). Bicep is compiled to an ARM
//! template by the external `bicep` CLI (`bicep build --stdout`), the way
//! Helm charts are rendered: only when the binary is found on an absolute
//! `PATH` entry, without a shell, in a cleared environment, with no module
//! restore, a dead proxy and a 30 s limit. A missing binary, a compile error
//! or a timeout becomes a warning that names the file; the scan goes on.
//!
//! The compiled template has no link back to the Bicep source, so findings
//! point at line 1 of the `.bicep` file and the resource is named in the
//! message.
use std::collections::BTreeSet;
use std::ffi::OsString;
use std::path::{Path, PathBuf};
use std::time::Duration;

use serde_json::Value;

use crate::render::{RENDER_TIMEOUT, RenderOutcome, find_in_path, run_external};
use crate::span::SpanIndex;
use crate::{IacDoc, IacFormat, formats};

/// The `bicep` binary is not on `PATH`.
pub const WARN_MISSING: &str = "iac_tool_missing";
/// Compilation failed or timed out.
pub const WARN_ERROR: &str = crate::render::WARN_ERROR;

const MAX_DIRS: usize = 5_000;
const MAX_DEPTH: usize = 32;
const MAX_FILES: usize = 1_000;
const SKIP_DIRS: [&str; 5] = [".git", ".terraform", "node_modules", "vendor", "target"];

/// Compiles Bicep files below a Target root.
pub struct BicepCompiler {
    search: Vec<PathBuf>,
    timeout: Duration,
}

impl BicepCompiler {
    #[must_use]
    pub fn from_env() -> Self {
        let search = std::env::var_os("PATH")
            .map(|p| std::env::split_paths(&p).collect())
            .unwrap_or_default();
        BicepCompiler::new(search, RENDER_TIMEOUT)
    }

    #[must_use]
    pub fn new(search: Vec<PathBuf>, timeout: Duration) -> Self {
        BicepCompiler { search, timeout }
    }

    /// Compile every `*.bicep` file below `root`.
    #[must_use]
    pub fn compile(&self, root: &Path) -> RenderOutcome {
        let mut out = RenderOutcome::default();
        let Ok(root) = root.canonicalize() else {
            return out;
        };
        let files = discover(&root);
        if files.is_empty() {
            return out;
        }
        let Some(bin) = find_in_path("bicep", &self.search) else {
            for f in &files {
                out.warnings.push(crate::render::RenderWarning {
                    code: WARN_MISSING,
                    file: rel(&root, f),
                    message: format!(
                        "the `bicep` command is not on PATH, so {} was not scanned; install the Bicep CLI to scan Bicep files",
                        rel(&root, f)
                    ),
                });
            }
            return out;
        };
        for f in files {
            let shown = rel(&root, &f);
            let dir = f.parent().unwrap_or(&root);
            let args = [
                OsString::from("build"),
                OsString::from("--no-restore"),
                OsString::from("--stdout"),
                f.as_os_str().to_owned(),
            ];
            match run_external(&bin, &args, dir, self.timeout) {
                Ok(text) => match serde_json::from_str::<Value>(&text) {
                    Ok(value) => out.docs.push(IacDoc {
                        format: IacFormat::Arm,
                        file: shown,
                        doc_index: 0,
                        value: formats::load_arm(value),
                        spans: SpanIndex::new(),
                    }),
                    Err(e) => out.warnings.push(crate::render::RenderWarning {
                        code: WARN_ERROR,
                        file: shown.clone(),
                        message: format!("bicep build gave no JSON for {shown}: {e}"),
                    }),
                },
                Err(e) => out.warnings.push(crate::render::RenderWarning {
                    code: WARN_ERROR,
                    file: shown.clone(),
                    message: format!("bicep build failed for {shown}: {e}"),
                }),
            }
        }
        out
    }
}

fn rel(root: &Path, p: &Path) -> String {
    p.strip_prefix(root)
        .unwrap_or(p)
        .components()
        .map(|c| c.as_os_str().to_string_lossy().into_owned())
        .collect::<Vec<_>>()
        .join("/")
}

fn discover(root: &Path) -> Vec<PathBuf> {
    fn walk(dir: &Path, depth: usize, dirs: &mut usize, out: &mut BTreeSet<PathBuf>) {
        if depth > MAX_DEPTH || *dirs >= MAX_DIRS || out.len() >= MAX_FILES {
            return;
        }
        *dirs += 1;
        let Ok(rd) = std::fs::read_dir(dir) else {
            return;
        };
        for e in rd.filter_map(Result::ok) {
            let name = e.file_name().to_string_lossy().into_owned();
            let Ok(ty) = e.file_type() else { continue };
            if ty.is_dir() {
                if !name.starts_with('.') && !SKIP_DIRS.contains(&name.as_str()) {
                    walk(&e.path(), depth + 1, dirs, out);
                }
            } else if ty.is_file() && name.to_ascii_lowercase().ends_with(".bicep") {
                out.insert(e.path());
            }
        }
    }
    let mut out = BTreeSet::new();
    let mut dirs = 0;
    walk(root, 0, &mut dirs, &mut out);
    out.into_iter().collect()
}
