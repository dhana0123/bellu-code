//! The Walker's skip rules as a type that works without walking.
//!
//! The Walker calls [`Exclusions::dir_rule`] and [`Exclusions::file_rule`]
//! while it walks; `.gitignore` and `.ignore` are applied there by the
//! `ignore` crate's walker. Code that discovers files on its own (the IaC
//! engine) calls [`Exclusions::skip_dir`] and [`Exclusions::skip_file`],
//! which add the `.gitignore` / `.ignore` and size rules.

use std::collections::HashMap;
use std::fs;
use std::path::{Path, PathBuf};
use std::sync::{Arc, Mutex};

use ignore::gitignore::{Gitignore, GitignoreBuilder};

use crate::classify::{NOISE_DIRS, TEST_DIRS, is_test_file};
use crate::{IgnoreGlobs, WalkError, WalkOptions};

/// `include_dirs` split into names and Target-relative paths.
#[derive(Debug, Clone, Default)]
pub(crate) struct Include {
    names: Vec<String>,
    paths: Vec<String>,
}

impl Include {
    pub(crate) fn new(entries: &[String]) -> Self {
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

    pub(crate) fn includes(&self, name: &str, rel: &str) -> bool {
        self.names.iter().any(|n| n == name) || self.paths.iter().any(|p| p == rel)
    }
}

/// The Walker's skip rules, usable without walking.
///
/// Paths are Target-relative with `/` separators; `""` is the scan root,
/// which is never skipped.
#[derive(Debug)]
pub struct Exclusions {
    /// Canonical scan root.
    root: PathBuf,
    /// Only `.git` is noise; `.gitignore` and `.ignore` are not read.
    root_filesystem: bool,
    /// `skip_tests` and not `root_filesystem`.
    skip_tests: bool,
    include: Include,
    /// Ignore_File path globs plus `exclude`.
    globs: IgnoreGlobs,
    /// `include` globs (files only).
    include_globs: IgnoreGlobs,
    max_file_size: u64,
    /// Per-dir matcher built from `.gitignore` then `.ignore`; `None` when
    /// the dir has neither file.
    ignores: Mutex<HashMap<PathBuf, Option<Arc<Gitignore>>>>,
}

impl Exclusions {
    /// Builds the rules for `root` from the options the Walker gets.
    ///
    /// Fails like [`crate::walk`]: on a bad glob, or when `root` cannot be
    /// resolved.
    pub fn new(root: &Path, opts: &WalkOptions) -> Result<Self, WalkError> {
        let globs = IgnoreGlobs::new(&opts.ignore_globs)?;
        let include_globs = IgnoreGlobs::new(&opts.include_globs)?;
        let root = fs::canonicalize(root).map_err(|e| WalkError::Target {
            path: root.to_path_buf(),
            message: e.to_string(),
        })?;
        Ok(Exclusions {
            root,
            root_filesystem: opts.root_filesystem,
            skip_tests: opts.skip_tests && !opts.root_filesystem,
            include: Include::new(&opts.include_dirs),
            globs,
            include_globs,
            max_file_size: opts.max_file_size,
            ignores: Mutex::new(HashMap::new()),
        })
    }

    /// The canonical scan root.
    pub fn root(&self) -> &Path {
        &self.root
    }

    /// Name and glob rules for a dir below the root (no `.gitignore`).
    /// `name` is the last segment of `rel`. True means skip.
    pub fn dir_rule(&self, name: &str, rel: &str) -> bool {
        if rel.is_empty() {
            return false;
        }
        let noise = if self.root_filesystem {
            name == ".git"
        } else {
            NOISE_DIRS.contains(&name)
        };
        if noise && !self.include.includes(name, rel) {
            return true;
        }
        if self.skip_tests && TEST_DIRS.contains(&name) && !self.include.includes(name, rel) {
            return true;
        }
        self.globs.matches_dir(rel)
    }

    /// Name and glob rules for a file (no `.gitignore`, no size). `name` is
    /// the last segment of `rel`. True means skip.
    pub fn file_rule(&self, name: &str, rel: &str) -> bool {
        self.glob_rule(rel) || (self.skip_tests && is_test_file(name))
    }

    /// The glob part of [`Exclusions::file_rule`]: an ignore glob matches,
    /// or include globs are set and none matches.
    pub(crate) fn glob_rule(&self, rel: &str) -> bool {
        self.globs.matches_file(rel)
            || (!self.include_globs.is_empty() && !self.include_globs.matches_file(rel))
    }

    /// Full check for a dir: [`Exclusions::dir_rule`] on it and every
    /// ancestor, plus `.gitignore` / `.ignore`. True means skip.
    pub fn skip_dir(&self, rel: &str) -> bool {
        let rel = rel.trim_matches('/');
        if rel.is_empty() {
            return false;
        }
        let mut end = 0;
        for name in rel.split('/') {
            end += name.len();
            let prefix = &rel[..end];
            if self.dir_rule(name, prefix) || self.ignored(prefix, true) {
                return true;
            }
            end += 1;
        }
        false
    }

    /// Full check for a file: [`Exclusions::skip_dir`] on its parent,
    /// [`Exclusions::file_rule`], `.gitignore` / `.ignore`, and size above
    /// `max_file_size`. True means skip.
    pub fn skip_file(&self, rel: &str) -> bool {
        let rel = rel.trim_matches('/');
        if rel.is_empty() {
            return false;
        }
        let (parent, name) = match rel.rsplit_once('/') {
            Some((p, n)) => (p, n),
            None => ("", rel),
        };
        if self.skip_dir(parent) || self.file_rule(name, rel) || self.ignored(rel, false) {
            return true;
        }
        fs::metadata(self.root.join(rel)).is_ok_and(|m| m.len() > self.max_file_size)
    }

    /// `.gitignore` / `.ignore` match for `rel`, from its parent dir up to
    /// the root. The deepest match decides: `!` keeps, any other match skips.
    fn ignored(&self, rel: &str, is_dir: bool) -> bool {
        if self.root_filesystem {
            return false;
        }
        let path = self.root.join(rel);
        let mut dir = path.parent();
        while let Some(d) = dir {
            if !d.starts_with(&self.root) {
                break;
            }
            if let Some(gi) = self.matcher(d) {
                let m = gi.matched(&path, is_dir);
                if m.is_whitelist() {
                    return false;
                }
                if m.is_ignore() {
                    return true;
                }
            }
            if d == self.root {
                break;
            }
            dir = d.parent();
        }
        false
    }

    /// The cached matcher of one dir. `.ignore` lines are added after
    /// `.gitignore` lines, so they win in the same dir, as in the walk.
    fn matcher(&self, dir: &Path) -> Option<Arc<Gitignore>> {
        let mut cache = self.ignores.lock().unwrap_or_else(|p| p.into_inner());
        if let Some(m) = cache.get(dir) {
            return m.clone();
        }
        let mut builder = GitignoreBuilder::new(dir);
        let mut any = false;
        for file in [".gitignore", ".ignore"] {
            let p = dir.join(file);
            if p.is_file() {
                any = true;
                // A partly broken file still yields its good lines.
                let _ = builder.add(p);
            }
        }
        let m = if any {
            builder.build().ok().filter(|g| !g.is_empty()).map(Arc::new)
        } else {
            None
        };
        cache.insert(dir.to_path_buf(), m.clone());
        m
    }
}
