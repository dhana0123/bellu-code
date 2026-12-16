//! Cross-file name resolution for interprocedural taint (task 21.26,
//! Req 18.9).
//!
//! The [`Linker`] knows every scanned source file and the function names each
//! one defines. Given a call in one file it names the files, and the
//! functions in them, the call can reach:
//!
//! - an imported name or module member (`from helpers import run`,
//!   `import {run} from './helpers'`, a Go package selector, a Java, Kotlin,
//!   C# or PHP class named by its import) is matched against the files by
//!   module path;
//! - a qualified call on a type or module that was not imported
//!   (`Helper.run(x)`) is matched against file names;
//! - a bare name that the caller does not define itself resolves among the
//!   files of the same directory for Go, Java, Kotlin, C#, Ruby and PHP, where
//!   a directory is a package or a require root.
//!
//! Resolution is by name only, as there is no type information: a call that
//! is made on a variable (`obj.run(x)`) is never resolved. A function is
//! looked up by name and arity, like same-file summaries.
use std::cell::RefCell;
use std::collections::{BTreeSet, HashMap, HashSet};

use crate::lang::Language;
use crate::matcher::FileCtx;
use crate::taint::{SumKey, Sums};

/// The most files one module name may resolve to.
const MAX_TARGETS: usize = 8;

const JS_EXTS: &[&str] = &["js", "ts", "tsx", "jsx", "mjs", "cjs"];

/// Which languages share modules: TypeScript imports JavaScript and back.
fn group(l: Language) -> u8 {
    match l {
        Language::JavaScript | Language::TypeScript | Language::Tsx => 0,
        Language::Python => 1,
        Language::Go => 2,
        Language::Java => 3,
        Language::Php => 4,
        Language::Ruby => 5,
        Language::CSharp => 6,
        Language::Kotlin => 7,
        Language::Rust => 8,
        Language::C => 9,
        Language::Cpp => 10,
        Language::Swift => 11,
        Language::Scala => 12,
        Language::Groovy => 13,
        Language::Bash => 14,
        Language::Solidity => 15,
        Language::Apex => 16,
    }
}

/// True for the languages Req 18.9 lists.
pub(crate) fn supports_cross_file(l: Language) -> bool {
    !matches!(
        l,
        Language::Rust
            | Language::C
            | Language::Cpp
            | Language::Swift
            | Language::Scala
            | Language::Groovy
            | Language::Bash
            | Language::Solidity
            | Language::Apex
    )
}

/// Languages whose files of one directory see each other's top-level names.
fn ambient(l: Language) -> bool {
    matches!(
        l,
        Language::Go
            | Language::Java
            | Language::Kotlin
            | Language::CSharp
            | Language::Ruby
            | Language::Php
    )
}

struct Entry {
    language: Language,
    /// Directory components.
    dir: Vec<String>,
    /// File name without extension.
    stem: String,
}

/// Source files of a scan and what each defines.
pub(crate) struct Linker {
    entries: Vec<Entry>,
    defs: Vec<HashSet<String>>,
    by_base: HashMap<String, Vec<usize>>,
}

/// A call with a path: the path through the import table, and as written.
pub(crate) type CallSite = (Option<String>, String);

/// The call sites of a file, deduplicated.
pub(crate) fn call_sites(ctx: &FileCtx) -> Vec<CallSite> {
    let set: BTreeSet<CallSite> = ctx
        .calls
        .iter()
        .filter_map(|c| c.path.as_deref())
        .map(|p| (ctx.raw_target(p), p.to_owned()))
        .collect();
    set.into_iter().collect()
}

