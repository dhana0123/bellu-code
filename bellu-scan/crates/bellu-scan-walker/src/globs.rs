//! Ignore_File path globs (Requirement 7.3).

use globset::{GlobBuilder, GlobSet, GlobSetBuilder};

use crate::WalkError;

/// Compiled Ignore_File path globs, matched against Target-relative `/`
/// paths.
///
/// Syntax, close to `.gitignore` without negation:
/// - `*` and `?` stay inside one path segment, `**` crosses segments,
///   `[...]` and `{a,b}` work as in `globset`.
/// - A leading `./` is dropped. A leading `/` anchors the glob at the Target
///   root. A glob with no other `/` matches at any depth (`*.log` is
///   `**/*.log`).
/// - A trailing `/` makes the glob match a directory and everything below it.
/// - A directory is pruned when a glob matches its path, or when a glob ends
///   in `/**` and the part before it matches the directory path.
#[derive(Debug, Clone)]
pub struct IgnoreGlobs {
    files: GlobSet,
    dirs: GlobSet,
    empty: bool,
}

impl Default for IgnoreGlobs {
    fn default() -> Self {
        IgnoreGlobs {
            files: GlobSet::empty(),
            dirs: GlobSet::empty(),
            empty: true,
        }
    }
}

impl IgnoreGlobs {
    /// Compiles the globs. Blank entries are ignored.
    pub fn new<S: AsRef<str>>(patterns: &[S]) -> Result<Self, WalkError> {
        let mut files = GlobSetBuilder::new();
        let mut dirs = GlobSetBuilder::new();
        let mut any = false;
        for raw in patterns {
            let raw = raw.as_ref();
            let Some((pattern, dir_only)) = normalize(raw) else {
                continue;
            };
            any = true;
            let add = |b: &mut GlobSetBuilder, p: &str| -> Result<(), WalkError> {
                let glob = GlobBuilder::new(p)
                    .literal_separator(true)
                    .backslash_escape(true)
                    .build()
                    .map_err(|e| WalkError::InvalidGlob {
                        pattern: raw.to_owned(),
                        message: e.kind().to_string(),
                    })?;
                b.add(glob);
                Ok(())
            };
            if dir_only {
                add(&mut dirs, &pattern)?;
                add(&mut files, &format!("{pattern}/**"))?;
            } else {
                add(&mut files, &pattern)?;
                add(&mut dirs, &pattern)?;
                if let Some(prefix) = pattern.strip_suffix("/**")
                    && !prefix.is_empty()
                {
                    add(&mut dirs, prefix)?;
                }
            }
        }
        let build = |b: GlobSetBuilder| {
            b.build().map_err(|e| WalkError::InvalidGlob {
                pattern: patterns
                    .iter()
                    .map(|p| p.as_ref())
                    .collect::<Vec<_>>()
                    .join(", "),
                message: e.to_string(),
            })
        };
        Ok(IgnoreGlobs {
            files: build(files)?,
            dirs: build(dirs)?,
            empty: !any,
        })
    }

    pub fn is_empty(&self) -> bool {
        self.empty
    }

    /// True when a file at this Target-relative path is ignored.
    pub fn matches_file(&self, rel: &str) -> bool {
        !self.empty && self.files.is_match(rel)
    }

    /// True when the directory at this Target-relative path is pruned.
    pub fn matches_dir(&self, rel: &str) -> bool {
        !self.empty && self.dirs.is_match(rel)
    }
}

/// Returns the anchored glob and whether it is directory-only.
fn normalize(raw: &str) -> Option<(String, bool)> {
    let mut p = raw.trim();
    while let Some(rest) = p.strip_prefix("./") {
        p = rest;
    }
    let dir_only = p.len() > 1 && p.ends_with('/');
    let p = p.trim_end_matches('/');
    let (anchored, p) = match p.strip_prefix('/') {
        Some(rest) => (true, rest),
        None => (false, p),
    };
    if p.is_empty() {
        return None;
    }
    let pattern = if anchored || p.contains('/') {
        p.to_owned()
    } else {
        format!("**/{p}")
    };
    Some((pattern, dir_only))
}

#[cfg(test)]
mod tests {
    use super::*;

    fn g(p: &[&str]) -> IgnoreGlobs {
        IgnoreGlobs::new(p).unwrap()
    }

    #[test]
    fn bare_name_matches_at_any_depth() {
        let m = g(&["*.log"]);
        assert!(m.matches_file("a.log"));
        assert!(m.matches_file("x/y/a.log"));
        assert!(!m.matches_file("a.log.txt"));
    }

    #[test]
    fn star_stays_in_one_segment() {
        let m = g(&["src/*.rs"]);
        assert!(m.matches_file("src/a.rs"));
        assert!(!m.matches_file("src/x/a.rs"));
    }

