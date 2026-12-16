//! Property 67: user-level config precedence for every option, through the
//! real files (`~/.config/bellu-scan/config.yml` and `.bellu-scan.yml`).
use std::collections::BTreeSet;
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicU64, Ordering};
use std::time::Duration;

use bellu_scan_config::*;
use bellu_scan_finding::{Engine, Severity};
use proptest::prelude::*;
use serde_json::{Map, Value, json};

/// One config layer: every option of the Config_File schema, optional.
#[derive(Debug, Clone, Default)]
struct Layer {
    engines: Option<BTreeSet<Engine>>,
    severity: Option<Severity>,
    include: Option<Vec<String>>,
    exclude: Option<Vec<String>>,
    include_dirs: Option<Vec<String>>,
    rules_dir: Option<String>,
    rules_enable: Option<Vec<String>>,
    rules_disable: Option<Vec<String>>,
    file_size: Option<u64>,
    file_count: Option<u64>,
    taint_depth: Option<u32>,
    taint_budget: Option<u64>,
    regex_budget: Option<u64>,
    rego_budget: Option<u64>,
    cache_dir: Option<String>,
    bskg_url: Option<String>,
    bskg_key: Option<String>,
    cache_ttl: Option<u64>,
    cache_max_mb: Option<u64>,
    osv_fallback: Option<bool>,
    serve_stale: Option<bool>,
    allow: Option<Vec<String>>,
    deny: Option<Vec<String>>,
}

fn list() -> impl Strategy<Value = Option<Vec<String>>> {
    prop::option::of(prop::collection::vec("[a-z]{1,5}(/\\*\\*)?", 0..3))
}
fn dir() -> impl Strategy<Value = Option<String>> {
    prop::option::of("[a-z]{1,6}".prop_map(|d| format!("/abs/{d}")))
}
fn url() -> impl Strategy<Value = Option<String>> {
    prop::option::of("[a-z]{1,8}".prop_map(|h| format!("https://{h}.example/v1")))
}
fn secs() -> impl Strategy<Value = Option<u64>> {
    prop::option::of(1u64..5000)
}

fn layer() -> impl Strategy<Value = Layer> {
    let top = (
        prop::option::of(
            prop::sample::subsequence(Engine::ALL.to_vec(), 1..=Engine::ALL.len())
                .prop_map(|v| v.into_iter().collect::<BTreeSet<_>>()),
        ),
        prop::option::of(prop::sample::select(Severity::ALL.to_vec())),
        list(),
        list(),
        list(),
    );
    let rules = (dir(), list(), list(), dir());
    let limits = (
        prop::option::of(1u64..10_000_000),
        prop::option::of(1u64..1_000_000),
        prop::option::of(1u32..50),
        secs(),
        secs(),
        secs(),
    );
    let vuln = (
        url(),
        prop::option::of("[a-zA-Z0-9]{1,12}"),
        secs(),
        prop::option::of(1u64..1000),
        prop::option::of(any::<bool>()),
        prop::option::of(any::<bool>()),
    );
    let lic = (list(), list());
    (top, rules, limits, vuln, lic).prop_map(|(t, r, l, v, li)| Layer {
        engines: t.0,
        severity: t.1,
        include: t.2,
        exclude: t.3,
        include_dirs: t.4,
        rules_dir: r.0,
        rules_enable: r.1,
        rules_disable: r.2,
        cache_dir: r.3,
        file_size: l.0,
        file_count: l.1,
        taint_depth: l.2,
        taint_budget: l.3,
        regex_budget: l.4,
        rego_budget: l.5,
        bskg_url: v.0,
        bskg_key: v.1,
        cache_ttl: v.2,
        cache_max_mb: v.3,
        osv_fallback: v.4,
        serve_stale: v.5,
        allow: li.0,
        deny: li.1,
    })
}