/// The exported summaries of the files, by file index.
pub(crate) trait ExportView {
    /// The summaries file `file` exports; `None` when it exports none.
    fn of(&self, file: usize) -> Option<&Sums>;
}
impl ExportView for Vec<Sums> {
    fn of(&self, file: usize) -> Option<&Sums> {
        self.get(file)
    }
}
impl ExportView for HashMap<usize, Sums> {
    fn of(&self, file: usize) -> Option<&Sums> {
        self.get(&file)
    }
}
/// What the analysis of one file may read from other files.
pub(crate) struct Cross<'r> {
    pub importer: usize,
    pub linker: &'r Linker,
    pub exports: &'r dyn ExportView,
    reads: RefCell<ReadSet>,
}
/// The `(target file, summary key)` lookups one analysis made, misses
/// included. Ordered, so it is the same on every run.
pub(crate) type ReadSet = BTreeSet<(usize, SumKey)>;
impl<'r> Cross<'r> {
    pub fn new(importer: usize, linker: &'r Linker, exports: &'r dyn ExportView) -> Self {
        Self {
            importer,
            linker,
            exports,
            reads: RefCell::default(),
        }
    }
    /// Notes that the analysis looked `key` up in `file`'s summaries.
    pub fn record(&self, file: usize, key: &SumKey) {
        self.reads.borrow_mut().insert((file, key.clone()));
    }
    /// The lookups recorded so far; empties the record.
    pub fn take_reads(&self) -> ReadSet {
        std::mem::take(&mut *self.reads.borrow_mut())
    }
}

/// Compares names the way the language spells file and type names.
fn norm(l: Language, s: &str) -> String {
    match l {
        Language::Ruby | Language::Php | Language::CSharp => s
            .chars()
            .filter(|c| *c != '_')
            .flat_map(char::to_lowercase)
            .collect(),
        _ => s.to_owned(),
    }
}

impl Linker {
    /// `files` are relative paths with `/` separators, in a stable order.
    pub fn new(files: &[(&str, Language)]) -> Linker {
        let mut entries = Vec::new();
        let mut by_base: HashMap<String, Vec<usize>> = HashMap::new();
        for (i, (path, language)) in files.iter().enumerate() {
            let (dir, file) = path.rsplit_once('/').unwrap_or(("", path));
            let stem = file.rsplit_once('.').map_or(file, |(s, _)| s);
            let base = if dir.is_empty() {
                stem.to_owned()
            } else {
                format!("{dir}/{stem}")
            };
            by_base.entry(base).or_default().push(i);
            entries.push(Entry {
                language: *language,
                dir: dir
                    .split('/')
                    .filter(|s| !s.is_empty())
                    .map(str::to_owned)
                    .collect(),
                stem: stem.to_owned(),
            });
        }
        Linker {
            defs: vec![HashSet::new(); entries.len()],
            entries,
            by_base,
        }
    }

    pub fn set_defs(&mut self, file: usize, names: HashSet<String>) {
        if let Some(d) = self.defs.get_mut(file) {
            *d = names;
        }
    }

    fn defines(&self, file: usize, name: &str) -> bool {
        self.defs.get(file).is_some_and(|d| d.contains(name))
    }

    /// Files the calls `sites` of `importer` can reach, by name.
    pub fn links(&self, importer: usize, sites: &[CallSite]) -> BTreeSet<usize> {
        let mut out = BTreeSet::new();
        for (raw, written) in sites {
            out.extend(
                self.targets(importer, raw.as_deref(), written)
                    .into_iter()
                    .map(|(f, _)| f),
            );
        }
        out
    }

    /// `(file, function name)` pairs a call may reach. `raw` is the callee
    /// path with its first segment replaced through the import table, `written`
    /// is the path as written.
    pub fn targets(
        &self,
        importer: usize,
        raw: Option<&str>,
        written: &str,
    ) -> Vec<(usize, String)> {
        let Some(me) = self.entries.get(importer) else {
            return Vec::new();
        };
        let lang = me.language;
        if !supports_cross_file(lang) {
            return Vec::new();
        }
        let first = written.split('.').next().unwrap_or(written);
        if matches!(first, "self" | "this" | "cls" | "super" | "$this") {
            return Vec::new();
        }
        let last = written.rsplit('.').next().unwrap_or(written);
        let mut found: Vec<(usize, String)> = Vec::new();
        if let Some(raw) = raw {
            let (module, name) = split_module(lang, raw, last);
            for f in self.resolve_module(importer, &module) {
                found.push((f, name.clone()));
            }
        } else if let Some((module, name)) = written.rsplit_once('.') {
            // A type or module used without an import (same package).
            for f in self.resolve_module(importer, module) {
                found.push((f, name.to_owned()));
            }
        } else if ambient(lang) && !self.defines(importer, written) {
            for (f, e) in self.entries.iter().enumerate() {
                if f != importer && group(e.language) == group(lang) && e.dir == me.dir {
                    found.push((f, written.to_owned()));
                }
            }
        }
        found.retain(|(f, n)| *f != importer && self.defines(*f, n));
        found.sort();
        found.dedup();
        found.truncate(MAX_TARGETS);
        found
    }

