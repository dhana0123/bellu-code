//! `bellu-scan-walker`: the parallel file Walker of bellu-scan (Requirement 7,
//! criteria 1 and 3 to 9).
//!
//! The Walker traverses a Target with `ignore`'s parallel walker, honours
//! `.gitignore`, `.ignore` and the Ignore_File path globs, prunes noise
//! directories, applies the size and file-count limits, keeps symbolic links
//! inside the Target, classifies each file (binary, minified, vendored,
//! generated), and reports every result as a [`WalkEvent`].
//!
//! Design notes and the reference study live in `~/scanner-ref/notes/walker.md`.
//!
//! The crate knows nothing about Settings: the core maps its Settings into a
//! plain [`WalkOptions`].

mod classify;
mod exclude;
mod git;
mod globs;
mod walk;

use std::fmt;
use std::num::NonZeroUsize;
use std::path::PathBuf;
use std::sync::Arc;

use bellu_scan_finding::RelPath;

pub use classify::{
    BINARY_SNIFF_LEN, GENERATED_DIRS, MINIFIED_MAX_AVG_LINE, MINIFIED_MAX_FIRST_LINE,
    MINIFIED_MIN_SIZE, NOISE_DIRS, TEST_DIRS, VENDORED_DIRS, is_binary, is_minified, is_test_file,
};
pub use exclude::Exclusions;
pub use git::{GitError, GitMode, GitSelection, companion_lockfiles};
pub use globs::IgnoreGlobs;
pub use walk::{WalkOutput, walk, walk_sorted};

/// Default file size limit: 2 MiB (Requirement 7.6).
pub const DEFAULT_MAX_FILE_SIZE: u64 = 2 * 1024 * 1024;
/// Default file-count limit (Requirement 7.8).
pub const DEFAULT_MAX_FILES: usize = 200_000;

/// Warning code: the file-count limit stopped the walk (Requirement 7.8).
pub const WARN_FILE_LIMIT_REACHED: &str = "file_limit_reached";
/// Warning code: a path below the Target is not valid UTF-8 and was skipped.
pub const WARN_NON_UTF8_PATH: &str = "non_utf8_path";
/// Warning code: the walk hit an error that has no Target-relative path.
pub const WARN_WALK_ERROR: &str = "walk_error";
/// Warning code: a `.gitignore` or `.ignore` file could not be fully parsed.
pub const WARN_IGNORE_FILE_ERROR: &str = "ignore_file_error";

/// Walker inputs. Every field has the documented default.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct WalkOptions {
    /// Worker threads; `None` means one per logical CPU (Requirement 7.1).
    pub threads: Option<NonZeroUsize>,
    /// Files larger than this many bytes are skipped as `too_large`.
    pub max_file_size: u64,
    /// At most this many files are walked; one more stops the walk with
    /// warning `file_limit_reached`.
    pub max_files: usize,
    /// Maximum directory depth below the Target (the Target is depth 0);
    /// `None` means unlimited.
    pub max_depth: Option<usize>,
    /// Noise directories to walk anyway (Requirement 7.4). An entry without
    /// `/` matches every directory with that name; an entry with `/` matches
    /// the one directory at that Target-relative path.
    pub include_dirs: Vec<String>,
    /// Path globs from the Ignore_File (see [`IgnoreGlobs`] for the syntax).
    pub ignore_globs: Vec<String>,
    /// When non-empty, only files matching one of these globs (same syntax
    /// as `ignore_globs`) are walked. An ignore glob still wins. Directories
    /// are never pruned by an include glob.
    pub include_globs: Vec<String>,
    /// When set, only these files are walked (`--diff`, `--staged`). The
    /// other filters still apply, so the result is the full walk restricted
    /// to the selection; staged files are read from the git index.
    pub select: Option<GitSelection>,
    /// The Target is an unpacked image or a root file system (Requirement 27):
    /// `.gitignore` and `.ignore` files in it are not read (they come from the
    /// image, not from the user), only `.git` is a noise directory (so
    /// `node_modules`, `vendor`, `build` and the like are walked and marked
    /// vendored or generated), and the walk stays on the file system of the
    /// Target, so mounts such as `/proc` are not entered.
    pub root_filesystem: bool,
    /// Skip test and demo code: directories in [`TEST_DIRS`] (unless named in
    /// `include_dirs`) and files whose name marks a test ([`is_test_file`]).
    /// Not applied to a root file system.
    pub skip_tests: bool,
}

