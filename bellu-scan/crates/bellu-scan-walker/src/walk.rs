//! The parallel walk.

use std::fs::{self, File};
use std::io::Read;
use std::path::{Path, PathBuf};
use std::sync::Arc;
use std::sync::atomic::{AtomicBool, AtomicU64, AtomicUsize, Ordering};

use bellu_scan_finding::{LocationError, RelPath};
use ignore::{DirEntry, WalkBuilder, WalkState};

use crate::classify::{NOISE_DIRS, is_binary, is_minified, path_flags};
use crate::{
    FileInput, FileMeta, IgnoreGlobs, SkipReason, Skipped, WARN_FILE_LIMIT_REACHED,
    WARN_IGNORE_FILE_ERROR, WARN_NON_UTF8_PATH, WARN_WALK_ERROR, WalkError, WalkEvent, WalkOptions,
    WalkSummary, WalkWarning,
};

/// Walks `target` and calls `on_event` for every file, skip and warning.
///
/// `on_event` runs on the walker threads, in no fixed order. Errors are
/// returned only when the walk cannot start (missing Target, bad glob).
pub fn walk<F>(target: &Path, opts: &WalkOptions, on_event: F) -> Result<WalkSummary, WalkError>
where
    F: Fn(WalkEvent) + Sync,
{
    let globs = IgnoreGlobs::new(&opts.ignore_globs)?;
    let include_globs = IgnoreGlobs::new(&opts.include_globs)?;
    let root = fs::canonicalize(target).map_err(|e| WalkError::Target {
        path: target.to_path_buf(),
        message: e.to_string(),
    })?;
    let threads = opts.effective_threads();
    let ctx = Ctx {
        root: &root,
        root_is_file: root.is_file(),
        opts,
        globs,
        include_globs,
        include: Include::new(&opts.include_dirs),
        on_event: &on_event,
        seen: AtomicUsize::new(0),
        limit_hit: AtomicBool::new(false),
        files: AtomicUsize::new(0),
        bytes: AtomicU64::new(0),
        skipped: AtomicUsize::new(0),
        warnings: AtomicUsize::new(0),
    };

    let mut builder = WalkBuilder::new(&root);
    builder
        .threads(threads)
        .max_depth(opts.max_depth)
        .follow_links(false)
        .hidden(false)
        .parents(false)
        .ignore(!opts.root_filesystem)
        .git_ignore(!opts.root_filesystem)
        .git_exclude(!opts.root_filesystem)
        .same_file_system(opts.root_filesystem)
        .git_global(false)
        .require_git(false);
    builder.build_parallel().run(|| {
        let ctx = &ctx;
        Box::new(move |res| match res {
            Ok(entry) => ctx.visit(entry),
            Err(err) => {
                ctx.walk_error(&err);
                WalkState::Continue
            }
        })
    });

    Ok(WalkSummary {
        files: ctx.files.load(Ordering::Relaxed),
        bytes: ctx.bytes.load(Ordering::Relaxed),
        skipped: ctx.skipped.load(Ordering::Relaxed),
        warnings: ctx.warnings.load(Ordering::Relaxed),
        file_limit_reached: ctx.limit_hit.load(Ordering::Relaxed),
        threads,
    })
}

/// All events of a walk, sorted for deterministic comparison.
#[derive(Debug, Clone, Default)]
pub struct WalkOutput {
    /// Sorted by path.
    pub files: Vec<FileInput>,
    /// Sorted by path, then reason.
    pub skipped: Vec<Skipped>,
    /// Sorted by code, file, message.
    pub warnings: Vec<WalkWarning>,
    pub summary: WalkSummary,
}

/// Runs [`walk`] and collects every event, sorted.
pub fn walk_sorted(target: &Path, opts: &WalkOptions) -> Result<WalkOutput, WalkError> {
    let events = std::sync::Mutex::new(Vec::new());
    let summary = walk(target, opts, |ev| {
        events.lock().unwrap_or_else(|p| p.into_inner()).push(ev);
    })?;
    let mut out = WalkOutput {
        summary,
        ..WalkOutput::default()
    };
    for ev in events.into_inner().unwrap_or_else(|p| p.into_inner()) {
        match ev {
            WalkEvent::File(f) => out.files.push(f),
            WalkEvent::Skipped(s) => out.skipped.push(s),
            WalkEvent::Warning(w) => out.warnings.push(w),
        }
    }
    out.files.sort_by(|a, b| a.meta.path.cmp(&b.meta.path));
    out.skipped.sort();
    out.warnings
        .sort_by(|a, b| (a.code, &a.file, &a.message).cmp(&(b.code, &b.file, &b.message)));
    Ok(out)
}

