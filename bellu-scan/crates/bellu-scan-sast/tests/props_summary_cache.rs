//! Feature: sast-summaries-once, Property 5: Warm equals cold.
//! For any generated target, a Warm_Scan reports the same findings (with
//! traces and warnings, in the same order) as a Cold_Scan. After editing a
//! random subset of files (replacing a module, adding or removing a
//! definition, changing a body, adding or removing a file), an incremental
//! re-scan against the populated File_Cache reports the same as a scan of
//! the edited content without a cache. Overwriting some cross entries with
//! garbage changes nothing either.
//!
//! The module generator follows tests/props_summaries.rs (several functions
//! per module, same-file chains, cycles and self-calls, Python and JS). Call
//! targets are fixed names (`f{module}_{fn}`) instead of being taken modulo
//! the generated sizes, so an edit to one module leaves the text of the
//! others unchanged; a call to a function or file that does not exist is an
//! unresolved call. Scans run like the Orchestrator (tests/cross_cache.rs):
//! `prepare`, `wants` and `scan_file` per file, then `finish`.
use std::collections::BTreeSet;
use std::fs;
use std::path::{Path, PathBuf};
use std::sync::Arc;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::time::Duration;

use bellu_scan_cache::{Cache, CacheOptions};
use bellu_scan_config::Settings;
use bellu_scan_core::{
    ArtifactStore, Budget, BufferSink, Engine, Interest, NetPolicy, ScanContext,
};
use bellu_scan_finding::{Details, RelPath};
use bellu_scan_rules::{LoadOptions, RulePack};
use bellu_scan_sast::SastEngine;
use bellu_scan_walker::{FileInput, FileMeta};
use proptest::prelude::*;

const LANGS: &str = "[python, javascript, typescript]";
/// Highest module index a call can name; module files are `m0..m5`.
const MODULES: usize = 6;
/// Highest function index a call can name; modules define 1..=3 functions.
const FUNCS: usize = 3;

/// A taint rule from `src()` to `sink_name(arg 0)`, sanitized by `clean`.
fn rule(id: &str, sink_name: &str) -> String {
    format!(
        "id: {id}\ntitle: cross\nlanguages: {LANGS}\nmessage: tainted value reaches sink\nseverity: high\ncwe: [CWE-78]\nowasp: [A03:2021]\nauthor: t\nsource: bellu-code-team\ntaint:\n  sources: [ {{ call: src }} ]\n  sinks: [ {{ call: {sink_name}, arg: 0 }} ]\n  sanitizers: [ {{ call: clean }} ]\nexamples:\n  positive: [\"{sink_name}(src())\\n\"]\n  negative: [\"{sink_name}('a')\\n\"]\n"
    )
}

fn temp_dir(tag: &str) -> PathBuf {
    static N: AtomicUsize = AtomicUsize::new(0);
    let dir = std::env::temp_dir().join(format!(
        "bellu-scan-sumcache-{tag}-{}-{}",
        std::process::id(),
        N.fetch_add(1, Ordering::Relaxed)
    ));
    fs::create_dir_all(&dir).unwrap();
    dir
}

fn context(root: &Path, rules_dir: &Path, depth: u32, cache: Option<Arc<Cache>>) -> ScanContext {
    let pack = RulePack::load(&LoadOptions {
        skip_builtin: true,
        user_dir: Some(rules_dir.to_path_buf()),
        ..LoadOptions::default()
    })
    .unwrap_or_else(|e| panic!("{e}"));
    let selected: BTreeSet<String> = pack.rules().iter().map(|r| r.meta.id.clone()).collect();
    let mut settings = Settings::defaults(None);
    settings.limits.taint_depth = depth;
    ScanContext {
        walk: Default::default(),
        progress: None,
        settings: Arc::new(settings),
        rules: Arc::new(pack),
        selected_rules: Arc::new(selected),
        cache,
        artifacts: Arc::new(ArtifactStore::default()),
        net: NetPolicy {
            offline: true,
            proxy_unix: None,
        },
        target_root: root.to_path_buf(),
    }
}