impl Default for WalkOptions {
    fn default() -> Self {
        WalkOptions {
            threads: None,
            max_file_size: DEFAULT_MAX_FILE_SIZE,
            max_files: DEFAULT_MAX_FILES,
            max_depth: None,
            include_dirs: Vec::new(),
            ignore_globs: Vec::new(),
            include_globs: Vec::new(),
            select: None,
            root_filesystem: false,
            skip_tests: false,
        }
    }
}

impl WalkOptions {
    /// The thread count the walk uses.
    pub fn effective_threads(&self) -> usize {
        self.threads
            .or_else(|| std::thread::available_parallelism().ok())
            .map_or(1, NonZeroUsize::get)
    }
}

/// Classification of one walked file.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct FileMeta {
    /// Target-relative `/` path, normalized once by the Walker.
    pub path: RelPath,
    /// Size in bytes of the content that was read.
    pub size: u64,
    /// The first 8 KiB hold a NUL byte (Requirement 7.5). Only Engines that
    /// declare binary interest should receive such a file.
    pub binary: bool,
    /// Text that looks minified (see [`is_minified`]).
    pub minified: bool,
    /// The file lies below a `node_modules` or `vendor` directory that the
    /// options included explicitly.
    pub vendored: bool,
    /// The file lies below a `dist`, `build` or `target` directory that the
    /// options included explicitly, or its name has a `.min.` part.
    pub generated: bool,
}

/// One walked file with its content.
#[derive(Debug, Clone)]
pub struct FileInput {
    pub meta: FileMeta,
    /// Absolute path used to read the file (below the canonical Target).
    pub abs_path: PathBuf,
    /// The whole file content (at most the size limit).
    pub content: Arc<[u8]>,
}

/// Reason a file is listed in the report's `skipped` list.
#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Hash)]
pub enum SkipReason {
    TooLarge,
    Unreadable,
    SymlinkOutsideTarget,
    /// Never emitted by the Walker: the core uses it for a binary file that
    /// no selected Engine wants.
    Binary,
}

impl SkipReason {
    pub fn as_str(self) -> &'static str {
        match self {
            SkipReason::TooLarge => "too_large",
            SkipReason::Unreadable => "unreadable",
            SkipReason::SymlinkOutsideTarget => "symlink_outside_target",
            SkipReason::Binary => "binary",
        }
    }
}

impl fmt::Display for SkipReason {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(self.as_str())
    }
}

/// A file the Walker did not pass on, with the reason.
#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Hash)]
pub struct Skipped {
    pub file: RelPath,
    pub reason: SkipReason,
}

/// A non-fatal walk problem.
#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Hash)]
pub struct WalkWarning {
    /// Stable code, one of the `WARN_*` constants.
    pub code: &'static str,
    pub message: String,
    pub file: Option<RelPath>,
}

/// One result of the walk.
#[derive(Debug, Clone)]
pub enum WalkEvent {
    File(FileInput),
    Skipped(Skipped),
    Warning(WalkWarning),
}

/// Counts for a finished walk.
#[derive(Debug, Clone, Copy, Default, PartialEq, Eq)]
pub struct WalkSummary {
    /// `File` events emitted.
    pub files: usize,
    /// Total bytes of emitted file content.
    pub bytes: u64,
    /// `Skipped` events emitted.
    pub skipped: usize,
    /// `Warning` events emitted.
    pub warnings: usize,
    /// The file-count limit stopped the walk.
    pub file_limit_reached: bool,
    /// Threads the walk used.
    pub threads: usize,
}

/// Error that prevents the walk from starting.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum WalkError {
    /// The Target does not exist or cannot be resolved.
    Target { path: PathBuf, message: String },
    /// An Ignore_File glob does not compile.
    InvalidGlob { pattern: String, message: String },
}

impl fmt::Display for WalkError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            WalkError::Target { path, message } => {
                write!(f, "cannot walk target {}: {message}", path.display())
            }
            WalkError::InvalidGlob { pattern, message } => {
                write!(f, "invalid ignore glob {pattern:?}: {message}")
            }
        }
    }
}

impl std::error::Error for WalkError {}