/// `include_dirs` split into names and Target-relative paths.
struct Include {
    names: Vec<String>,
    paths: Vec<String>,
}

impl Include {
    fn new(entries: &[String]) -> Self {
        let mut names = Vec::new();
        let mut paths = Vec::new();
        for e in entries {
            let mut e = e.trim();
            while let Some(rest) = e.strip_prefix("./") {
                e = rest;
            }
            let e = e.trim_matches('/');
            if e.is_empty() {
                continue;
            }
            if e.contains('/') {
                paths.push(e.to_owned());
            } else {
                names.push(e.to_owned());
            }
        }
        Include { names, paths }
    }

    fn includes(&self, name: &str, rel: &str) -> bool {
        self.names.iter().any(|n| n == name) || self.paths.iter().any(|p| p == rel)
    }
}

struct Ctx<'a, F> {
    root: &'a Path,
    root_is_file: bool,
    opts: &'a WalkOptions,
    globs: IgnoreGlobs,
    include_globs: IgnoreGlobs,
    include: Include,
    on_event: &'a F,
    /// Files counted against `max_files`.
    seen: AtomicUsize,
    limit_hit: AtomicBool,
    files: AtomicUsize,
    bytes: AtomicU64,
    skipped: AtomicUsize,
    warnings: AtomicUsize,
}

