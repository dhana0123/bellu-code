//! Applies layers to a scratch directory (Unix).
//!
//! The rules, in the order they matter:
//!
//! - An entry name is split into components. An absolute name, a `..`
//!   component, a NUL byte, bytes that are not UTF-8 or a depth over the limit
//!   skip the entry with a warning. Nothing is ever joined to the scratch
//!   directory without passing through [`Extractor::resolve_dir`].
//! - `resolve_dir` walks the parent chain one component at a time with
//!   `lstat`. A symbolic link on the chain is followed as a container runtime
//!   would (an absolute target starts at the image root) but can never leave
//!   the root: `..` at the root is an error and the number of hops is bounded.
//!   The directory it returns is physical, so no component of it is a link.
//! - Symbolic links are stored with a relative target that was computed
//!   lexically inside the root. A target that would leave the root is not
//!   created. An absolute target is rewritten to a relative one, so the host
//!   file system is never named by a link.
//! - Files are created with `create_new` after the old entry was removed, mode
//!   0644; directories 0755. Device files, FIFOs and sockets are never
//!   created, and no mode bit of the image (setuid, setgid, sticky, execute)
//!   is applied.
//! - Whiteouts (`.wh.<name>`) and opaque directories (`.wh..wh..opq`) remove
//!   only what lower layers put there: entries this layer created stay, in
//!   whatever order the archive lists them.

use std::collections::{HashMap, HashSet, VecDeque};
use std::fs::{self, DirBuilder, OpenOptions};
use std::io::{self, Read, Write};
use std::os::unix::fs::{DirBuilderExt, OpenOptionsExt};
use std::path::{Path, PathBuf};

use bellu_scan_finding::Warning;

use super::tar::{Header, Kind, TarReader};
use super::{ImageError, ImageLimits, read_err};

pub const WARN_IMAGE_ENTRY_SKIPPED: &str = "image_entry_skipped";

/// Warnings kept per image; more are counted.
const MAX_WARNINGS: usize = 50;
/// Symbolic links followed while resolving one path.
const MAX_LINK_HOPS: usize = 40;

#[derive(Debug)]
enum ResolveError {
    NotDir(String),
    Escape,
    Loop,
    Io(io::Error),
}

impl std::fmt::Display for ResolveError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        match self {
            ResolveError::NotDir(c) => write!(f, "`{c}` is not a directory"),
            ResolveError::Escape => f.write_str("the path leaves the image root"),
            ResolveError::Loop => f.write_str("too many symbolic links in the path"),
            ResolveError::Io(e) => e.fmt(f),
        }
    }
}

pub(crate) struct Extractor<'a> {
    root: PathBuf,
    limits: &'a ImageLimits,
    /// Physical paths this layer created (files, links and directories).
    created: HashSet<String>,
    /// The layer that last wrote each path (files and links).
    pub(crate) owner: HashMap<String, u32>,
    entries: usize,
    special: usize,
    pub(crate) warnings: Vec<Warning>,
    dropped_warnings: usize,
    layer: u32,
    label: String,
}

fn split_name(raw: &[u8]) -> Result<Vec<String>, &'static str> {
    let s = std::str::from_utf8(raw).map_err(|_| "the name is not valid UTF-8")?;
    if s.contains('\0') {
        return Err("the name contains a NUL byte");
    }
    if s.starts_with('/') {
        return Err("the path is absolute");
    }
    let mut out = Vec::new();
    for c in s.split('/') {
        match c {
            "" | "." => {}
            ".." => return Err("the path has a `..` component"),
            c => out.push(c.to_owned()),
        }
    }
    Ok(out)
}