#[derive(Debug, Clone, Copy)]
enum Lang {
    Python,
    Js,
}

/// How a function uses one callee `g`.
#[derive(Debug, Clone, Copy)]
enum Use {
    /// `g(x)`
    Stmt,
    /// `x = g(x)`: the callee's return flows on.
    Assign,
    /// `sink(g(x))`
    Wrap,
}

/// A call to `f{module}_{fn_}`. The same module, the same function and back
/// edges are allowed, which gives same-file chains, self-calls and cycles.
#[derive(Debug, Clone, Copy)]
struct Call {
    module: usize,
    fn_: usize,
    how: Use,
}

#[derive(Debug, Clone)]
struct Func {
    /// 0: sink(x), 1: sink(clean(x)), 2: sink2(x), 3+: nothing.
    body: u8,
    calls: Vec<Call>,
    /// 0: x, 1: src(), 2: clean(x).
    ret: u8,
}

/// Code outside the module's functions that starts a flow.
#[derive(Debug, Clone, Copy)]
enum Entry {
    /// Top level `g(src())`.
    Call(Call),
    /// Top level `sink(g(src()))`.
    Wrap(Call),
    /// `def go(): sink(g(src()))`.
    Go(Call),
}

#[derive(Debug, Clone)]
struct Module {
    funcs: Vec<Func>,
    entry: Option<Entry>,
    /// Python only: import `f{j}_0` from module `j` and also define a local
    /// `f{j}_0` (sanitizing when the flag is set), called from `shadow_go`.
    shadow: Option<(usize, bool)>,
}

fn name(module: usize, f: usize) -> String {
    format!("f{module}_{f}")
}

fn render(lang: Lang, i: usize, m: &Module) -> (String, String) {
    let mut imports: BTreeSet<(usize, usize)> = BTreeSet::new();
    let mut want = |c: Call| {
        if c.module != i {
            imports.insert((c.module, c.fn_));
        }
        name(c.module, c.fn_)
    };
    let funcs: Vec<(Vec<(String, Use)>, &Func)> = m
        .funcs
        .iter()
        .map(|f| (f.calls.iter().map(|c| (want(*c), c.how)).collect(), f))
        .collect();
    let entry = m.entry.map(|e| match e {
        Entry::Call(c) => format!("{}(src())", want(c)),
        Entry::Wrap(c) => format!("sink({}(src()))", want(c)),
        Entry::Go(c) => format!("go:sink({}(src()))", want(c)),
    });
    let shadow = match lang {
        Lang::Python => m.shadow.filter(|(j, _)| *j != i),
        Lang::Js => None,
    };
    if let Some((j, _)) = shadow {
        imports.insert((j, 0));
    }
    let body = |b: u8| match b {
        0 => Some("sink(x)"),
        1 => Some("sink(clean(x))"),
        2 => Some("sink2(x)"),
        _ => None,
    };
    let ret = |r: u8| match r {
        1 => "src()",
        2 => "clean(x)",
        _ => "x",
    };
    let call = |g: &str, how: Use| match how {
        Use::Stmt => format!("{g}(x)"),
        Use::Assign => format!("x = {g}(x)"),
        Use::Wrap => format!("sink({g}(x))"),
    };
    let mut s = String::new();
    match lang {
        Lang::Python => {
            for (tm, tf) in &imports {
                s += &format!("from pkg.m{tm} import {}\n", name(*tm, *tf));
            }
            if let Some((j, clean)) = shadow {
                let r = if clean { "clean(x)" } else { "x" };
                s += &format!("def {}(x):\n    return {r}\n", name(j, 0));
                s += &format!("def shadow_go():\n    sink({}(src()))\n", name(j, 0));
            }
            for (k, (calls, f)) in funcs.iter().enumerate() {
                s += &format!("def {}(x):\n", name(i, k));
                if let Some(b) = body(f.body) {
                    s += &format!("    {b}\n");
                }
                for (g, how) in calls {
                    s += &format!("    {}\n", call(g, *how));
                }
                s += &format!("    return {}\n", ret(f.ret));
            }
            match entry {
                Some(e) if e.starts_with("go:") => {
                    s += &format!("def go():\n    {}\n", &e[3..]);
                }
                Some(e) => s += &format!("{e}\n"),
                None => {}
            }
            (format!("pkg/m{i}.py"), s)
        }
        Lang::Js => {
            for (tm, tf) in &imports {
                s += &format!("import {{ {} }} from './m{tm}';\n", name(*tm, *tf));
            }
            for (k, (calls, f)) in funcs.iter().enumerate() {
                s += &format!("export function {}(x) {{\n", name(i, k));
                if let Some(b) = body(f.body) {
                    s += &format!("  {b};\n");
                }
                for (g, how) in calls {
                    s += &format!("  {};\n", call(g, *how));
                }
                s += &format!("  return {};\n}}\n", ret(f.ret));
            }
            match entry {
                Some(e) if e.starts_with("go:") => {
                    s += &format!("function go() {{\n  {};\n}}\n", &e[3..]);
                }
                Some(e) => s += &format!("{e};\n"),
                None => {}
            }
            (format!("src/m{i}.js"), s)
        }
    }
}