    /// Files a module name refers to, seen from `importer`.
    fn resolve_module(&self, importer: usize, module: &str) -> Vec<usize> {
        let me = &self.entries[importer];
        let lang = me.language;
        let g = group(lang);
        let same = |f: &usize| group(self.entries[*f].language) == g;
        let by_path = |cands: Vec<String>| -> Vec<usize> {
            let mut out = Vec::new();
            for c in cands {
                if let Some(v) = self.by_base.get(&c) {
                    out.extend(v.iter().copied().filter(same));
                }
            }
            out.sort_unstable();
            out.dedup();
            out.truncate(MAX_TARGETS);
            out
        };
        if lang == Language::Python && module.starts_with('.') {
            let dots = module.chars().take_while(|c| *c == '.').count();
            let mut base: Vec<&str> = me.dir.iter().map(String::as_str).collect();
            for _ in 1..dots {
                base.pop();
            }
            base.extend(module[dots..].split('.').filter(|s| !s.is_empty()));
            let p = base.join("/");
            let init = if p.is_empty() {
                "__init__".to_owned()
            } else {
                format!("{p}/__init__")
            };
            return by_path(vec![p, init]);
        }
        if g == 0 && module.starts_with('.') {
            let mut parts: Vec<&str> = me.dir.iter().map(String::as_str).collect();
            for seg in module.split('/') {
                match seg {
                    "" | "." => {}
                    ".." => {
                        parts.pop();
                    }
                    s => parts.push(s),
                }
            }
            let mut p = parts.join("/");
            // `./x.js` in TypeScript names `x.ts`.
            if let Some((stem, ext)) = p.rsplit_once('.')
                && JS_EXTS.contains(&ext)
            {
                p = stem.to_owned();
            }
            return by_path(vec![p.clone(), format!("{p}/index")]);
        }
        let go = lang == Language::Go;
        let segs: Vec<&str> = module
            .split(|c| c == '/' || c == '\\' || (!go && c == '.'))
            .filter(|s| !s.is_empty())
            .collect();
        if segs.is_empty() {
            return Vec::new();
        }
        let want: Vec<String> = segs.iter().map(|s| norm(lang, s)).collect();
        let rank_of = |key: &[&str]| -> usize {
            key.iter()
                .rev()
                .zip(want.iter().rev())
                .take_while(|(a, b)| norm(lang, a) == **b)
                .count()
        };
        let mut scored: Vec<(usize, usize)> = Vec::new();
        for (f, e) in self.entries.iter().enumerate() {
            if group(e.language) != g {
                continue;
            }
            let dir: Vec<&str> = e.dir.iter().map(String::as_str).collect();
            let mut with_stem = dir.clone();
            let container = matches!(e.stem.as_str(), "__init__" | "index" | "mod");
            if !container {
                with_stem.push(&e.stem);
            }
            let r = if go {
                rank_of(&dir)
            } else {
                rank_of(&with_stem).max(rank_of(&dir))
            };
            if r > 0 && (go || r == want.len()) {
                scored.push((r, f));
            }
        }
        let best = scored.iter().map(|s| s.0).max().unwrap_or(0);
        let mut out: Vec<usize> = scored
            .into_iter()
            .filter(|s| s.0 == best)
            .map(|s| s.1)
            .collect();
        out.truncate(MAX_TARGETS);
        out
    }
}

