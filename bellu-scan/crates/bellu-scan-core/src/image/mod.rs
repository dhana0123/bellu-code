//! Container images and root file systems as Targets (Requirement 27.1, 27.6,
//! 27.7, 27.9 to 27.11).
//!
//! [`unpack_image`] reads a `docker save` or OCI layout tarball (optionally
//! gzip-compressed), applies its layers in order to a private scratch
//! directory and returns the merged root file system. The Engines then scan
//! that directory like any other Target, so a Finding names a path inside the
//! image. Nothing from the image is executed: files are only written and read.
//!
//! The scratch directory is removed when the [`Unpacked`] value is dropped,
//! on every return path and on a panic that unwinds. It is not removed when
//! the process is killed by a signal.
//!
//! The readers are our own (gzip, tar, manifests) and stream, so a layer need
//! not fit in memory. Reference: see the study note
//! `~/scanner-ref/notes/images.md`.

#![cfg_attr(not(unix), allow(dead_code))]

pub mod base;
#[cfg(unix)]
pub mod daemon;
mod gzip;
pub mod http1;
mod layout;
pub mod reference;
mod tar;
pub mod tarwrite;

#[cfg(unix)]
mod extract;

use std::cell::{Cell, RefCell};
use std::collections::HashMap;
use std::fmt;
use std::io::{self, BufRead, BufReader, Read};
use std::path::{Path, PathBuf};
use std::rc::Rc;

use bellu_scan_finding::Warning;
use sha2::{Digest as _, Sha256};

use crate::exit::ExitCode;

pub use base::{BaseImage, WARN_BASE_IMAGE_UNKNOWN};
pub use layout::WARN_IMAGE_MANIFEST;
pub use reference::Reference;

#[cfg(unix)]
pub use extract::WARN_IMAGE_ENTRY_SKIPPED;
#[cfg(not(unix))]
pub const WARN_IMAGE_ENTRY_SKIPPED: &str = "image_entry_skipped";

/// Warning code: the image or root file system has no readable os-release
/// file, so OS package matching is skipped (Req 27.7).
pub const WARN_OS_RELEASE_MISSING: &str = "os_release_missing";

/// Bounds for unpacking one image.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ImageLimits {
    /// Bytes of decompressed layer data, all layers together. Also bounds the
    /// expansion of a gzip-compressed archive.
    pub max_total_bytes: u64,
    /// File system entries (files, directories, links, whiteouts), all layers.
    pub max_entries: usize,
    /// Path components of one entry.
    pub max_depth: usize,
    /// Layers of the image.
    pub max_layers: usize,
}

impl Default for ImageLimits {
    fn default() -> Self {
        ImageLimits {
            max_total_bytes: 4 * 1024 * 1024 * 1024,
            max_entries: 1_000_000,
            max_depth: 128,
            max_layers: 256,
        }
    }
}

/// Why an image could not be unpacked.
#[derive(Debug)]
pub enum ImageError {
    /// The file is not a Docker or OCI image archive; the caller may treat it
    /// as an ordinary file.
    NotAnImage,
    /// The archive or a layer is damaged: truncated, bad checksum, bad
    /// digest. `layer` is the layer digest; `None` for the outer archive.
    Corrupt {
        layer: Option<String>,
        reason: String,
    },
    /// The archive is not a usable image (no manifest, bad JSON).
    Invalid(String),
    /// A layer uses a format that is not supported (zstd, bzip2).
    Unsupported { layer: String, reason: String },
    /// A bound of [`ImageLimits`] was exceeded.
    Limit(String),
    /// The scratch directory or the archive could not be used.
    Io(String),
}

impl ImageError {
    /// Exit code 2 for a bad input (Req 27.10); 3 when bellu-scan itself could
    /// not do its work.
    pub fn exit_code(&self) -> ExitCode {
        match self {
            ImageError::Io(_) => ExitCode::Internal,
            _ => ExitCode::Usage,
        }
    }
}

impl fmt::Display for ImageError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            ImageError::NotAnImage => f.write_str("not a Docker or OCI image archive"),
            ImageError::Corrupt {
                layer: Some(l),
                reason,
            } => {
                write!(f, "corrupt image layer {l}: {reason}")
            }
            ImageError::Corrupt {
                layer: None,
                reason,
            } => {
                write!(f, "corrupt image archive: {reason}")
            }
            ImageError::Invalid(m) => write!(f, "invalid image archive: {m}"),
            ImageError::Unsupported { layer, reason } => {
                write!(f, "unsupported image layer {layer}: {reason}")
            }
            ImageError::Limit(m) => write!(f, "image is too large to unpack: {m}"),
            ImageError::Io(m) => write!(f, "cannot unpack image: {m}"),
        }
    }
}