/// The text of a symbolic link that points at `target` as seen from the
/// physical directory `parent`, both inside the root. `target` may be
/// absolute (read from the image root) or relative.
fn rewrite_link(parent: &[String], target: &str) -> Result<String, &'static str> {
    if target.is_empty() {
        return Err("the link target is empty");
    }
    if target.contains('\0') {
        return Err("the link target contains a NUL byte");
    }
    let mut t: Vec<&str> = if target.starts_with('/') {
        Vec::new()
    } else {
        parent.iter().map(String::as_str).collect()
    };
    for c in target.split('/') {
        match c {
            "" | "." => {}
            ".." => {
                if t.pop().is_none() {
                    return Err("the link target leaves the image root");
                }
            }
            c => t.push(c),
        }
    }
    let common = parent
        .iter()
        .zip(t.iter())
        .take_while(|(a, b)| a.as_str() == **b)
        .count();
    let mut parts: Vec<&str> = vec![".."; parent.len() - common];
    parts.extend(&t[common..]);
    Ok(if parts.is_empty() {
        ".".to_owned()
    } else {
        parts.join("/")
    })
}

fn is_fatal_io(e: &io::Error) -> bool {
    matches!(
        e.kind(),
        io::ErrorKind::StorageFull | io::ErrorKind::QuotaExceeded | io::ErrorKind::OutOfMemory
    )
}

impl<'a> Extractor<'a> {
    pub(crate) fn new(root: PathBuf, limits: &'a ImageLimits) -> Self {
        Extractor {
            root,
            limits,
            created: HashSet::new(),
            owner: HashMap::new(),
            entries: 0,
            special: 0,
            warnings: Vec::new(),
            dropped_warnings: 0,
            layer: 0,
            label: String::new(),
        }
    }

    pub(crate) fn begin_layer(&mut self, index: u32, label: &str) {
        self.layer = index;
        self.label = label.to_owned();
        self.created.clear();
    }

    /// Adds the summary warnings; call once, after the last layer.
    pub(crate) fn finish(&mut self) {
        if self.special > 0 {
            let n = self.special;
            self.warnings.push(Warning::new(
                WARN_IMAGE_ENTRY_SKIPPED,
                format!("{n} device, FIFO or other special entries were not created"),
            ));
        }
        if self.dropped_warnings > 0 {
            let n = self.dropped_warnings;
            self.warnings.push(Warning::new(
                WARN_IMAGE_ENTRY_SKIPPED,
                format!("{n} more skipped-entry warnings were left out"),
            ));
        }
    }

    fn warn(&mut self, name: &[u8], why: impl std::fmt::Display) {
        if self.warnings.len() >= MAX_WARNINGS {
            self.dropped_warnings += 1;
            return;
        }
        // The name is image data: escape it so it cannot forge terminal output.
        let shown: String = String::from_utf8_lossy(name)
            .chars()
            .take(200)
            .flat_map(char::escape_default)
            .collect();
        self.warnings.push(Warning::new(
            WARN_IMAGE_ENTRY_SKIPPED,
            format!("layer {}: entry `{shown}` was skipped: {why}", self.label),
        ));
    }

    fn path_of(&self, phys: &[String]) -> PathBuf {
        let mut p = self.root.clone();
        p.extend(phys);
        p
    }

    fn mkdir(path: &Path) -> io::Result<()> {
        DirBuilder::new().mode(0o755).create(path)
    }

    /// The physical directory (components below the root) that `comps` names,
    /// following links only inside the root. `Ok(None)` when it does not exist
    /// and `create` is false.
    fn resolve_dir(
        &self,
        comps: &[String],
        create: bool,
    ) -> Result<Option<Vec<String>>, ResolveError> {
        let mut work: VecDeque<String> = comps.iter().cloned().collect();
        let mut phys: Vec<String> = Vec::new();
        let mut hops = 0;
        while let Some(c) = work.pop_front() {
            match c.as_str() {
                "." => continue,
                ".." => {
                    if phys.pop().is_none() {
                        return Err(ResolveError::Escape);
                    }
                    continue;
                }
                _ => {}
            }
            let path = self.path_of(&phys).join(&c);
            match fs::symlink_metadata(&path) {
                Ok(m) if m.file_type().is_symlink() => {
                    hops += 1;
                    if hops > MAX_LINK_HOPS {
                        return Err(ResolveError::Loop);
                    }
                    let t = fs::read_link(&path).map_err(ResolveError::Io)?;
                    let t = t.to_str().ok_or(ResolveError::Escape)?;
                    if t.starts_with('/') {
                        phys.clear();
                    }
                    for part in t.split('/').rev().filter(|p| !p.is_empty()) {
                        work.push_front(part.to_owned());
                    }
                }
                Ok(m) if m.is_dir() => phys.push(c),
                Ok(_) => return Err(ResolveError::NotDir(c)),
                Err(e) if e.kind() == io::ErrorKind::NotFound => {
                    if !create {
                        return Ok(None);
                    }
                    Self::mkdir(&path).map_err(ResolveError::Io)?;
                    phys.push(c);
                }
                Err(e) => return Err(ResolveError::Io(e)),
            }
        }
        Ok(Some(phys))
    }

