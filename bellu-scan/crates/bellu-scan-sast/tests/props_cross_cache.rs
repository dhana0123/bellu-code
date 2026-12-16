//! Feature: sast-cross-file-speed, Property 2: Warm cache equals cold cache.
//! Cold, warm and damaged-cache scans give identical findings (with traces),
//! and every scan leaves a valid cross entry for each linked file.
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
use bellu_scan_finding::{Details, RelPath, content_digest, sha256_hex};
use bellu_scan_rules::{LoadOptions, RulePack};
use bellu_scan_sast::{SastEngine, test_hooks};
use bellu_scan_walker::{FileInput, FileMeta};
use proptest::prelude::*;

const LANGS: &str = "[python, javascript, typescript]";

fn rule() -> String {
    format!(
        "id: code.test.cross\ntitle: cross\nlanguages: {LANGS}\nmessage: tainted value reaches sink\nseverity: high\ncwe: [CWE-78]\nowasp: [A03:2021]\nauthor: t\nsource: bellu-code-team\ntaint:\n  sources: [ {{ call: src }} ]\n  sinks: [ {{ call: sink, arg: 0 }} ]\n  sanitizers: [ {{ call: clean }} ]\nexamples:\n  positive: [\"sink(src())\\n\"]\n  negative: [\"sink('a')\\n\"]\n"
    )
}

fn temp_dir(tag: &str) -> PathBuf {
    static N: AtomicUsize = AtomicUsize::new(0);
    let dir = std::env::temp_dir().join(format!(
        "bellu-scan-warm-{tag}-{}-{}",
        std::process::id(),
        N.fetch_add(1, Ordering::Relaxed)
    ));
    fs::create_dir_all(&dir).unwrap();
    dir
}

fn context(root: PathBuf, rules_dir: PathBuf, cache: Arc<Cache>) -> ScanContext {
    let pack = RulePack::load(&LoadOptions {
        skip_builtin: true,
        user_dir: Some(rules_dir),
        ..LoadOptions::default()
    })
    .unwrap_or_else(|e| panic!("{e}"));
    let selected: BTreeSet<String> = pack.rules().iter().map(|r| r.meta.id.clone()).collect();
    ScanContext {
        walk: Default::default(),
        settings: Arc::new(Settings::defaults(None)),
        rules: Arc::new(pack),
        selected_rules: Arc::new(selected),
        cache: Some(cache),
        artifacts: Arc::new(ArtifactStore::default()),
        net: NetPolicy {
            offline: true,
            proxy_unix: None,
        },
        target_root: root,
        progress: None,
    }
}

/// One generated module `m{i}` defining `f{i}(x)`.
#[derive(Debug, Clone)]
struct Module {
    /// 0: sink(x), 1: sink(clean(x)), 2: only forwards to callees.
    kind: u8,
    /// Indices (taken modulo the module count) of called functions.
    callees: Vec<usize>,
    /// Top-level call `f_j(src())`.
    entry: Option<usize>,
}

#[derive(Debug, Clone, Copy)]
enum Lang {
    Python,
    Js,
}

fn render(lang: Lang, i: usize, m: &Module, n: usize) -> (String, String) {
    let callees: BTreeSet<usize> = m
        .callees
        .iter()
        .map(|c| c % n)
        .filter(|c| *c != i)
        .collect();
    let entry = m.entry.map(|e| e % n).filter(|e| *e != i);
    let imports: BTreeSet<usize> = callees.iter().copied().chain(entry).collect();
    let mut s = String::new();
    match lang {
        Lang::Python => {
            for j in &imports {
                s += &format!("from pkg.m{j} import f{j}\n");
            }
            s += &format!("def f{i}(x):\n");
            match m.kind {
                0 => s += "    sink(x)\n",
                1 => s += "    sink(clean(x))\n",
                _ => {}
            }
            for c in &callees {
                s += &format!("    f{c}(x)\n");
            }
            s += "    return x\n";
            if let Some(e) = entry {
                s += &format!("f{e}(src())\n");
            }
            (format!("pkg/m{i}.py"), s)
        }
        Lang::Js => {
            for j in &imports {
                s += &format!("import {{ f{j} }} from './m{j}';\n");
            }
            s += &format!("export function f{i}(x) {{\n");
            match m.kind {
                0 => s += "  sink(x);\n",
                1 => s += "  sink(clean(x));\n",
                _ => {}
            }
            for c in &callees {
                s += &format!("  f{c}(x);\n");
            }
            s += "  return x;\n}\n";
            if let Some(e) = entry {
                s += &format!("f{e}(src());\n");
            }
            (format!("src/m{i}.js"), s)
        }
    }
}