fn put(m: &mut Map<String, Value>, key: &str, v: Option<Value>) {
    if let Some(v) = v {
        m.insert(key.to_owned(), v);
    }
}
fn section(parts: Vec<(&str, Option<Value>)>) -> Option<Value> {
    let mut m = Map::new();
    for (k, v) in parts {
        put(&mut m, k, v);
    }
    (!m.is_empty()).then_some(Value::Object(m))
}

impl Layer {
    /// The layer as a Config_File. JSON is valid YAML.
    fn to_text(&self) -> String {
        let secs = |v: Option<u64>| v.map(|s| json!(format!("{s}s")));
        let mut m = Map::new();
        put(
            &mut m,
            "engines",
            self.engines
                .as_ref()
                .map(|e| json!(e.iter().map(|x| x.as_str()).collect::<Vec<_>>())),
        );
        put(&mut m, "severity", self.severity.map(|s| json!(s.as_str())));
        put(&mut m, "include", self.include.as_ref().map(|v| json!(v)));
        put(&mut m, "exclude", self.exclude.as_ref().map(|v| json!(v)));
        put(
            &mut m,
            "include_dirs",
            self.include_dirs.as_ref().map(|v| json!(v)),
        );
        put(
            &mut m,
            "rules",
            section(vec![
                ("dir", self.rules_dir.as_ref().map(|v| json!(v))),
                ("enable", self.rules_enable.as_ref().map(|v| json!(v))),
                ("disable", self.rules_disable.as_ref().map(|v| json!(v))),
            ]),
        );
        put(
            &mut m,
            "limits",
            section(vec![
                ("file_size", self.file_size.map(|v| json!(v))),
                ("file_count", self.file_count.map(|v| json!(v))),
                ("taint_depth", self.taint_depth.map(|v| json!(v))),
                ("taint_budget", secs(self.taint_budget)),
                ("regex_budget", secs(self.regex_budget)),
                ("rego_budget", secs(self.rego_budget)),
            ]),
        );
        put(
            &mut m,
            "cache",
            section(vec![("dir", self.cache_dir.as_ref().map(|v| json!(v)))]),
        );
        put(
            &mut m,
            "vuln",
            section(vec![
                ("bskg_url", self.bskg_url.as_ref().map(|v| json!(v))),
                ("bskg_key", self.bskg_key.as_ref().map(|v| json!(v))),
                ("cache_ttl", secs(self.cache_ttl)),
                ("cache_max_mb", self.cache_max_mb.map(|v| json!(v))),
                ("osv_fallback", self.osv_fallback.map(|v| json!(v))),
                ("serve_stale", self.serve_stale.map(|v| json!(v))),
            ]),
        );
        put(
            &mut m,
            "licenses",
            section(vec![
                ("allow", self.allow.as_ref().map(|v| json!(v))),
                ("deny", self.deny.as_ref().map(|v| json!(v))),
            ]),
        );
        Value::Object(m).to_string()
    }
}

#[derive(Debug, Clone, Default)]
struct EnvL {
    bskg_url: Option<String>,
    bskg_key: Option<String>,
    offline: Option<bool>,
    proxy_unix: Option<String>,
}
#[derive(Debug, Clone, Default)]
struct FlagL {
    engines: Option<BTreeSet<Engine>>,
    severity: Option<Severity>,
    enable: Option<Vec<String>>,
    disable: Option<Vec<String>>,
    rules_dir: Option<String>,
    offline: Option<bool>,
    osv_fallback: Option<bool>,
}

fn env_layer() -> impl Strategy<Value = EnvL> {
    (
        url(),
        prop::option::of("[a-zA-Z0-9]{1,12}"),
        prop::option::of(any::<bool>()),
        prop::option::of("[a-z]{1,6}".prop_map(|s| format!("/run/{s}.sock"))),
    )
        .prop_map(|(bskg_url, bskg_key, offline, proxy_unix)| EnvL {
            bskg_url,
            bskg_key,
            offline,
            proxy_unix,
        })
}
fn flag_layer() -> impl Strategy<Value = FlagL> {
    (
        prop::option::of(
            prop::sample::subsequence(Engine::ALL.to_vec(), 1..=Engine::ALL.len())
                .prop_map(|v| v.into_iter().collect::<BTreeSet<_>>()),
        ),
        prop::option::of(prop::sample::select(Severity::ALL.to_vec())),
        list(),
        list(),
        dir(),
        prop::option::of(any::<bool>()),
        prop::option::of(any::<bool>()),
    )
        .prop_map(
            |(engines, severity, enable, disable, rules_dir, offline, osv_fallback)| FlagL {
                engines,
                severity,
                enable,
                disable,
                rules_dir,
                offline,
                osv_fallback,
            },
        )
}

