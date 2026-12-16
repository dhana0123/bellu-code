//! Config_File parsing, located errors and precedence (Requirement 5.1–5.4, 5.13, 14.2, 14.3).

use std::collections::{BTreeSet, HashMap};
use std::path::{Path, PathBuf};
use std::time::Duration;

use bellu_scan_config::*;
use bellu_scan_finding::{Engine, Severity};

const P: &str = "/repo/.bellu-scan.yml";
const HOME: &str = "/home/dev";

fn parse(text: &str) -> Result<ConfigFile, ConfigError> {
    ConfigFile::parse(text, Path::new(P), Some(Path::new(HOME)))
}

fn err(text: &str) -> ConfigError {
    parse(text).expect_err("expected a config error")
}

#[test]
fn full_design_example_parses() {
    let text = r#"
engines: [secrets, sbom, vuln, iac, code]
severity: low
include: ["src/**"]
exclude: ["**/fixtures/**"]
include_dirs: [vendor]
rules: { dir: ./rules, enable: [], disable: [secrets.x] }
limits: { file_size: 2MiB, file_count: 200000, taint_depth: 5, taint_budget: 5s, regex_budget: 1s, rego_budget: 5s }
cache: { dir: ~/.cache/bellu-scan }
vuln: { bskg_url: https://bskg.example/v1, bskg_key: "", cache_ttl: 24h, cache_max_mb: 100, osv_fallback: true }
licenses: { allow: [MIT], deny: [] }
"#;
    let f = parse(text).unwrap();
    assert_eq!(
        f.engines,
        Some(BTreeSet::from([
            Engine::Secrets,
            Engine::Sbom,
            Engine::Vuln,
            Engine::Iac,
            Engine::Code
        ]))
    );
    assert_eq!(f.severity, Some(Severity::Low));
    let rules = f.rules.as_ref().unwrap();
    assert_eq!(rules.dir.as_deref(), Some(Path::new("/repo/./rules")));
    assert_eq!(
        rules.disable.as_deref(),
        Some(&["secrets.x".to_owned()][..])
    );
    let limits = f.limits.as_ref().unwrap();
    assert_eq!(limits.file_size, Some(ByteSize(2 << 20)));
    assert_eq!(
        limits.regex_budget,
        Some(ConfigDuration(Duration::from_secs(1)))
    );
    assert_eq!(
        f.cache.as_ref().unwrap().dir.as_deref(),
        Some(Path::new("/home/dev/.cache/bellu-scan"))
    );
    let vuln = f.vuln.as_ref().unwrap();
    assert_eq!(vuln.bskg_url.as_deref(), Some("https://bskg.example/v1"));
    assert_eq!(vuln.bskg_key, None, "empty key counts as not set");
    assert_eq!(
        vuln.cache_ttl,
        Some(ConfigDuration(Duration::from_secs(86_400)))
    );
    assert_eq!(
        f.licenses.as_ref().unwrap().allow.as_deref(),
        Some(&["MIT".to_owned()][..])
    );
}

#[test]
fn empty_and_comment_only_files_set_nothing() {
    assert_eq!(parse("").unwrap(), ConfigFile::default());
    assert_eq!(parse("# nothing\n\n").unwrap(), ConfigFile::default());
}

#[test]
fn unknown_top_level_key_names_key_line_and_path() {
    let e = err("severity: low\nengnes: [secrets]\n");
    assert_eq!(e.kind, ConfigErrorKind::UnknownKey);
    assert_eq!(e.key.as_deref(), Some("engnes"));
    assert_eq!(e.line, Some(2));
    assert_eq!(e.path, PathBuf::from(P));
    let shown = e.to_string();
    assert!(shown.starts_with("/repo/.bellu-scan.yml:2:"), "{shown}");
    assert!(shown.contains("`engnes`"), "{shown}");
    // Keys are case-sensitive (viper folds case and would accept this).
    assert_eq!(err("SEVERITY: high\n").key.as_deref(), Some("SEVERITY"));
}

#[test]
fn unknown_nested_key_is_dotted() {
    let e = err("limits:\n  file_size: 1MiB\n  file_sise: 2MiB\n");
    assert_eq!(e.kind, ConfigErrorKind::UnknownKey);
    assert_eq!(e.key.as_deref(), Some("limits.file_sise"));
    assert_eq!(e.line, Some(3));
}

#[test]
fn invalid_values_name_key_and_line() {
    let cases: &[(&str, &str, usize)] = &[
        ("severity: severe\n", "severity", 1),
        ("# c\nlimits:\n  file_size: 2XB\n", "limits.file_size", 3),
        ("limits:\n  taint_budget: 5\n", "limits.taint_budget", 2),
        (
            "limits:\n  cross_file_budget: 0s\n",
            "limits.cross_file_budget",
            2,
        ),
        (
            "limits:\n  cross_file_budget: soon\n",
            "limits.cross_file_budget",
            2,
        ),
        (
            "limits:\n  cross_file_engine: fast\n",
            "limits.cross_file_engine",
            2,
        ),
        ("limits:\n  file_count: 0\n", "limits.file_count", 2),
        ("limits:\n  file_count: -3\n", "limits.file_count", 2),
        ("vuln:\n  osv_fallback: \"yes\"\n", "vuln.osv_fallback", 2),
        (
            "vuln:\n  bskg_url: http://bskg.example/v1\n",
            "vuln.bskg_url",
            2,
        ),
        ("vuln:\n  cache_ttl: 0s\n", "vuln.cache_ttl", 2),
        ("engines: []\n", "engines", 1),
        ("engines:\n  - secrets\n  - sast\n", "engines[1]", 3),
        ("include: src/**\n", "include", 1),
    ];
    for (text, key, line) in cases {
        let e = err(text);
        assert_eq!(e.kind, ConfigErrorKind::InvalidValue, "{text}: {e}");
        assert_eq!(e.key.as_deref(), Some(*key), "{text}: {e}");
        assert_eq!(e.line, Some(*line), "{text}: {e}");
        assert!(
            !e.message.contains(" at line "),
            "location is reported separately: {e}"
        );
        assert!(
            !e.message.starts_with(key),
            "key is reported separately: {e}"
        );
    }
}

#[test]
fn invalid_yaml_reports_line_and_path() {
    for (text, line) in [
        ("severity: low\nengines: [secrets\n", 2),
        ("severity: low\n  bad: indent\n", 2),
        ("severity: low\n---\nseverity: high\n", 2),
        ("severity: \"low\n", 1),
    ] {
        let e = err(text);
        assert_eq!(e.kind, ConfigErrorKind::InvalidYaml, "{text}: {e}");
        assert_eq!(e.path, PathBuf::from(P));
        assert_eq!(e.line, Some(line), "{text}: {e}");
    }
}

#[test]
fn duplicate_key_points_at_the_repeat() {
    let e = err("# c\nseverity: low\nengines: [code]\nseverity: high\n");
    assert_eq!(e.kind, ConfigErrorKind::InvalidYaml);
    assert_eq!(e.key.as_deref(), Some("severity"));
    assert_eq!(e.line, Some(4), "{e}");
    let e = err("limits:\n  file_count: 1\n  taint_depth: 2\n  file_count: 3\n");
    assert_eq!(e.key.as_deref(), Some("file_count"));
    assert_eq!(e.line, Some(4), "{e}");
}

#[test]
fn top_level_must_be_a_mapping() {
    let e = err("- secrets\n");
    assert_eq!(e.kind, ConfigErrorKind::InvalidValue);
    assert_eq!(e.line, Some(1));
}

#[test]
fn bskg_key_never_prints() {
    let f = parse("vuln:\n  bskg_key: bskg_live_0123456789abcdef\n").unwrap();
    let dbg = format!("{f:?}");
    assert!(!dbg.contains("0123456789"), "{dbg}");
    let s = Settings::resolve(
        Settings::defaults(None),
        &f,
        &EnvOverrides::default(),
        &CliOverrides::default(),
    );
    assert!(!format!("{s:?}").contains("0123456789"));
    assert_eq!(
        s.vuln.bskg_key.as_ref().unwrap().expose(),
        "bskg_live_0123456789abcdef"
    );
}

#[test]
fn defaults_match_requirements() {
    let d = Settings::defaults(Some(Path::new(HOME)));
    assert_eq!(d.engines, DEFAULT_ENGINES.into_iter().collect());
    assert!(!d.engines.contains(&Engine::License));
    assert_eq!(d.severity, Severity::Info);
    assert_eq!(d.limits.file_size, 2 * 1024 * 1024);
    assert_eq!(d.limits.file_count, 200_000);
    assert_eq!(d.limits.taint_depth, 5);
    assert_eq!(d.limits.taint_budget, Duration::from_secs(5));
    assert_eq!(d.limits.cross_file_budget, None, "no limit by default");
    assert_eq!(d.cache_dir, PathBuf::from("/home/dev/.cache/bellu-scan"));
    assert_eq!(d.vuln.cache_ttl, Duration::from_secs(86_400));
    assert_eq!(d.vuln.cache_max_mb, 100);
    assert!(d.vuln.osv_fallback);
    assert!(!d.vuln.serve_stale);
    assert_eq!(d.vuln.bskg_url, None);
    assert!(!d.offline);
}

#[test]
fn precedence_defaults_file_env_flags() {
    let defaults = Settings::defaults(Some(Path::new(HOME)));
    let file = parse(
        "severity: medium\nengines: [secrets, code]\nrules: { disable: [a] }\n\
         vuln: { bskg_url: https://file.example/v1, bskg_key: filekey, osv_fallback: true }\n",
    )
    .unwrap();

    // Defaults only.
    let s = Settings::resolve(
        defaults.clone(),
        &ConfigFile::default(),
        &EnvOverrides::default(),
        &CliOverrides::default(),
    );
    assert_eq!(s, defaults);

    // File over defaults; untouched options keep defaults.
    let s = Settings::resolve(
        defaults.clone(),
        &file,
        &EnvOverrides::default(),
        &CliOverrides::default(),
    );
    assert_eq!(s.severity, Severity::Medium);
    assert_eq!(s.engines, BTreeSet::from([Engine::Secrets, Engine::Code]));
    assert_eq!(s.rules.disable, vec!["a".to_owned()]);
    assert_eq!(s.limits, defaults.limits);
    assert_eq!(s.vuln.bskg_key.as_ref().unwrap().expose(), "filekey");

    // Env over file.
    let vars: HashMap<&str, &str> = HashMap::from([
        (ENV_BSKG_KEY, "envkey"),
        (ENV_BSKG_URL, "https://env.example/v1"),
        (ENV_OFFLINE, "true"),
        (ENV_PROXY_UNIX, "/run/bellu/proxy.sock"),
    ]);
    let env = EnvOverrides::from_lookup(|k| vars.get(k).map(|v| v.to_string())).unwrap();
    let s = Settings::resolve(defaults.clone(), &file, &env, &CliOverrides::default());
    assert_eq!(s.vuln.bskg_key.as_ref().unwrap().expose(), "envkey");
    assert_eq!(s.vuln.bskg_url.as_deref(), Some("https://env.example/v1"));
    assert!(s.offline);
    assert_eq!(s.proxy_unix, Some(PathBuf::from("/run/bellu/proxy.sock")));

    // Flags over everything.
    let flags = CliOverrides {
        engines: Some(BTreeSet::from([Engine::Iac])),
        severity: Some(Severity::High),
        rules_disable: Some(vec![]),
        osv_fallback: Some(false),
        rules_dir: Some(PathBuf::from("/flag/rules")),
        ..CliOverrides::default()
    };
    let s = Settings::resolve(defaults, &file, &env, &flags);
    assert_eq!(s.severity, Severity::High);
    assert_eq!(s.engines, BTreeSet::from([Engine::Iac]));
    assert!(
        s.rules.disable.is_empty(),
        "a flag list replaces the file list"
    );
    assert!(!s.vuln.osv_fallback);
    assert_eq!(s.rules.dir, Some(PathBuf::from("/flag/rules")));
}

#[test]
fn env_values_are_validated() {
    let lookup = |pairs: &'static [(&'static str, &'static str)]| {
        move |k: &str| {
            pairs
                .iter()
                .find(|(n, _)| *n == k)
                .map(|(_, v)| v.to_string())
        }
    };
    assert_eq!(
        EnvOverrides::from_lookup(lookup(&[(ENV_OFFLINE, "1")]))
            .unwrap()
            .offline,
        Some(true)
    );
    assert_eq!(
        EnvOverrides::from_lookup(lookup(&[(ENV_OFFLINE, "TRUE")]))
            .unwrap()
            .offline,
        Some(true)
    );
    assert_eq!(
        EnvOverrides::from_lookup(lookup(&[(ENV_OFFLINE, "0")]))
            .unwrap()
            .offline,
        Some(false)
    );
    assert_eq!(
        EnvOverrides::from_lookup(lookup(&[(ENV_OFFLINE, "")])).unwrap(),
        EnvOverrides::default()
    );
    assert_eq!(
        EnvOverrides::from_lookup(lookup(&[(ENV_OFFLINE, "yes")]))
            .unwrap_err()
            .var,
        ENV_OFFLINE
    );
    assert_eq!(
        EnvOverrides::from_lookup(lookup(&[(ENV_BSKG_URL, "ftp://x")]))
            .unwrap_err()
            .var,
        ENV_BSKG_URL
    );
    assert!(
        EnvOverrides::from_lookup(lookup(&[(ENV_BSKG_URL, "http://localhost:8080/v1")])).is_ok()
    );
    assert!(EnvOverrides::from_lookup(lookup(&[(ENV_BSKG_URL, "http://[::1]:8080/v1")])).is_ok());
    assert!(EnvOverrides::from_lookup(lookup(&[(ENV_BSKG_URL, "https://user@host/v1")])).is_err());
    assert_eq!(
        EnvOverrides::from_lookup(lookup(&[(ENV_PROXY_UNIX, "rel.sock")]))
            .unwrap_err()
            .var,
        ENV_PROXY_UNIX
    );
    let e = EnvOverrides::from_lookup(lookup(&[(ENV_BSKG_KEY, "zzSECRETzz")])).unwrap();
    assert!(!format!("{e:?}").contains("zzSECRETzz"));
    assert_eq!(e.bskg_key.unwrap().expose(), "zzSECRETzz");
}