/// An edit of one module between the first scans and the re-scan.
#[derive(Debug, Clone)]
enum Edit {
    Keep,
    /// A completely new module under the same file name.
    Replace(Module),
    /// Removes the last definition (when more than one is left).
    DropFn,
    /// Appends a definition (up to `FUNCS`).
    AddFn(Func),
    /// Changes the body (sink kind) of one function.
    Body(usize, u8),
    /// Changes the return value of one function.
    Ret(usize, u8),
}

fn apply(m: &Module, e: &Edit) -> Module {
    let mut m = m.clone();
    match e {
        Edit::Keep => {}
        Edit::Replace(n) => m = n.clone(),
        Edit::DropFn => {
            if m.funcs.len() > 1 {
                m.funcs.pop();
            }
        }
        Edit::AddFn(f) => {
            if m.funcs.len() < FUNCS {
                m.funcs.push(f.clone());
            }
        }
        Edit::Body(k, b) => {
            let n = m.funcs.len();
            m.funcs[k % n].body = *b;
        }
        Edit::Ret(k, r) => {
            let n = m.funcs.len();
            m.funcs[k % n].ret = *r;
        }
    }
    m
}

#[derive(Debug, Clone)]
struct Case {
    lang: Lang,
    before: Vec<Module>,
    edits: Vec<Edit>,
    /// A new file `m{len}` added for the re-scan.
    added: Option<Module>,
    /// Index (modulo the module count) of a file removed for the re-scan.
    removed: Option<usize>,
}

impl Case {
    fn files_before(&self) -> Vec<(String, String)> {
        self.before
            .iter()
            .enumerate()
            .map(|(i, m)| render(self.lang, i, m))
            .collect()
    }

    fn files_after(&self) -> Vec<(String, String)> {
        let n = self.before.len();
        let removed = self.removed.map(|r| r % n);
        let mut out: Vec<(String, String)> = self
            .before
            .iter()
            .enumerate()
            .filter(|(i, _)| Some(*i) != removed)
            .map(|(i, m)| render(self.lang, i, &apply(m, &self.edits[i])))
            .collect();
        if let Some(m) = &self.added {
            out.push(render(self.lang, n, m));
        }
        out
    }
}

fn module() -> impl Strategy<Value = Module> {
    let how = prop_oneof![Just(Use::Stmt), Just(Use::Assign), Just(Use::Wrap)];
    let call = (0usize..MODULES, 0usize..FUNCS, how).prop_map(|(module, fn_, how)| Call {
        module,
        fn_,
        how,
    });
    let entry = prop::option::of(prop_oneof![
        call.clone().prop_map(Entry::Call),
        call.clone().prop_map(Entry::Wrap),
        call.prop_map(Entry::Go),
    ]);
    let shadow = prop::option::weighted(0.2, (0usize..MODULES, any::<bool>()));
    (prop::collection::vec(func(), 1..=FUNCS), entry, shadow).prop_map(|(funcs, entry, shadow)| {
        Module {
            funcs,
            entry,
            shadow,
        }
    })
}