    #[test]
    fn leading_slash_anchors() {
        let m = g(&["/secret.txt"]);
        assert!(m.matches_file("secret.txt"));
        assert!(!m.matches_file("x/secret.txt"));
    }

    #[test]
    fn double_star_suffix_prunes_directory() {
        let m = g(&["**/testdata/**"]);
        assert!(m.matches_dir("a/testdata"));
        assert!(m.matches_dir("testdata"));
        assert!(m.matches_file("a/testdata/x.json"));
        assert!(!m.matches_file("a/testdata.json"));
    }

    #[test]
    fn trailing_slash_is_directory_only() {
        let m = g(&["fixtures/"]);
        assert!(m.matches_dir("fixtures"));
        assert!(m.matches_dir("a/fixtures"));
        assert!(m.matches_file("a/fixtures/x"));
        assert!(!m.matches_file("a/fixtures"));
    }

    #[test]
    fn dot_slash_and_blank_entries() {
        let m = g(&["", "  ", "./docs/**"]);
        assert!(m.matches_dir("docs"));
        assert!(!m.is_empty());
        assert!(g(&["", "/"]).is_empty());
    }

    #[test]
    fn invalid_glob_is_an_error() {
        let err = IgnoreGlobs::new(&["a/[b"]).unwrap_err();
        assert!(matches!(err, WalkError::InvalidGlob { ref pattern, .. } if pattern == "a/[b"));
    }

    mod props {
        use super::*;
        use proptest::prelude::*;

        const EXTS: &[&str] = &["conf", "cfg", "tpl", "dat", "ini"];
        const DIRS: &[&str] = &["src", "conf", "deploy"];

        type Shape = (String, fn(&str, &str, &str) -> bool, String, String);

        /// `(glob text, selects, dir, ext)`: the model of each glob shape, written
        /// without the glob library. `*` stays in one segment and a glob
        /// with no `/` matches at any depth.
        fn shape() -> impl Strategy<Value = Shape> {
            let ext = prop::sample::select(EXTS).prop_map(str::to_owned);
            let dir = prop::sample::select(DIRS).prop_map(str::to_owned);
            prop_oneof![
                ext.clone().prop_map(|e| (
                    format!("*.{e}"),
                    (|p: &str, _d: &str, e: &str| p
                        .rsplit('/')
                        .next()
                        .is_some_and(|b| b.ends_with(&format!(".{e}"))))
                        as fn(&str, &str, &str) -> bool,
                    String::new(),
                    e
                )),
                dir.clone().prop_map(|d| (
                    format!("{d}/**"),
                    (|p: &str, d: &str, _e: &str| {
                        p.strip_prefix(&format!("{d}/"))
                            .is_some_and(|r| !r.is_empty())
                    }) as fn(&str, &str, &str) -> bool,
                    d,
                    String::new()
                )),
                (dir.clone(), ext.clone()).prop_map(|(d, e)| (
                    format!("{d}/*.{e}"),
                    (|p: &str, d: &str, e: &str| {
                        p.strip_prefix(&format!("{d}/"))
                            .is_some_and(|r| !r.contains('/') && r.ends_with(&format!(".{e}")))
                    }) as fn(&str, &str, &str) -> bool,
                    d,
                    e
                )),
                (dir, ext).prop_map(|(d, e)| (
                    format!("{d}/**/*.{e}"),
                    (|p: &str, d: &str, e: &str| {
                        p.starts_with(&format!("{d}/")) && p.ends_with(&format!(".{e}"))
                    }) as fn(&str, &str, &str) -> bool,
                    d,
                    e
                )),
            ]
        }

        fn path() -> impl Strategy<Value = String> {
            (
                prop_oneof![
                    Just(String::new()),
                    prop::sample::select(DIRS).prop_map(|d| format!("{d}/")),
                    prop::sample::select(DIRS).prop_map(|d| format!("{d}/deep/")),
                    prop::sample::select(DIRS).prop_map(|d| format!("x/{d}/")),
                ],
                "[a-z]{1,3}",
                prop::sample::select(EXTS),
            )
                .prop_map(|(d, s, e)| format!("{d}{s}.{e}"))
        }

        proptest! {
            #![proptest_config(ProptestConfig::with_cases(256))]

            // Feature: bellu-scan, Property 78: Generic-mode glob scoping
            /// **Validates: Requirements 20.3**
            #[test]
            fn prop78_walker_globs_select_the_modelled_paths(
                shape in shape(),
                paths in prop::collection::vec(path(), 1..8),
            ) {
                let (text, selects, dir, ext) = shape;
                let m = IgnoreGlobs::new(&[text.as_str()]).unwrap();
                for p in &paths {
                    prop_assert_eq!(m.matches_file(p), selects(p, &dir, &ext), "{} on {}", text, p);
                }
            }
        }
    }
}