/// First `Some` from highest to lowest priority, else the default.
fn pick<T: Clone>(default: T, lowest_first: &[Option<T>]) -> T {
    lowest_first
        .iter()
        .rev()
        .find_map(Clone::clone)
        .unwrap_or(default)
}
fn pick_opt<T: Clone>(lowest_first: &[Option<T>]) -> Option<T> {
    lowest_first.iter().rev().find_map(Clone::clone)
}

static N: AtomicU64 = AtomicU64::new(0);
struct TempDir(PathBuf);
impl TempDir {
    fn new() -> Self {
        let p = std::env::temp_dir().join(format!(
            "bs-p67-{}-{}",
            std::process::id(),
            N.fetch_add(1, Ordering::Relaxed)
        ));
        std::fs::create_dir_all(&p).unwrap();
        TempDir(p)
    }
}
impl Drop for TempDir {
    fn drop(&mut self) {
        let _ = std::fs::remove_dir_all(&self.0);
    }
}
fn write(path: &Path, text: &str) {
    std::fs::create_dir_all(path.parent().unwrap()).unwrap();
    std::fs::write(path, text).unwrap();
}

proptest! {
    #![proptest_config(ProptestConfig::with_cases(128))]

    // Feature: bellu-scan, Property 67: User-level config precedence
    /// **Validates: Requirements 5.1, 5.2, 5.3, 5.13**
    #[test]
    fn prop67_user_level_config_precedence(
        user in layer(),
        project in layer(),
        env in env_layer(),
        flags in flag_layer(),
        user_present in any::<bool>(),
        project_present in any::<bool>(),
        home_known in any::<bool>(),
    ) {
        let tmp = TempDir::new();
        let home = tmp.0.join("home");
        let target = tmp.0.join("target");
        std::fs::create_dir_all(&home).unwrap();
        std::fs::create_dir_all(&target).unwrap();
        if user_present {
            write(&user_config_path(&home), &user.to_text());
        }
        if project_present {
            write(&target.join(CONFIG_FILE_NAME), &project.to_text());
        }
        let home_opt = home_known.then_some(home.as_path());
        let file = load_config_layers(&target, home_opt).unwrap();

        // A layer that is absent, or a user config without a known home,
        // sets nothing.
        let u = if user_present && home_known { user.clone() } else { Layer::default() };
        let p = if project_present { project.clone() } else { Layer::default() };

        let defaults = Settings::defaults(Some(Path::new("/home/dev")));
        let env_o = EnvOverrides {
            bskg_url: env.bskg_url.clone(),
            bskg_key: env.bskg_key.clone().map(Secret::new),
            offline: env.offline,
            proxy_unix: env.proxy_unix.clone().map(PathBuf::from),
            ..EnvOverrides::default()
        };
        let flags_o = CliOverrides {
            engines: flags.engines.clone(),
            severity: flags.severity,
            rules_enable: flags.enable.clone(),
            rules_disable: flags.disable.clone(),
            rules_dir: flags.rules_dir.clone().map(PathBuf::from),
            offline: flags.offline,
            osv_fallback: flags.osv_fallback,
            ..CliOverrides::default()
        };
        let s = Settings::resolve(defaults.clone(), &file, &env_o, &flags_o);

        // file layers: defaults < user < project; then env, then flags.
        macro_rules! two { ($f:ident) => { [u.$f.clone(), p.$f.clone()] }; }

        prop_assert_eq!(
            &s.engines,
            &pick(defaults.engines.clone(), &[u.engines.clone(), p.engines.clone(), flags.engines.clone()])
        );
        prop_assert_eq!(
            s.severity,
            pick(defaults.severity, &[u.severity, p.severity, flags.severity])
        );
        prop_assert_eq!(&s.include, &pick(defaults.include.clone(), &two!(include)));
        prop_assert_eq!(&s.exclude, &pick(defaults.exclude.clone(), &two!(exclude)));
        prop_assert_eq!(&s.include_dirs, &pick(defaults.include_dirs.clone(), &two!(include_dirs)));
        prop_assert_eq!(
            &s.rules.dir,
            &pick_opt(&[
                u.rules_dir.clone().map(PathBuf::from),
                p.rules_dir.clone().map(PathBuf::from),
                flags_o.rules_dir.clone(),
            ])
        );
        prop_assert_eq!(
            &s.rules.enable,
            &pick(Vec::new(), &[u.rules_enable.clone(), p.rules_enable.clone(), flags.enable.clone()])
        );
        prop_assert_eq!(
            &s.rules.disable,
            &pick(Vec::new(), &[u.rules_disable.clone(), p.rules_disable.clone(), flags.disable.clone()])
        );
        prop_assert_eq!(s.limits.file_size, pick(defaults.limits.file_size, &two!(file_size)));
        prop_assert_eq!(s.limits.file_count, pick(defaults.limits.file_count, &two!(file_count)));
        prop_assert_eq!(s.limits.taint_depth, pick(defaults.limits.taint_depth, &two!(taint_depth)));
        let dur = |v: Option<u64>| v.map(Duration::from_secs);
        prop_assert_eq!(
            s.limits.taint_budget,
            pick(defaults.limits.taint_budget, &[dur(u.taint_budget), dur(p.taint_budget)])
        );
        prop_assert_eq!(
            s.limits.regex_budget,
            pick(defaults.limits.regex_budget, &[dur(u.regex_budget), dur(p.regex_budget)])
        );
        prop_assert_eq!(
            s.limits.rego_budget,
            pick(defaults.limits.rego_budget, &[dur(u.rego_budget), dur(p.rego_budget)])
        );
        prop_assert_eq!(
            &s.cache_dir,
            &pick(
                defaults.cache_dir.clone(),
                &[u.cache_dir.clone().map(PathBuf::from), p.cache_dir.clone().map(PathBuf::from)]
            )
        );
        prop_assert_eq!(
            &s.vuln.bskg_url,
            &pick_opt(&[u.bskg_url.clone(), p.bskg_url.clone(), env.bskg_url.clone()])
        );
        prop_assert_eq!(
            s.vuln.bskg_key.as_ref().map(|k| k.expose().to_owned()),
            pick_opt(&[u.bskg_key.clone(), p.bskg_key.clone(), env.bskg_key.clone()])
        );
        prop_assert_eq!(
            s.vuln.cache_ttl,
            pick(defaults.vuln.cache_ttl, &[dur(u.cache_ttl), dur(p.cache_ttl)])
        );
        prop_assert_eq!(s.vuln.cache_max_mb, pick(defaults.vuln.cache_max_mb, &two!(cache_max_mb)));
        prop_assert_eq!(
            s.vuln.osv_fallback,
            pick(defaults.vuln.osv_fallback, &[u.osv_fallback, p.osv_fallback, flags.osv_fallback])
        );
        prop_assert_eq!(s.vuln.serve_stale, pick(defaults.vuln.serve_stale, &two!(serve_stale)));
        prop_assert_eq!(&s.licenses.allow, &pick(Vec::new(), &two!(allow)));
        prop_assert_eq!(&s.licenses.deny, &pick(Vec::new(), &two!(deny)));
        prop_assert_eq!(s.offline, pick(false, &[env.offline, flags.offline]));
        prop_assert_eq!(&s.proxy_unix, &env_o.proxy_unix.clone());
    }
}