fn func() -> impl Strategy<Value = Func> {
    let how = prop_oneof![Just(Use::Stmt), Just(Use::Assign), Just(Use::Wrap)];
    let call = (0usize..MODULES, 0usize..FUNCS, how).prop_map(|(module, fn_, how)| Call {
        module,
        fn_,
        how,
    });
    (0u8..5, prop::collection::vec(call, 0..3), 0u8..3).prop_map(|(body, calls, ret)| Func {
        body,
        calls,
        ret,
    })
}

fn edit() -> impl Strategy<Value = Edit> {
    prop_oneof![
        6 => Just(Edit::Keep),
        1 => module().prop_map(Edit::Replace),
        1 => Just(Edit::DropFn),
        1 => func().prop_map(Edit::AddFn),
        1 => (0usize..FUNCS, 0u8..5).prop_map(|(k, b)| Edit::Body(k, b)),
        1 => (0usize..FUNCS, 0u8..3).prop_map(|(k, r)| Edit::Ret(k, r)),
    ]
}

fn case() -> impl Strategy<Value = Case> {
    (
        prop_oneof![Just(Lang::Python), Just(Lang::Js)],
        prop::collection::vec(module(), 2..MODULES),
        prop::collection::vec(edit(), MODULES),
        prop::option::weighted(0.3, module()),
        prop::option::weighted(0.3, 0usize..MODULES),
    )
        .prop_map(|(lang, before, edits, added, removed)| Case {
            lang,
            before,
            edits,
            added,
            removed,
        })
}

/// Makes the files under `root` match `files` exactly.
fn sync_root(root: &Path, files: &[(String, String)]) {
    let _ = fs::remove_dir_all(root);
    for (path, text) in files {
        let abs = root.join(path);
        fs::create_dir_all(abs.parent().unwrap()).unwrap();
        fs::write(&abs, text).unwrap();
    }
}

/// Scans `files` like the Orchestrator and returns a stable text of every
/// finding (with trace) and warning, per-file and cross-file, in order.
fn run(
    root: &Path,
    rules_dir: &Path,
    depth: u32,
    files: &[(String, String)],
    cache: Option<&Path>,
) -> String {
    sync_root(root, files);
    let cache = cache.map(|d| Arc::new(Cache::open(CacheOptions::new(d))));
    let ctx = context(root, rules_dir, depth, cache);
    let engine = SastEngine::new();
    engine.prepare(&ctx).unwrap();
    let mut per = BufferSink::default();
    for (path, text) in files {
        let input = FileInput {
            meta: FileMeta {
                path: RelPath::parse(path).unwrap(),
                size: text.len() as u64,
                binary: false,
                minified: false,
                vendored: false,
                generated: false,
            },
            abs_path: root.join(path),
            content: Arc::from(text.as_bytes()),
        };
        if engine.wants(&input.meta) == Interest::Skip {
            continue;
        }
        engine
            .scan_file(
                &ctx,
                &input,
                &Budget::new(Duration::from_secs(60)),
                &mut per,
            )
            .unwrap();
    }
    let mut sink = BufferSink::default();
    engine.finish(&ctx, &mut sink).unwrap();
    let mut out = String::new();
    for (tag, s) in [("per", &per), ("cross", &sink)] {
        out += &format!("== {tag}\n");
        for f in &s.findings {
            let f = &f.finding;
            out += &format!(
                "F {} {} {} {:?}\n",
                f.rule_id(),
                f.file().as_str(),
                f.start_line(),
                f.evidence()
            );
            if let Details::Code(d) = f.details() {
                for t in &d.trace {
                    out += &format!("  T {} {} {:?}\n", t.file.as_str(), t.line, t.step);
                }
            }
        }
        for w in &s.warnings {
            out += &format!("W {} {:?} {:?} {}\n", w.code, w.file, w.rule_id, w.message);
        }
    }
    out
}