#[test]
fn layers_user_then_project() {
    let tmp = std::env::temp_dir().join(format!("bellu-scan-config-test-{}", std::process::id()));
    let home = tmp.join("home");
    let root = tmp.join("repo");
    std::fs::create_dir_all(home.join(".config/bellu-scan")).unwrap();
    std::fs::create_dir_all(&root).unwrap();

    // No files at all.
    assert_eq!(
        load_config_layers(&root, Some(&home)).unwrap(),
        ConfigFile::default()
    );

    std::fs::write(
        user_config_path(&home),
        "severity: high\nlimits: { file_count: 10, taint_depth: 3 }\n",
    )
    .unwrap();
    std::fs::write(root.join(CONFIG_FILE_NAME), "limits:\n  file_count: 20\n").unwrap();
    let f = load_config_layers(&root, Some(&home)).unwrap();
    assert_eq!(f.severity, Some(Severity::High));
    let limits = f.limits.unwrap();
    assert_eq!(limits.file_count.map(|n| n.get()), Some(20), "project wins");
    assert_eq!(
        limits.taint_depth.map(|n| n.get()),
        Some(3),
        "user value kept for unset project key"
    );

    // An error in the user file names that file.
    std::fs::write(user_config_path(&home), "\nbogus: 1\n").unwrap();
    let e = load_config_layers(&root, Some(&home)).unwrap_err();
    assert_eq!(e.path, user_config_path(&home));
    assert_eq!(e.line, Some(2));
    assert_eq!(e.key.as_deref(), Some("bogus"));

    std::fs::remove_dir_all(&tmp).unwrap();
}