impl std::error::Error for ImageError {}

/// One layer of an unpacked image, base layer first.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct LayerInfo {
    /// `sha256:<hex>` of the uncompressed layer when the config gives it,
    /// otherwise the digest or the name of the blob.
    pub digest: String,
    /// The `created_by` text of the layer's history entry, when known.
    pub created_by: Option<String>,
}

/// The scratch directory; removed on drop.
struct Scratch(PathBuf);

impl Scratch {
    fn create() -> io::Result<Scratch> {
        let base = std::env::temp_dir();
        let nanos = std::time::SystemTime::now()
            .duration_since(std::time::UNIX_EPOCH)
            .map_or(0, |d| d.subsec_nanos());
        for attempt in 0..100u32 {
            let p = base.join(format!(
                "bellu-scan-image-{}-{nanos:08x}-{attempt}",
                std::process::id()
            ));
            match make_private_dir(&p) {
                Ok(()) => return Ok(Scratch(p)),
                Err(e) if e.kind() == io::ErrorKind::AlreadyExists => {}
                Err(e) => return Err(e),
            }
        }
        Err(io::Error::new(
            io::ErrorKind::AlreadyExists,
            "no free scratch directory name",
        ))
    }
}

#[cfg(unix)]
fn make_private_dir(p: &Path) -> io::Result<()> {
    use std::os::unix::fs::DirBuilderExt;
    std::fs::DirBuilder::new().mode(0o700).create(p)
}

#[cfg(not(unix))]
fn make_private_dir(p: &Path) -> io::Result<()> {
    std::fs::create_dir(p)
}

impl Drop for Scratch {
    fn drop(&mut self) {
        let _ = std::fs::remove_dir_all(&self.0);
    }
}

/// A private scratch directory for something fetched before it is unpacked (a
/// pulled or exported archive). Removed on drop, like the unpack directory.
pub struct FetchDir(Scratch);

impl FetchDir {
    pub fn create() -> io::Result<FetchDir> {
        Scratch::create().map(FetchDir)
    }

    pub fn path(&self) -> &Path {
        &self.0.0
    }
}

/// An unpacked image. Dropping it deletes the scratch directory, so keep it
/// alive for as long as the scan reads `root()`.
pub struct Unpacked {
    // Field order matters for nothing: the directory is removed in `Drop` of
    // `Scratch`, after the scan has stopped using the path.
    _scratch: Scratch,
    root: PathBuf,
    name: String,
    layers: Vec<LayerInfo>,
    warnings: Vec<Warning>,
    owner: HashMap<String, u32>,
    base: Option<BaseImage>,
}

impl Unpacked {
    /// The merged root file system.
    pub fn root(&self) -> &Path {
        &self.root
    }
    /// The image name (first repo tag, reference name, or the file name).
    pub fn name(&self) -> &str {
        &self.name
    }
    /// The layers, base first.
    pub fn layers(&self) -> &[LayerInfo] {
        &self.layers
    }
    /// Warnings from unpacking (skipped entries, manifest notes).
    pub fn warnings(&self) -> &[Warning] {
        &self.warnings
    }
    /// The base image the image config declares (task 21.48), if any.
    pub fn base(&self) -> Option<&BaseImage> {
        self.base.as_ref()
    }
    /// The layer that last wrote `path` (relative to the root, `/`-separated).
    pub fn layer_of(&self, path: &str) -> Option<&LayerInfo> {
        self.owner
            .get(path)
            .and_then(|i| self.layers.get(usize::try_from(*i).ok()?))
    }
}

impl fmt::Debug for Unpacked {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.debug_struct("Unpacked")
            .field("root", &self.root)
            .field("name", &self.name)
            .field("layers", &self.layers.len())
            .finish()
    }
}

/// Reads the image archive `src`, applies its layers and returns the merged
/// file system. [`ImageError::NotAnImage`] when `src` is some other file.
#[cfg(unix)]
pub fn unpack_image(src: &Path, limits: &ImageLimits) -> Result<Unpacked, ImageError> {
    let scratch =
        Scratch::create().map_err(|e| ImageError::Io(format!("scratch directory: {e}")))?;
    let outer = layout::Outer::open(src, &scratch.0, limits)?;
    let plan = layout::plan(&outer, src, limits)?;
    let root = scratch.0.join("rootfs");
    {
        use std::os::unix::fs::DirBuilderExt;
        std::fs::DirBuilder::new()
            .mode(0o755)
            .create(&root)
            .map_err(|e| ImageError::Io(format!("scratch directory: {e}")))?;
    }
    let budget = Rc::new(Cell::new(limits.max_total_bytes));
    let mut ex = extract::Extractor::new(root.clone(), limits);
    let mut layers = Vec::new();
    for (i, layer) in plan.layers.iter().enumerate() {
        let label = layer.label();
        ex.begin_layer(u32::try_from(i).unwrap_or(u32::MAX), &label);
        apply_layer(&outer, layer, &label, &mut ex, &budget, limits)?;
        layers.push(LayerInfo {
            digest: label,
            created_by: layer.created_by.clone(),
        });
    }
    ex.finish();
    let mut warnings = plan.warnings;
    warnings.append(&mut ex.warnings);
    let owner = std::mem::take(&mut ex.owner);
    Ok(Unpacked {
        _scratch: scratch,
        root,
        name: plan.name,
        layers,
        warnings,
        owner,
        base: plan.base,
    })
}