/// Overwrites the cross entries under `dir` selected by `mask` (the first
/// one always) with garbage or nothing. Returns how many were damaged.
fn damage(dir: &Path, mask: &[bool]) -> usize {
    let mut paths = Vec::new();
    let mut stack = vec![dir.to_path_buf()];
    while let Some(d) = stack.pop() {
        for e in fs::read_dir(&d).unwrap().flatten() {
            let p = e.path();
            if p.is_dir() {
                stack.push(p);
            } else if p.to_string_lossy().contains("cross") {
                paths.push(p);
            }
        }
    }
    paths.sort();
    let mut n = 0;
    for (k, p) in paths.iter().enumerate() {
        if k == 0 || mask[k % mask.len()] {
            let junk: &[u8] = if k % 2 == 0 { b"garbage\x00\xff" } else { b"" };
            fs::write(p, junk).unwrap();
            n += 1;
        }
    }
    n
}

fn listing(files: &[(String, String)]) -> String {
    files.iter().map(|(p, t)| format!("=== {p}\n{t}")).collect()
}

proptest! {
    // Feature: sast-summaries-once, Property 5: Warm equals cold
    // **Validates: Requirements 4.2, 4.3, 4.4, 4.5, 4.6, 4.7**
    #![proptest_config(ProptestConfig::with_cases(100))]
    #[test]
    fn warm_and_incremental_scans_equal_cold_scans(
        case in case(),
        depth in 0u32..=5,
        mask in prop::collection::vec(any::<bool>(), 4),
    ) {
        let root = temp_dir("target");
        let rules_dir = temp_dir("rules");
        let cache_dir = temp_dir("cache");
        fs::write(rules_dir.join("cross.yml"), rule("code.test.cross", "sink")).unwrap();
        fs::write(rules_dir.join("other.yml"), rule("code.test.other", "sink2")).unwrap();
        let before = case.files_before();
        let after = case.files_after();
        let result = (|| {
            let none = run(&root, &rules_dir, depth, &before, None);
            let cold = run(&root, &rules_dir, depth, &before, Some(&cache_dir));
            prop_assert!(
                cold == none,
                "cold with cache differs\n{}\n--- cold\n{cold}\n--- no cache\n{none}",
                listing(&before)
            );
            let warm = run(&root, &rules_dir, depth, &before, Some(&cache_dir));
            prop_assert!(
                warm == cold,
                "warm differs\n{}\n--- warm\n{warm}\n--- cold\n{cold}",
                listing(&before)
            );
            let fresh = run(&root, &rules_dir, depth, &after, None);
            let incremental = run(&root, &rules_dir, depth, &after, Some(&cache_dir));
            prop_assert!(
                incremental == fresh,
                "incremental differs\n--- before\n{}\n--- after\n{}\n--- incremental\n{incremental}\n--- cold\n{fresh}",
                listing(&before),
                listing(&after)
            );
            let damaged = damage(&cache_dir, &mask);
            prop_assert!(damaged > 0, "no cross entries on disk");
            let repaired = run(&root, &rules_dir, depth, &after, Some(&cache_dir));
            prop_assert!(
                repaired == fresh,
                "scan after {damaged} corrupt entries differs\n{}\n--- corrupt\n{repaired}\n--- cold\n{fresh}",
                listing(&after)
            );
            let again = run(&root, &rules_dir, depth, &after, Some(&cache_dir));
            prop_assert!(
                again == fresh,
                "warm after repair differs\n{}\n--- warm\n{again}\n--- cold\n{fresh}",
                listing(&after)
            );
            Ok(())
        })();
        let _ = fs::remove_dir_all(&root);
        let _ = fs::remove_dir_all(&rules_dir);
        let _ = fs::remove_dir_all(&cache_dir);
        result?;
    }
}