    /// Removes whatever is at `path` without following links.
    fn remove_any(path: &Path) -> io::Result<()> {
        match fs::symlink_metadata(path) {
            Ok(m) if m.is_dir() => fs::remove_dir_all(path),
            Ok(_) => fs::remove_file(path),
            Err(e) if e.kind() == io::ErrorKind::NotFound => Ok(()),
            Err(e) => Err(e),
        }
    }

    /// Removes what lower layers left at `path` (key `key`) and keeps what
    /// this layer created. Returns whether anything stays.
    fn purge(&self, path: &Path, key: &str) -> io::Result<bool> {
        let meta = match fs::symlink_metadata(path) {
            Ok(m) => m,
            Err(e) if e.kind() == io::ErrorKind::NotFound => return Ok(false),
            Err(e) => return Err(e),
        };
        let mine = self.created.contains(key);
        if !meta.is_dir() {
            if mine {
                return Ok(true);
            }
            fs::remove_file(path)?;
            return Ok(false);
        }
        let mut kept = false;
        for child in fs::read_dir(path)? {
            let child = child?;
            let name = child.file_name();
            let Some(name) = name.to_str() else { continue };
            kept |= self.purge(&child.path(), &format!("{key}/{name}"))?;
        }
        if kept || mine {
            return Ok(true);
        }
        fs::remove_dir(path)?;
        Ok(false)
    }

    /// Handles one entry. `Err` only for conditions that stop the whole scan.
    pub(crate) fn entry<R: Read>(
        &mut self,
        tar: &mut TarReader<R>,
        h: &Header,
    ) -> Result<(), ImageError> {
        self.entries += 1;
        if self.entries > self.limits.max_entries {
            return Err(ImageError::Limit(format!(
                "the image has more than {} file system entries",
                self.limits.max_entries
            )));
        }
        let comps = match split_name(&h.name) {
            Ok(c) => c,
            Err(why) => {
                self.warn(&h.name, why);
                return Ok(());
            }
        };
        let Some((base, parent_comps)) = comps.split_last() else {
            // `./` or `/`: the root itself.
            return Ok(());
        };
        if comps.len() > self.limits.max_depth {
            self.warn(
                &h.name,
                format!(
                    "the path is deeper than {} components",
                    self.limits.max_depth
                ),
            );
            return Ok(());
        }
        if base == ".wh..wh..opq" {
            return self.opaque(parent_comps, &h.name);
        }
        if base.starts_with(".wh..wh.") {
            // aufs bookkeeping, not part of the file system.
            return Ok(());
        }
        if let Some(target) = base.strip_prefix(".wh.").filter(|t| !t.is_empty()) {
            return self.whiteout(parent_comps, target, &h.name);
        }
        let parent = match self.resolve_dir(parent_comps, true) {
            Ok(Some(p)) => p,
            Ok(None) => return Ok(()),
            Err(ResolveError::Io(e)) if is_fatal_io(&e) => {
                return Err(ImageError::Io(e.to_string()));
            }
            Err(e) => {
                self.warn(&h.name, e);
                return Ok(());
            }
        };
        let mut full = parent.clone();
        full.push(base.clone());
        let path = self.path_of(&full);
        let key = full.join("/");
        match h.kind {
            Kind::Dir => self.make_dir(&path, &key, &h.name),
            Kind::File => self.make_file(tar, h, &path, &key),
            Kind::Symlink => self.make_symlink(h, &parent, &path, &key),
            Kind::Hardlink => self.make_hardlink(h, &path, &key),
            Kind::Other => {
                self.special += 1;
                Ok(())
            }
        }
    }