#[test]
fn serve_stale_is_opt_in_from_the_file() {
    let defaults = Settings::defaults(Some(Path::new(HOME)));
    assert!(!defaults.vuln.serve_stale);
    let on = parse("vuln: { serve_stale: true }\n").unwrap();
    assert_eq!(on.vuln.as_ref().and_then(|v| v.serve_stale), Some(true));
    assert!(parse("vuln: { serve_stale: \"yes\" }\n").is_err());
}

#[test]
fn cross_file_budget_precedence_and_env_error() {
    let file: ConfigFile = parse("limits:\n  cross_file_budget: 30s\n").unwrap();
    let defaults = Settings::defaults(Some(Path::new(HOME)));
    let none = EnvOverrides::default();
    let s = Settings::resolve(defaults.clone(), &file, &none, &CliOverrides::default());
    assert_eq!(s.limits.cross_file_budget, Some(Duration::from_secs(30)));
    let env =
        EnvOverrides::from_lookup(|k| (k == ENV_CROSS_FILE_BUDGET).then(|| "45s".to_string()))
            .unwrap();
    let s = Settings::resolve(defaults.clone(), &file, &env, &CliOverrides::default());
    assert_eq!(s.limits.cross_file_budget, Some(Duration::from_secs(45)));
    let flags = CliOverrides {
        cross_file_budget: Some(Duration::from_secs(60)),
        ..CliOverrides::default()
    };
    let s = Settings::resolve(defaults, &file, &env, &flags);
    assert_eq!(s.limits.cross_file_budget, Some(Duration::from_secs(60)));
    let e = EnvOverrides::from_lookup(|k| (k == ENV_CROSS_FILE_BUDGET).then(|| "5".to_string()))
        .unwrap_err();
    assert_eq!(e.var, ENV_CROSS_FILE_BUDGET);
    assert!(
        e.message.contains("limits.cross_file_budget"),
        "{}",
        e.message
    );
}
#[test]
fn cross_file_engine_parse_precedence_and_errors() {
    let defaults = Settings::defaults(Some(Path::new(HOME)));
    assert_eq!(defaults.limits.cross_file_engine, CrossEngine::Summaries);
    assert_eq!(CrossEngine::parse("summaries"), Ok(CrossEngine::Summaries));
    assert_eq!(CrossEngine::parse("reference"), Ok(CrossEngine::Reference));
    let none = EnvOverrides::default();
    let file: ConfigFile = parse("limits:\n  cross_file_engine: reference\n").unwrap();
    let s = Settings::resolve(defaults.clone(), &file, &none, &CliOverrides::default());
    assert_eq!(s.limits.cross_file_engine, CrossEngine::Reference);
    let env = EnvOverrides::from_lookup(|k| {
        (k == ENV_CROSS_FILE_ENGINE).then(|| "summaries".to_string())
    })
    .unwrap();
    let s = Settings::resolve(defaults.clone(), &file, &env, &CliOverrides::default());
    assert_eq!(s.limits.cross_file_engine, CrossEngine::Summaries);
    let flags = CliOverrides {
        cross_file_engine: Some(CrossEngine::Reference),
        ..CliOverrides::default()
    };
    let s = Settings::resolve(defaults, &file, &env, &flags);
    assert_eq!(s.limits.cross_file_engine, CrossEngine::Reference);
    let e = EnvOverrides::from_lookup(|k| (k == ENV_CROSS_FILE_ENGINE).then(|| "fast".to_string()))
        .unwrap_err();
    assert_eq!(e.var, ENV_CROSS_FILE_ENGINE);
    for text in [
        e.message.clone(),
        CrossEngine::parse("Reference").unwrap_err(),
    ] {
        assert!(text.contains("limits.cross_file_engine"), "{text}");
        assert!(text.contains("summaries or reference"), "{text}");
    }
    let fe = err("limits:\n  cross_file_engine: fast\n");
    assert!(
        fe.message.contains("summaries") && fe.message.contains("reference"),
        "{fe}"
    );
}