fn target() -> impl Strategy<Value = Vec<(String, String)>> {
    let module = (
        0u8..3,
        prop::collection::vec(0usize..8, 0..3),
        prop::option::of(0usize..8),
    )
        .prop_map(|(kind, callees, entry)| Module {
            kind,
            callees,
            entry,
        });
    (
        prop_oneof![Just(Lang::Python), Just(Lang::Js)],
        prop::collection::vec(module, 2..=6),
    )
        .prop_map(|(lang, mods)| {
            let n = mods.len();
            mods.iter()
                .enumerate()
                .map(|(i, m)| render(lang, i, m, n))
                .collect()
        })
}

/// Stable text of the findings (with traces) and warnings, and the number of
/// Round-1 analyses the scan ran.
fn run(
    root: &Path,
    rules_dir: &Path,
    cache_dir: &Path,
    files: &[(String, String)],
) -> (String, usize) {
    let cache = Arc::new(Cache::open(CacheOptions::new(cache_dir)));
    let ctx = context(root.to_path_buf(), rules_dir.to_path_buf(), cache);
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
    let r0 = test_hooks::cross_round1_count();
    let mut sink = BufferSink::default();
    engine.finish(&ctx, &mut sink).unwrap();
    let round1 = test_hooks::cross_round1_count() - r0;
    let mut out = String::new();
    for f in &sink.findings {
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
    for w in &sink.warnings {
        out += &format!("W {} {:?} {:?} {}\n", w.code, w.file, w.rule_id, w.message);
    }
    (out, round1)
}

fn all_files(dir: &Path) -> Vec<PathBuf> {
    let mut out = Vec::new();
    let mut stack = vec![dir.to_path_buf()];
    while let Some(d) = stack.pop() {
        for e in fs::read_dir(&d).into_iter().flatten().flatten() {
            let p = e.path();
            if p.is_dir() {
                stack.push(p);
            } else {
                out.push(p);
            }
        }
    }
    out.sort();
    out
}

/// The cross entry file of `rel` under `cache_dir`.
fn cross_file(cache_dir: &Path, rel: &str) -> Option<PathBuf> {
    let name = format!("{}.code.cross.json", sha256_hex(rel.as_bytes()));
    all_files(cache_dir)
        .into_iter()
        .find(|p| p.file_name().is_some_and(|n| n.to_string_lossy() == name))
}

/// Decodes the sealed entry: the checksum matches and the JSON is an entry
/// object. Returns the entry value.
fn decode(path: &Path) -> Option<serde_json::Value> {
    let text = fs::read_to_string(path).ok()?;
    let rest = text.strip_prefix("{\"sha256\":\"")?;
    let (sum, rest) = rest.split_once("\",\"entry\":")?;
    let body = rest.strip_suffix('}')?;
    (sha256_hex(body.as_bytes()) == sum)
        .then(|| serde_json::from_str(body).ok())
        .flatten()
}

fn reseal(path: &Path, entry: &serde_json::Value) {
    let body = entry.to_string();
    let text = format!(
        "{{\"sha256\":\"{}\",\"entry\":{body}}}",
        sha256_hex(body.as_bytes())
    );
    fs::write(path, text).unwrap();
}

/// Applies damage `mode` (0 keeps the entry) to the cross entry at `path`.
fn damage(path: &Path, mode: u8) {
    match mode {
        1 => {
            let bytes = fs::read(path).unwrap();
            fs::write(path, &bytes[..bytes.len() / 2]).unwrap();
        }
        2 => fs::write(path, b"garbage").unwrap(),
        m @ 3..=5 => {
            let mut e = decode(path).expect("entry valid before rekeying");
            let field = ["file_digest", "engine_version", "rules_hash"][usize::from(m - 3)];
            e[field] = serde_json::Value::String("other-key".into());
            reseal(path, &e);
        }
        _ => {}
    }
}

/// After a scan every file has a sealed entry made for its current content,
/// and all entries share one engine version and rules hash.
fn assert_entries_valid(cache_dir: &Path, files: &[(String, String)]) -> Result<(), TestCaseError> {
    let mut common: Option<(String, String)> = None;
    for (path, text) in files {
        let p = cross_file(cache_dir, path);
        prop_assert!(p.is_some(), "no cross entry for {path}");
        let e = decode(&p.unwrap());
        prop_assert!(e.is_some(), "undecodable cross entry for {path}");
        let e = e.unwrap();
        let digest = content_digest(text.as_bytes());
        prop_assert_eq!(e["file_digest"].as_str(), Some(digest.as_str()));
        prop_assert_eq!(e["engine"].as_str(), Some("code"));
        let key = (
            e["engine_version"].as_str().unwrap_or_default().to_owned(),
            e["rules_hash"].as_str().unwrap_or_default().to_owned(),
        );
        prop_assert!(key.0 != "other-key" && key.1 != "other-key");
        match &common {
            None => common = Some(key),
            Some(c) => prop_assert_eq!(c, &key),
        }
    }
    Ok(())
}

proptest! {
    // Feature: sast-cross-file-speed, Property 2: Warm cache equals cold cache
    // **Validates: Requirements 4.2, 4.3, 4.4**
    #![proptest_config(ProptestConfig::with_cases(100))]
    #[test]
    fn warm_cold_and_damaged_caches_agree(
        files in target(),
        modes in prop::collection::vec(0u8..6, 6),
    ) {
        let root = temp_dir("target");
        let rules_dir = temp_dir("rules");
        let cache_dir = temp_dir("cache");
        fs::write(rules_dir.join("cross.yml"), rule()).unwrap();
        for (path, text) in &files {
            let abs = root.join(path);
            fs::create_dir_all(abs.parent().unwrap()).unwrap();
            fs::write(&abs, text).unwrap();
        }
        let result = (|| {
            let (cold, _) = run(&root, &rules_dir, &cache_dir, &files);
            assert_entries_valid(&cache_dir, &files)?;
            let (warm, warm_round1) = run(&root, &rules_dir, &cache_dir, &files);
            prop_assert_eq!(&warm, &cold);
            prop_assert_eq!(warm_round1, 0, "warm scan reanalyzed Round 1");
            assert_entries_valid(&cache_dir, &files)?;
            for (i, (path, _)) in files.iter().enumerate() {
                damage(&cross_file(&cache_dir, path).unwrap(), modes[i % modes.len()]);
            }
            let (damaged, _) = run(&root, &rules_dir, &cache_dir, &files);
            prop_assert_eq!(&damaged, &cold);
            assert_entries_valid(&cache_dir, &files)?;
            // Entries written by the damaged run are usable again.
            let (again, again_round1) = run(&root, &rules_dir, &cache_dir, &files);
            prop_assert_eq!(&again, &cold);
            prop_assert_eq!(again_round1, 0);
            // A scan against an empty cache matches too.
            let empty = temp_dir("empty");
            let (fresh, _) = run(&root, &rules_dir, &empty, &files);
            let _ = fs::remove_dir_all(&empty);
            prop_assert_eq!(&fresh, &cold);
            Ok(())
        })();
        let _ = fs::remove_dir_all(&root);
        let _ = fs::remove_dir_all(&rules_dir);
        let _ = fs::remove_dir_all(&cache_dir);
        result?;
    }
}