/// Unpacking needs a Unix host (symbolic links, file modes).
#[cfg(not(unix))]
pub fn unpack_image(_src: &Path, _limits: &ImageLimits) -> Result<Unpacked, ImageError> {
    Err(ImageError::Unsupported {
        layer: "image".to_owned(),
        reason: "unpacking an image needs a Unix host; unpack it elsewhere and scan the directory with --rootfs".to_owned(),
    })
}

#[cfg(unix)]
fn apply_layer(
    outer: &layout::Outer,
    layer: &layout::LayerRef,
    label: &str,
    ex: &mut extract::Extractor<'_>,
    budget: &Rc<Cell<u64>>,
    limits: &ImageLimits,
) -> Result<(), ImageError> {
    let corrupt = |reason: String| ImageError::Corrupt {
        layer: Some(label.to_owned()),
        reason,
    };
    let Some(stored) = outer.size_of(&layer.blob) else {
        return Err(corrupt(format!(
            "the archive has no file `{}` for this layer",
            layer.blob
        )));
    };
    if let Some(want) = layer.blob_size
        && want != stored
    {
        return Err(corrupt(format!(
            "the layer blob has {stored} bytes, the manifest says {want}"
        )));
    }
    let file = outer
        .open_blob(&layer.blob)
        .map_err(|e| ImageError::Io(format!("{}: {e}", layer.blob)))?;
    let raw_digest = layer
        .blob_digest
        .as_deref()
        .and_then(sha256_of)
        .map(|w| (w, Digest::new()));
    let raw = HashRead::new(file, raw_digest.as_ref().map(|(_, d)| d.clone()));
    let mut buf = BufReader::with_capacity(64 * 1024, raw);
    let head = buf.fill_buf().map_err(|e| read_err(&e, label, limits))?;
    let stream: Box<dyn Read> = if head.starts_with(&[0x1f, 0x8b]) {
        Box::new(gzip::GzipReader::new(buf))
    } else if head.starts_with(&[0x28, 0xb5, 0x2f, 0xfd]) {
        return Err(ImageError::Unsupported {
            layer: label.to_owned(),
            reason: "zstd-compressed layers are not supported".to_owned(),
        });
    } else if head.starts_with(b"BZh") {
        return Err(ImageError::Unsupported {
            layer: label.to_owned(),
            reason: "bzip2-compressed layers are not supported".to_owned(),
        });
    } else {
        Box::new(buf)
    };
    let diff = layer
        .diff_id
        .as_deref()
        .and_then(sha256_of)
        .map(|w| (w, Digest::new()));
    let hashed = HashRead::new(stream, diff.as_ref().map(|(_, d)| d.clone()));
    let mut tar = tar::TarReader::new(Limited::new(hashed, budget.clone()));
    loop {
        match tar.next() {
            Ok(Some(h)) => ex.entry(&mut tar, &h)?,
            Ok(None) => break,
            Err(e) => return Err(read_err(&e, label, limits)),
        }
    }
    // The rest of the stream (padding, the gzip trailer) is read so that the
    // checksums and both digests cover every byte.
    let mut rest = tar.into_inner();
    io::copy(&mut rest, &mut io::sink()).map_err(|e| read_err(&e, label, limits))?;
    for (what, check) in [("blob", &raw_digest), ("diff ID", &diff)] {
        if let Some((want, d)) = check {
            let got = d.finish();
            if got != *want {
                return Err(corrupt(format!(
                    "the {what} digest does not match: expected sha256:{want}, computed sha256:{got}"
                )));
            }
        }
    }
    Ok(())
}

fn sha256_of(digest: &str) -> Option<String> {
    let h = digest.strip_prefix("sha256:")?;
    (h.len() == 64 && h.bytes().all(|b| b.is_ascii_hexdigit())).then(|| h.to_ascii_lowercase())
}