impl<F: Fn(WalkEvent) + Sync> Ctx<'_, F> {
    fn visit(&self, entry: DirEntry) -> WalkState {
        if self.limit_hit.load(Ordering::Relaxed) {
            return WalkState::Quit;
        }
        if let Some(err) = entry.error() {
            self.warn(WARN_IGNORE_FILE_ERROR, err.to_string(), None);
        }
        let Some(ft) = entry.file_type() else {
            return WalkState::Continue;
        };
        if entry.depth() == 0 && !self.root_is_file {
            return WalkState::Continue;
        }
        let rel = match self.rel_path(entry.path()) {
            Ok(rel) => rel,
            Err(LocationError::NonUtf8Path) => {
                self.warn(
                    WARN_NON_UTF8_PATH,
                    format!("path is not valid UTF-8: {}", entry.path().display()),
                    None,
                );
                return WalkState::Skip;
            }
            Err(e) => {
                self.warn(WARN_WALK_ERROR, e.to_string(), None);
                return WalkState::Skip;
            }
        };

        if ft.is_dir() {
            return self.visit_dir(&entry, &rel);
        }
        if self.globs.matches_file(rel.as_str()) {
            return WalkState::Continue;
        }
        if !self.include_globs.is_empty() && !self.include_globs.matches_file(rel.as_str()) {
            return WalkState::Continue;
        }
        if let Some(sel) = &self.opts.select
            && !sel.contains(rel.as_str())
        {
            return WalkState::Continue;
        }
        if entry.path_is_symlink() && !self.opts.select.as_ref().is_some_and(|s| s.is_staged()) {
            return self.visit_symlink(entry.path(), rel);
        }
        if ft.is_file() {
            let size = entry.metadata().ok().map(|m| m.len());
            return self.visit_file(entry.path().to_path_buf(), size, rel);
        }
        // FIFOs, sockets and devices are never opened.
        WalkState::Continue
    }

    fn visit_dir(&self, entry: &DirEntry, rel: &RelPath) -> WalkState {
        let name = entry.file_name().to_str().unwrap_or_default();
        let noise = if self.opts.root_filesystem {
            name == ".git"
        } else {
            NOISE_DIRS.contains(&name)
        };
        if noise && !self.include.includes(name, rel.as_str()) {
            return WalkState::Skip;
        }
        if self.globs.matches_dir(rel.as_str()) {
            return WalkState::Skip;
        }
        if let Some(sel) = &self.opts.select
            && !sel.has_dir(rel.as_str())
        {
            return WalkState::Skip;
        }
        WalkState::Continue
    }

    /// Links are resolved, kept only inside the Target, and never descended:
    /// a link to a directory inside the Target is walked at its real path.
    fn visit_symlink(&self, link: &Path, rel: RelPath) -> WalkState {
        let real = match fs::canonicalize(link) {
            Ok(real) => real,
            Err(_) => {
                // Dangling link or link loop.
                self.skip(rel, SkipReason::Unreadable);
                return WalkState::Continue;
            }
        };
        if !real.starts_with(self.root) {
            self.skip(rel, SkipReason::SymlinkOutsideTarget);
            return WalkState::Continue;
        }
        match fs::metadata(&real) {
            Ok(m) if m.is_file() => self.visit_file(real, Some(m.len()), rel),
            Ok(_) => WalkState::Continue,
            Err(_) => {
                self.skip(rel, SkipReason::Unreadable);
                WalkState::Continue
            }
        }
    }

    fn visit_file(&self, path: PathBuf, size: Option<u64>, rel: RelPath) -> WalkState {
        let n = self.seen.fetch_add(1, Ordering::Relaxed);
        if n >= self.opts.max_files {
            if !self.limit_hit.swap(true, Ordering::Relaxed) {
                self.warn(
                    WARN_FILE_LIMIT_REACHED,
                    format!(
                        "file-count limit of {} reached; the scan covers only the files walked so far",
                        self.opts.max_files
                    ),
                    None,
                );
            }
            return WalkState::Quit;
        }
        let max = self.opts.max_file_size;
        // A staged file is read from the git index, not from the disk.
        let staged = self
            .opts
            .select
            .as_ref()
            .and_then(|s| s.blob(rel.as_str()).map(|oid| (s, oid)));
        let size = match staged {
            Some((sel, oid)) => sel.blob_size(oid).ok(),
            None => size,
        };
        let Some(size) = size else {
            self.skip(rel, SkipReason::Unreadable);
            return WalkState::Continue;
        };
        if size > max {
            self.skip(rel, SkipReason::TooLarge);
            return WalkState::Continue;
        }
        let read = match staged {
            Some((sel, oid)) => sel
                .blob_content(oid)
                .map(|c| (c.len() as u64 <= max).then_some(c)),
            None => read_capped(&path, size, max),
        };
        let content = match read {
            Ok(Some(c)) => c,
            Ok(None) => {
                // The file grew past the limit after the metadata check.
                self.skip(rel, SkipReason::TooLarge);
                return WalkState::Continue;
            }
            Err(_) => {
                self.skip(rel, SkipReason::Unreadable);
                return WalkState::Continue;
            }
        };
        let binary = is_binary(&content);
        let minified = !binary && is_minified(&content);
        let (vendored, generated) = path_flags(rel.as_str());
        let len = content.len() as u64;
        let meta = FileMeta {
            path: rel,
            size: len,
            binary,
            minified,
            vendored,
            generated,
        };
        self.files.fetch_add(1, Ordering::Relaxed);
        self.bytes.fetch_add(len, Ordering::Relaxed);
        (self.on_event)(WalkEvent::File(FileInput {
            meta,
            abs_path: path,
            content: Arc::from(content),
        }));
        WalkState::Continue
    }

    fn rel_path(&self, path: &Path) -> Result<RelPath, LocationError> {
        if self.root_is_file {
            let name = self.root.file_name().ok_or(LocationError::EmptyPath)?;
            return RelPath::from_path(Path::new(name));
        }
        let rel = path
            .strip_prefix(self.root)
            .map_err(|_| LocationError::AbsolutePath(path.display().to_string()))?;
        RelPath::from_path(rel)
    }

    fn walk_error(&self, err: &ignore::Error) {
        let rel = error_path(err).and_then(|p| self.rel_path(p).ok());
        match rel {
            Some(rel) => self.skip(rel, SkipReason::Unreadable),
            None => self.warn(WARN_WALK_ERROR, err.to_string(), None),
        }
    }

    fn skip(&self, file: RelPath, reason: SkipReason) {
        self.skipped.fetch_add(1, Ordering::Relaxed);
        (self.on_event)(WalkEvent::Skipped(Skipped { file, reason }));
    }

    fn warn(&self, code: &'static str, message: String, file: Option<RelPath>) {
        self.warnings.fetch_add(1, Ordering::Relaxed);
        (self.on_event)(WalkEvent::Warning(WalkWarning {
            code,
            message,
            file,
        }));
    }
}

/// Reads at most `max` bytes; `Ok(None)` when the file is longer.
fn read_capped(path: &Path, size_hint: u64, max: u64) -> std::io::Result<Option<Vec<u8>>> {
    let file = File::open(path)?;
    let cap = usize::try_from(size_hint.min(max)).unwrap_or(usize::MAX);
    let mut buf = Vec::with_capacity(cap);
    file.take(max.saturating_add(1)).read_to_end(&mut buf)?;
    if buf.len() as u64 > max {
        return Ok(None);
    }
    Ok(Some(buf))
}

fn error_path(err: &ignore::Error) -> Option<&Path> {
    match err {
        ignore::Error::WithPath { path, .. } => Some(path),
        ignore::Error::WithDepth { err, .. } | ignore::Error::WithLineNumber { err, .. } => {
            error_path(err)
        }
        _ => None,
    }
}