    fn io_outcome(&mut self, name: &[u8], r: io::Result<()>) -> Result<(), ImageError> {
        match r {
            Ok(()) => Ok(()),
            Err(e) if is_fatal_io(&e) => Err(ImageError::Io(e.to_string())),
            Err(e) => {
                self.warn(name, e);
                Ok(())
            }
        }
    }

    fn make_dir(&mut self, path: &Path, key: &str, name: &[u8]) -> Result<(), ImageError> {
        let r = match fs::symlink_metadata(path) {
            Ok(m) if m.is_dir() => Ok(()),
            Ok(_) => Self::remove_any(path).and_then(|()| Self::mkdir(path)),
            Err(e) if e.kind() == io::ErrorKind::NotFound => Self::mkdir(path),
            Err(e) => Err(e),
        };
        if r.is_ok() {
            self.created.insert(key.to_owned());
        }
        self.io_outcome(name, r)
    }

    fn make_file<R: Read>(
        &mut self,
        tar: &mut TarReader<R>,
        h: &Header,
        path: &Path,
        key: &str,
    ) -> Result<(), ImageError> {
        let opened = Self::remove_any(path).and_then(|()| {
            OpenOptions::new()
                .write(true)
                .create_new(true)
                .mode(0o644)
                .open(path)
        });
        let mut file = match opened {
            Ok(f) => Some(f),
            Err(e) => {
                self.io_outcome(&h.name, Err(e))?;
                None
            }
        };
        let mut buf = vec![0u8; 64 * 1024];
        let mut failed = file.is_none();
        loop {
            let n = tar
                .read_data(&mut buf)
                .map_err(|e| read_err(&e, &self.label, self.limits))?;
            if n == 0 {
                break;
            }
            if let Some(f) = file.as_mut()
                && let Err(e) = f.write_all(&buf[..n])
            {
                failed = true;
                file = None;
                let _ = fs::remove_file(path);
                self.io_outcome(&h.name, Err(e))?;
            }
        }
        if !failed {
            self.created.insert(key.to_owned());
            self.owner.insert(key.to_owned(), self.layer);
        }
        Ok(())
    }

    fn make_symlink(
        &mut self,
        h: &Header,
        parent: &[String],
        path: &Path,
        key: &str,
    ) -> Result<(), ImageError> {
        let Ok(target) = std::str::from_utf8(&h.link) else {
            self.warn(&h.name, "the link target is not valid UTF-8");
            return Ok(());
        };
        let rel = match rewrite_link(parent, target) {
            Ok(r) => r,
            Err(why) => {
                self.warn(&h.name, why);
                return Ok(());
            }
        };
        let r = Self::remove_any(path).and_then(|()| std::os::unix::fs::symlink(&rel, path));
        if r.is_ok() {
            self.created.insert(key.to_owned());
            self.owner.insert(key.to_owned(), self.layer);
        }
        self.io_outcome(&h.name, r)
    }

    fn make_hardlink(&mut self, h: &Header, path: &Path, key: &str) -> Result<(), ImageError> {
        let comps = match split_name(&h.link) {
            Ok(c) if !c.is_empty() => c,
            Ok(_) => {
                self.warn(&h.name, "the hard link has no target");
                return Ok(());
            }
            Err(why) => {
                self.warn(&h.name, format!("hard link target: {why}"));
                return Ok(());
            }
        };
        let (base, dir) = comps.split_last().expect("not empty");
        let src_dir = match self.resolve_dir(dir, false) {
            Ok(Some(d)) => d,
            Ok(None) => {
                self.warn(&h.name, "the hard link target does not exist");
                return Ok(());
            }
            Err(e) => {
                self.warn(&h.name, format!("hard link target: {e}"));
                return Ok(());
            }
        };
        let src = self.path_of(&src_dir).join(base);
        // Only a regular file is linked; a link to a link or a directory is not.
        match fs::symlink_metadata(&src) {
            Ok(m) if m.is_file() => {}
            _ => {
                self.warn(&h.name, "the hard link target is not a regular file");
                return Ok(());
            }
        }
        let r = Self::remove_any(path).and_then(|()| fs::hard_link(&src, path));
        if r.is_ok() {
            self.created.insert(key.to_owned());
            self.owner.insert(key.to_owned(), self.layer);
        }
        self.io_outcome(&h.name, r)
    }