pub(crate) fn hex(bytes: &[u8]) -> String {
    use std::fmt::Write as _;
    bytes
        .iter()
        .fold(String::with_capacity(bytes.len() * 2), |mut s, b| {
            let _ = write!(s, "{b:02x}");
            s
        })
}

/// A bound was hit while reading; carried inside an `io::Error`.
#[derive(Debug)]
struct LimitHit;

impl fmt::Display for LimitHit {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str("size limit reached")
    }
}

impl std::error::Error for LimitHit {}

/// Maps an error from reading a layer stream.
pub(crate) fn read_err(e: &io::Error, label: &str, limits: &ImageLimits) -> ImageError {
    if e.get_ref().is_some_and(|i| i.is::<LimitHit>()) {
        return ImageError::Limit(format!(
            "more than {} bytes of layer data",
            limits.max_total_bytes
        ));
    }
    match e.kind() {
        io::ErrorKind::InvalidData | io::ErrorKind::UnexpectedEof => ImageError::Corrupt {
            layer: Some(label.to_owned()),
            reason: e.to_string(),
        },
        _ => ImageError::Io(format!("layer {label}: {e}")),
    }
}

/// Maps an error from expanding the outer archive.
pub(crate) fn read_err_outer(e: &io::Error, limits: &ImageLimits) -> ImageError {
    if e.get_ref().is_some_and(|i| i.is::<LimitHit>()) {
        return ImageError::Limit(format!(
            "the archive expands to more than {} bytes",
            limits.max_total_bytes
        ));
    }
    match e.kind() {
        io::ErrorKind::InvalidData | io::ErrorKind::UnexpectedEof => ImageError::Corrupt {
            layer: None,
            reason: e.to_string(),
        },
        _ => ImageError::Io(e.to_string()),
    }
}

/// Fails with [`LimitHit`] once a shared byte budget is used up.
pub(crate) struct Limited<R> {
    inner: R,
    budget: Rc<Cell<u64>>,
}

impl<R> Limited<R> {
    pub(crate) fn new(inner: R, budget: Rc<Cell<u64>>) -> Self {
        Limited { inner, budget }
    }
}

impl<R: Read> Read for Limited<R> {
    fn read(&mut self, buf: &mut [u8]) -> io::Result<usize> {
        let left = self.budget.get();
        if left == 0 {
            // At the limit: only a clean end of the stream is acceptable.
            let mut probe = [0u8; 1];
            return match self.inner.read(&mut probe)? {
                0 => Ok(0),
                _ => Err(io::Error::other(LimitHit)),
            };
        }
        let k = usize::try_from(left).map_or(buf.len(), |l| l.min(buf.len()));
        let n = self.inner.read(&mut buf[..k])?;
        self.budget.set(left - n as u64);
        Ok(n)
    }
}

/// A SHA-256 shared between a reader and the code that checks it.
#[derive(Clone)]
pub(crate) struct Digest(Rc<RefCell<Sha256>>);

impl Digest {
    fn new() -> Self {
        Digest(Rc::new(RefCell::new(Sha256::new())))
    }
    fn finish(&self) -> String {
        hex(&self.0.borrow().clone().finalize())
    }
}

/// Feeds every byte read to an optional digest.
struct HashRead<R> {
    inner: R,
    digest: Option<Digest>,
}

impl<R> HashRead<R> {
    fn new(inner: R, digest: Option<Digest>) -> Self {
        HashRead { inner, digest }
    }
}

impl<R: Read> Read for HashRead<R> {
    fn read(&mut self, buf: &mut [u8]) -> io::Result<usize> {
        let n = self.inner.read(buf)?;
        if let Some(d) = &self.digest {
            d.0.borrow_mut().update(&buf[..n]);
        }
        Ok(n)
    }
}

/// Whether the file system at `root` has a readable os-release file
/// (`etc/os-release`, then `usr/lib/os-release`), looked up inside `root`:
/// a link that leaves it does not count, and the host's file is never read
/// (Req 27.6, 27.7).
pub fn has_os_release(root: &Path) -> bool {
    let Ok(real_root) = std::fs::canonicalize(root) else {
        return false;
    };
    ["etc/os-release", "usr/lib/os-release"].iter().any(|rel| {
        std::fs::canonicalize(real_root.join(rel))
            .ok()
            .filter(|p| p.starts_with(&real_root))
            .and_then(|p| std::fs::metadata(p).ok())
            .is_some_and(|m| m.is_file() && m.len() > 0)
    })
}

/// The warning for a root file system without os-release (Req 27.7).
pub fn os_release_warning() -> Warning {
    Warning::new(
        WARN_OS_RELEASE_MISSING,
        "no readable /etc/os-release or /usr/lib/os-release; OS package matching is skipped",
    )
}

#[cfg(all(test, unix))]
mod tests;