/// Splits an alias-resolved callee path into module and member. A path that
/// names only a module (a default import or `require` result called
/// directly) gets the callee's own last segment as member.
fn split_module(lang: Language, raw: &str, written_last: &str) -> (String, String) {
    let ident = |s: &str| !s.is_empty() && !s.contains('/');
    if lang == Language::Python && raw.starts_with('.') {
        let dots = raw.chars().take_while(|c| *c == '.').count();
        let rest = &raw[dots..];
        return match rest.rsplit_once('.') {
            Some((m, n)) => (format!("{}{m}", &raw[..dots]), n.to_owned()),
            None => (raw[..dots].to_owned(), rest.to_owned()),
        };
    }
    match raw.rsplit_once('.') {
        Some((m, n)) if ident(n) && !m.is_empty() && !m.ends_with('.') => {
            let n = if n == "default" { written_last } else { n };
            (m.to_owned(), n.to_owned())
        }
        _ => (raw.to_owned(), written_last.to_owned()),
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn linker(files: &[(&str, Language, &[&str])]) -> Linker {
        let paths: Vec<(&str, Language)> = files.iter().map(|(p, l, _)| (*p, *l)).collect();
        let mut l = Linker::new(&paths);
        for (i, (_, _, defs)) in files.iter().enumerate() {
            l.set_defs(i, defs.iter().map(|s| (*s).to_owned()).collect());
        }
        l
    }

    fn t(l: &Linker, raw: Option<&str>, written: &str) -> Vec<(usize, String)> {
        l.targets(0, raw, written)
    }

    #[test]
    fn python_absolute_and_relative() {
        let l = linker(&[
            ("app/main.py", Language::Python, &[]),
            ("app/helpers.py", Language::Python, &["run"]),
            ("lib/helpers.py", Language::Python, &["run"]),
        ]);
        assert_eq!(t(&l, Some("app.helpers.run"), "run"), [(1, "run".into())]);
        assert_eq!(
            t(&l, Some(".helpers.run"), "helpers.run"),
            [(1, "run".into())]
        );
        assert!(t(&l, Some("nothere.run"), "run").is_empty());
    }

    #[test]
    fn js_relative_and_default() {
        let l = linker(&[
            ("src/a.ts", Language::TypeScript, &[]),
            ("src/util/index.js", Language::JavaScript, &["clean"]),
            ("src/h.ts", Language::TypeScript, &["run"]),
        ]);
        assert_eq!(t(&l, Some("./h.run"), "h.run"), [(2, "run".into())]);
        assert_eq!(t(&l, Some("./h.js.run"), "h.run"), [(2, "run".into())]);
        assert_eq!(
            t(&l, Some("./util.clean"), "util.clean"),
            [(1, "clean".into())]
        );
        assert_eq!(t(&l, Some("./h.default"), "run"), [(2, "run".into())]);
        assert_eq!(t(&l, Some("./h"), "run"), [(2, "run".into())]);
    }

    #[test]
    fn go_package_dir_and_ambient() {
        let l = linker(&[
            ("cmd/main.go", Language::Go, &["main"]),
            ("cmd/util.go", Language::Go, &["helper"]),
            ("internal/db/db.go", Language::Go, &["Query"]),
        ]);
        assert_eq!(
            t(&l, Some("example.com/app/internal/db.Query"), "db.Query"),
            [(2, "Query".into())]
        );
        assert_eq!(t(&l, None, "helper"), [(1, "helper".into())]);
        assert!(t(&l, None, "main").is_empty());
    }

    #[test]
    fn java_import_and_same_package() {
        let l = linker(&[
            ("src/com/x/Main.java", Language::Java, &["go"]),
            ("src/com/x/Helper.java", Language::Java, &["run"]),
            ("src/com/y/Other.java", Language::Java, &["run"]),
        ]);
        assert_eq!(t(&l, None, "Helper.run"), [(1, "run".into())]);
        assert_eq!(
            t(&l, Some("com.y.Other.run"), "Other.run"),
            [(2, "run".into())]
        );
        assert!(t(&l, None, "this.run").is_empty());
    }

    #[test]
    fn ruby_names_ignore_case_and_underscores() {
        let l = linker(&[
            ("app/main.rb", Language::Ruby, &[]),
            ("app/user_helper.rb", Language::Ruby, &["run"]),
        ]);
        assert_eq!(t(&l, None, "UserHelper.run"), [(1, "run".into())]);
        assert_eq!(t(&l, None, "run"), [(1, "run".into())]);
    }
}