    fn whiteout(
        &mut self,
        parent_comps: &[String],
        target: &str,
        name: &[u8],
    ) -> Result<(), ImageError> {
        let parent = match self.resolve_dir(parent_comps, false) {
            Ok(Some(p)) => p,
            Ok(None) => return Ok(()),
            Err(e) => {
                self.warn(name, e);
                return Ok(());
            }
        };
        let mut full = parent;
        full.push(target.to_owned());
        let key = full.join("/");
        let r = self.purge(&self.path_of(&full), &key).map(drop);
        self.io_outcome(name, r)
    }

    fn opaque(&mut self, dir_comps: &[String], name: &[u8]) -> Result<(), ImageError> {
        let dir = match self.resolve_dir(dir_comps, true) {
            Ok(Some(p)) => p,
            Ok(None) => return Ok(()),
            Err(e) => {
                self.warn(name, e);
                return Ok(());
            }
        };
        let base = dir.join("/");
        let r = (|| -> io::Result<()> {
            for child in fs::read_dir(self.path_of(&dir))? {
                let child = child?;
                let n = child.file_name();
                let Some(n) = n.to_str() else { continue };
                let key = if base.is_empty() {
                    n.to_owned()
                } else {
                    format!("{base}/{n}")
                };
                self.purge(&child.path(), &key)?;
            }
            Ok(())
        })();
        self.io_outcome(name, r)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    /// `n` parent-directory components, built at run time.
    fn up(n: usize) -> String {
        vec![".."; n].join("/")
    }

    fn v(p: &[&str]) -> Vec<String> {
        p.iter().map(|s| (*s).to_owned()).collect()
    }

    #[test]
    fn names_are_split_or_rejected() {
        assert_eq!(
            split_name(b"./usr//bin/./sh").unwrap(),
            v(&["usr", "bin", "sh"])
        );
        assert!(split_name(b"/etc/passwd").is_err());
        assert!(split_name(b"a/../b").is_err());
        assert!(split_name(b"..").is_err());
        assert!(split_name(b"a\0b").is_err());
        assert!(split_name(&[0xff, 0xfe]).is_err());
        assert!(split_name(b"./").unwrap().is_empty());
    }

    #[test]
    fn links_are_made_relative_and_kept_inside() {
        let usr_lib = v(&["usr", "lib"]);
        assert_eq!(
            rewrite_link(&usr_lib, "/etc/os-release").unwrap(),
            "../../etc/os-release"
        );
        assert_eq!(rewrite_link(&usr_lib, "os-release").unwrap(), "os-release");
        assert_eq!(rewrite_link(&usr_lib, "../share/x").unwrap(), "../share/x");
        assert_eq!(rewrite_link(&usr_lib, "../..").unwrap(), "../..");
        assert_eq!(rewrite_link(&usr_lib, "/").unwrap(), "../..");
        assert_eq!(
            rewrite_link(&usr_lib, &up(3)).unwrap_err(),
            "the link target leaves the image root"
        );
        assert!(rewrite_link(&usr_lib, &format!("{}/etc", up(3))).is_err());
        assert!(rewrite_link(&[], "..").is_err());
        assert!(rewrite_link(&usr_lib, "").is_err());
        assert_eq!(rewrite_link(&[], "/usr/bin").unwrap(), "usr/bin");
        assert_eq!(rewrite_link(&usr_lib, ".").unwrap(), ".");
    }
}
