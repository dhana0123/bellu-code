//! Property tests for settings precedence, located config and Ignore_File
//! errors, Ignore_File round trip and matching, inline suppression scope and
//! vulnerability ignore expiry (design.md Properties 17–21).

use std::collections::{BTreeMap, BTreeSet};
use std::num::NonZeroU32;
use std::path::{Path, PathBuf};

use bellu_scan_config::*;
use bellu_scan_finding::{
    AdvisorySource, CodeDetails, Details, Engine, Finding, FingerprintSource, LineRange,
    NewFinding, RelPath, Severity, SuppressionSource, VulnerabilityDetails,
};
use proptest::prelude::*;
use proptest::sample::subsequence;

const CFG: &str = "/repo/.bellu-scan.yml";
const IGN: &str = "/repo/.bellu-scan-ignore";
const HOME: &str = "/home/dev";

// ------------------------------------------------------------ generators

fn severity() -> impl Strategy<Value = Severity> {
    proptest::sample::select(Severity::ALL.to_vec())
}

fn engines() -> impl Strategy<Value = BTreeSet<Engine>> {
    subsequence(Engine::ALL.to_vec(), 1..=Engine::ALL.len()).prop_map(|v| v.into_iter().collect())
}

fn url() -> impl Strategy<Value = String> {
    "[a-z]{1,8}".prop_map(|h| format!("https://{h}.example/v1"))
}

fn date() -> impl Strategy<Value = IgnoreDate> {
    (0i64..=40_000).prop_map(|d| IgnoreDate::from_unix_days(d).unwrap())
}

fn vuln_id() -> impl Strategy<Value = String> {
    prop_oneof![
        "CVE-20[0-9]{2}-[0-9]{4,6}",
        "GHSA-[a-z0-9]{4}-[a-z0-9]{4}-[a-z0-9]{4}",
        "PYSEC-20[0-9]{2}-[0-9]{1,3}",
    ]
}

/// Non-empty reason that may contain `=`, `#` and inner spaces.
fn reason() -> impl Strategy<Value = String> {
    ("[a-z#=]", "[a-zA-Z0-9 =#.,:-]{0,24}").prop_map(|(a, b)| format!("{a}{b}"))
}

fn glob() -> impl Strategy<Value = PathGlob> {
    let seg = prop_oneof![
        "[a-z]{1,6}",
        Just("*".to_owned()),
        Just("**".to_owned()),
        "[a-z]{1,4}\\.(rs|js|py)",
        Just("*.min.js".to_owned()),
        Just("{a,b}".to_owned()),
        Just("[ab]x".to_owned()),
    ];
    (
        prop::collection::vec(seg, 1..4),
        any::<bool>(),
        any::<bool>(),
    )
        .prop_filter_map("glob must be valid", |(segs, lead, trail)| {
            let mut g = segs.join("/");
            if lead {
                g.insert(0, '/');
            }
            if trail {
                g.push('/');
            }
            PathGlob::new(g).ok()
        })
}

fn stable_id() -> impl Strategy<Value = String> {
    "[0-9a-f]{64}"
}

fn entry() -> impl Strategy<Value = IgnoreEntry> {
    prop_oneof![
        glob().prop_map(IgnoreEntry::Path),
        stable_id().prop_map(|s| IgnoreEntry::StableId(StableIdEntry::new(s).unwrap())),
        (vuln_id(), prop::option::of(date()), reason())
            .prop_map(|(id, exp, r)| { IgnoreEntry::Vuln(VulnIgnore::new(id, exp, r).unwrap()) }),
    ]
}

/// Comment and blank lines that the Ignore_File parser must skip.
fn filler() -> impl Strategy<Value = Vec<String>> {
    prop::collection::vec(
        prop_oneof![
            Just(String::new()),
            Just("   ".to_owned()),
            "# [a-zA-Z0-9 =#:/*.-]{0,20}",
            "  #[a-z ]{0,10}",
        ],
        0..3,
    )
}

// --------------------------------------------------------------- findings

fn code_finding(rule: &str, file: &str, line: u32, salt: &str) -> Finding {
    let snippet = format!("eval(x{salt})");
    Finding::new(NewFinding {
        rule_id: rule.into(),
        title: "t".into(),
        description: "d".into(),
        severity: Severity::High,
        file: RelPath::parse(file).unwrap(),
        lines: LineRange::line(line).unwrap(),
        evidence: snippet.clone(),
        fingerprint: FingerprintSource::Snippet(&snippet),
        tags: vec![],
        engines: vec![Engine::Code],
        resolution: None,
        details: Details::Code(CodeDetails {
            language: "js".into(),
            cwe: "CWE-95".into(),
            trace: vec![],
            context: None,
            fix: None,
        }),
    })
    .unwrap()
}

fn vuln_finding(advisory: &str, rule: &str, aliases: &[String]) -> Finding {
    let purl = "pkg:npm/lodash@4.17.20";
    Finding::new(NewFinding {
        rule_id: rule.into(),
        title: "t".into(),
        description: "d".into(),
        severity: Severity::High,
        file: RelPath::parse("package-lock.json").unwrap(),
        lines: LineRange::whole_file(),
        evidence: String::new(),
        fingerprint: FingerprintSource::Package {
            purl,
            advisory_group: Some(advisory),
        },
        tags: vec![],
        engines: vec![Engine::Vuln],
        resolution: None,
        details: Details::Vulnerability(VulnerabilityDetails {
            advisory_id: advisory.into(),
            aliases: aliases.to_vec(),
            purl: purl.into(),
            installed_version: "4.17.20".into(),
            fixed_version: "4.17.21".into(),
            cvss: None,
            cvss_vector: None,
            kev: None,
            epss: None,
            source: AdvisorySource::Osv,
            ignore_expired: None,
            reachable: None,
        }),
    })
    .unwrap()
}

// ------------------------------------------------------------ Property 17

#[derive(Debug, Clone)]
struct Layers {
    def_sev: Severity,
    user_sev: Option<Severity>,
    proj_sev: Option<Severity>,
    flag_sev: Option<Severity>,
    def_eng: BTreeSet<Engine>,
    file_eng: Option<BTreeSet<Engine>>,
    flag_eng: Option<BTreeSet<Engine>>,
    def_osv: bool,
    file_osv: Option<bool>,
    flag_osv: Option<bool>,
    def_off: bool,
    env_off: Option<bool>,
    flag_off: Option<bool>,
    def_url: Option<String>,
    file_url: Option<String>,
    env_url: Option<String>,
    def_depth: u32,
    file_depth: Option<NonZeroU32>,
    file_rules_dir: Option<PathBuf>,
    flag_rules_dir: Option<PathBuf>,
}

fn layers() -> impl Strategy<Value = Layers> {
    (
        (
            severity(),
            prop::option::of(severity()),
            prop::option::of(severity()),
            prop::option::of(severity()),
        ),
        (
            engines(),
            prop::option::of(engines()),
            prop::option::of(engines()),
        ),
        (
            any::<bool>(),
            prop::option::of(any::<bool>()),
            prop::option::of(any::<bool>()),
        ),
        (
            any::<bool>(),
            prop::option::of(any::<bool>()),
            prop::option::of(any::<bool>()),
        ),
        (
            prop::option::of(url()),
            prop::option::of(url()),
            prop::option::of(url()),
        ),
        (1u32..50, prop::option::of(1u32..50)),
        (
            prop::option::of("[a-z]{1,6}"),
            prop::option::of("[a-z]{1,6}"),
        ),
    )
        .prop_map(|(sev, eng, osv, off, u, depth, dirs)| Layers {
            def_sev: sev.0,
            user_sev: sev.1,
            proj_sev: sev.2,
            flag_sev: sev.3,
            def_eng: eng.0,
            file_eng: eng.1,
            flag_eng: eng.2,
            def_osv: osv.0,
            file_osv: osv.1,
            flag_osv: osv.2,
            def_off: off.0,
            env_off: off.1,
            flag_off: off.2,
            def_url: u.0,
            file_url: u.1,
            env_url: u.2,
            def_depth: depth.0,
            file_depth: depth.1.and_then(NonZeroU32::new),
            file_rules_dir: dirs.0.map(|d| PathBuf::from(format!("/repo/{d}"))),
            flag_rules_dir: dirs.1.map(|d| PathBuf::from(format!("/cli/{d}"))),
        })
}

/// First `Some` from highest to lowest priority, else the default.
fn pick<T: Clone>(default: T, lowest_first: &[&Option<T>]) -> T {
    lowest_first
        .iter()
        .rev()
        .find_map(|o| (*o).clone())
        .unwrap_or(default)
}

proptest! {
    #![proptest_config(ProptestConfig::with_cases(256))]

    // Feature: bellu-scan, Property 17: Settings precedence
    // Implemented order: defaults < user config < project Config_File < env < flags.
    /// **Validates: Requirements 5.1, 5.2, 5.3**
    #[test]
    fn prop17_settings_precedence(l in layers()) {
        let mut defaults = Settings::defaults(Some(Path::new(HOME)));
        defaults.severity = l.def_sev;
        defaults.engines = l.def_eng.clone();
        defaults.vuln.osv_fallback = l.def_osv;
        defaults.offline = l.def_off;
        defaults.vuln.bskg_url = l.def_url.clone();
        defaults.limits.taint_depth = l.def_depth;

        let user = ConfigFile { severity: l.user_sev, ..ConfigFile::default() };
        let project = ConfigFile {
            severity: l.proj_sev,
            engines: l.file_eng.clone(),
            vuln: Some(VulnSection {
                osv_fallback: l.file_osv,
                bskg_url: l.file_url.clone(),
                ..VulnSection::default()
            }),
            limits: Some(LimitsSection { taint_depth: l.file_depth, ..LimitsSection::default() }),
            rules: Some(RulesSection { dir: l.file_rules_dir.clone(), ..RulesSection::default() }),
            ..ConfigFile::default()
        };
        let file = user.overlay(project);
        let env = EnvOverrides {
            offline: l.env_off,
            bskg_url: l.env_url.clone(),
            ..EnvOverrides::default()
        };
        let flags = CliOverrides {
            severity: l.flag_sev,
            engines: l.flag_eng.clone(),
            osv_fallback: l.flag_osv,
            offline: l.flag_off,
            rules_dir: l.flag_rules_dir.clone(),
            ..CliOverrides::default()
        };
        let s = Settings::resolve(defaults.clone(), &file, &env, &flags);

        prop_assert_eq!(s.severity, pick(l.def_sev, &[&l.user_sev, &l.proj_sev, &l.flag_sev]));
        prop_assert_eq!(&s.engines, &pick(l.def_eng.clone(), &[&l.file_eng, &l.flag_eng]));
        prop_assert_eq!(s.vuln.osv_fallback, pick(l.def_osv, &[&l.file_osv, &l.flag_osv]));
        prop_assert_eq!(s.offline, pick(l.def_off, &[&l.env_off, &l.flag_off]));
        prop_assert_eq!(
            &s.vuln.bskg_url,
            &pick(l.def_url.clone(), &[&l.file_url.clone().map(Some), &l.env_url.clone().map(Some)])
        );
        prop_assert_eq!(
            s.limits.taint_depth,
            pick(l.def_depth, &[&l.file_depth.map(NonZeroU32::get)])
        );
        prop_assert_eq!(
            &s.rules.dir,
            &pick(None, &[&l.file_rules_dir.clone().map(Some), &l.flag_rules_dir.clone().map(Some)])
        );
        // Options no layer touched keep their default.
        prop_assert_eq!(&s.limits.file_size, &defaults.limits.file_size);
        prop_assert_eq!(&s.cache_dir, &defaults.cache_dir);
    }
}

// ------------------------------------------------------------ Property 18

/// Valid top-level config entries, keyed by their top-level key.
fn valid_config_lines() -> Vec<(&'static str, Vec<&'static str>)> {
    vec![
        ("severity", vec!["severity: low"]),
        ("engines", vec!["engines: [secrets, code]"]),
        ("include", vec!["include: [\"src/**\"]"]),
        ("exclude", vec!["exclude: []"]),
        ("include_dirs", vec!["include_dirs:", "  - vendor"]),
        ("cache", vec!["cache: { dir: /tmp/c }"]),
        ("licenses", vec!["licenses: { allow: [MIT] }"]),
        (
            "vuln",
            vec!["vuln:", "  osv_fallback: true", "  cache_ttl: 12h"],
        ),
        ("rules", vec!["rules: { disable: [a.b] }"]),
        (
            "limits",
            vec!["limits:", "  taint_depth: 3", "  file_size: 1MiB"],
        ),
    ]
}

/// A bad entry: top-level key it occupies, its lines, the index of the
/// offending line within them, and the expected error kind.
#[derive(Debug, Clone)]
struct BadConfig {
    key: String,
    lines: Vec<String>,
    at: usize,
    kind: ConfigErrorKind,
}

fn bad_config() -> impl Strategy<Value = BadConfig> {
    use ConfigErrorKind::{InvalidValue, UnknownKey};
    let one = |key: &str, line: String, kind| BadConfig {
        key: key.to_owned(),
        lines: vec![line],
        at: 0,
        kind,
    };
    prop_oneof![
        "[a-z_]{1,10}".prop_map(move |k| one(
            &format!("unk_{k}"),
            format!("unk_{k}: 1"),
            UnknownKey
        )),
        "[a-z]{1,8}".prop_map(move |w| one("severity", format!("severity: x{w}"), InvalidValue)),
        "[a-z]{1,8}".prop_map(move |w| one(
            "engines",
            format!("engines: [secrets, x{w}]"),
            InvalidValue
        )),
        "[0-9]{1,3}(XB|kib|mb|Mi)".prop_map(move |v| {
            one(
                "limits",
                format!("limits: {{ file_size: {v} }}"),
                InvalidValue,
            )
        }),
        (0usize..2, "[a-z_]{1,8}").prop_map(|(pad, k)| {
            let mut lines = vec!["limits:".to_owned()];
            lines.extend((0..pad).map(|_| "  taint_depth: 2".to_owned()));
            lines.push(format!("  zz_{k}: 1"));
            BadConfig {
                key: "limits".into(),
                at: lines.len() - 1,
                lines,
                kind: UnknownKey,
            }
        }),
        (
            0usize..2,
            prop_oneof![Just("5"), Just("0s"), Just("5x"), Just("\"\"")]
        )
            .prop_map(|(pad, v)| {
                let mut lines = vec!["vuln:".to_owned()];
                lines.extend((0..pad).map(|_| "  cache_max_mb: 10".to_owned()));
                lines.push(format!("  cache_ttl: {v}"));
                BadConfig {
                    key: "vuln".into(),
                    at: lines.len() - 1,
                    lines,
                    kind: InvalidValue,
                }
            }),
        prop_oneof![Just("\"yes\""), Just("1"), Just("{ a: 1 }")]
            .prop_map(move |v| { one("rules", format!("rules: {{ enable: {v} }}"), InvalidValue) }),
    ]
}

#[derive(Debug, Clone)]
struct BadIgnore {
    line: String,
    kind: IgnoreErrorKind,
}

fn bad_date_text() -> impl Strategy<Value = String> {
    prop_oneof![
        (2000u32..2100, 13u32..100, 1u32..29).prop_map(|(y, m, d)| format!("{y:04}-{m:02}-{d:02}")),
        (2000u32..2100, 1u32..13, 32u32..100).prop_map(|(y, m, d)| format!("{y:04}-{m:02}-{d:02}")),
        (2000u32..2100, 30u32..32).prop_map(|(y, d)| format!("{y:04}-02-{d:02}")),
        (
            2000u32..2100,
            prop_oneof![Just(4u32), Just(6), Just(9), Just(11)]
        )
            .prop_map(|(y, m)| format!("{y:04}-{m:02}-31")),
        (2000u32..2100, 1u32..13, 1u32..29).prop_map(|(y, m, d)| format!("{d:02}/{m:02}/{y:04}")),
        (2000u32..2100, 1u32..10, 1u32..10).prop_map(|(y, m, d)| format!("{y}-{m}-{d}")),
        Just(String::new()),
    ]
}

fn bad_ignore() -> impl Strategy<Value = BadIgnore> {
    use IgnoreErrorKind::{InvalidDate, MissingReason};
    prop_oneof![
        vuln_id().prop_map(|id| BadIgnore {
            line: format!("vuln:{id}"),
            kind: MissingReason
        }),
        (vuln_id(), date()).prop_map(|(id, d)| BadIgnore {
            line: format!("vuln:{id} expires={d}"),
            kind: MissingReason
        }),
        (vuln_id(), " {0,3}").prop_map(|(id, sp)| BadIgnore {
            line: format!("vuln:{id} reason={sp}"),
            kind: MissingReason
        }),
        (vuln_id(), bad_date_text(), reason()).prop_map(|(id, d, r)| BadIgnore {
            line: format!("vuln:{id} expires={d} reason={r}"),
            kind: InvalidDate
        }),
    ]
}

proptest! {
    #![proptest_config(ProptestConfig::with_cases(256))]

    // Feature: bellu-scan, Property 18: Config and Ignore_File error reporting
    /// **Validates: Requirements 5.4, 5.12**
    #[test]
    fn prop18_config_error_reports_path_and_line(
        bad in bad_config(),
        picks in subsequence(valid_config_lines(), 0..=10),
        order in any::<proptest::sample::Index>(),
        fillers in prop::collection::vec(filler(), 12),
    ) {
        let valid: Vec<_> = picks.into_iter().filter(|(k, _)| *k != bad.key).collect();
        let insert_at = order.index(valid.len() + 1);
        let mut lines: Vec<String> = Vec::new();
        let mut expected = 0;
        for (i, fill) in fillers.iter().enumerate().take(valid.len() + 1) {
            lines.extend(fill.iter().cloned());
            if i == insert_at {
                expected = lines.len() + bad.at + 1;
                lines.extend(bad.lines.iter().cloned());
            }
            if let Some((_, v)) = valid.get(i) {
                lines.extend(v.iter().map(|s| (*s).to_owned()));
            }
        }
        let text = lines.join("\n");
        let e = ConfigFile::parse(&text, Path::new(CFG), Some(Path::new(HOME)))
            .expect_err("bad config must fail");
        prop_assert_eq!(e.kind, bad.kind, "{}\n---\n{}", e, text);
        prop_assert_eq!(e.line, Some(expected), "{}\n---\n{}", e, text);
        prop_assert_eq!(e.path.as_path(), Path::new(CFG));
        let shown = e.to_string();
        let prefix = format!("{CFG}:{expected}:");
        prop_assert!(shown.starts_with(&prefix), "{}", shown);
    }

    // Feature: bellu-scan, Property 18: Config and Ignore_File error reporting
    /// **Validates: Requirements 5.4, 5.12**
    #[test]
    fn prop18_ignore_error_reports_path_and_line(
        bad in bad_ignore(),
        before in prop::collection::vec(entry(), 0..6),
        after in prop::collection::vec(entry(), 0..6),
        fill in filler(),
        crlf in any::<bool>(),
    ) {
        let mut lines: Vec<String> = before.iter().map(ToString::to_string).collect();
        lines.extend(fill);
        lines.push(bad.line.clone());
        let expected = lines.len();
        lines.extend(after.iter().map(ToString::to_string));
        let text = lines.join(if crlf { "\r\n" } else { "\n" });
        let e = parse_ignore_entries(&text, Path::new(IGN)).expect_err("bad ignore file must fail");
        prop_assert_eq!(e.kind, bad.kind, "{}\n---\n{}", e, text);
        prop_assert_eq!(e.line, Some(expected), "{}", e);
        prop_assert_eq!(e.path.as_path(), Path::new(IGN));
        let prefix = format!("{IGN}:{expected}: ");
        prop_assert!(e.to_string().starts_with(&prefix), "{}", e);
    }
}

// ------------------------------------------------------------ Property 19

const DIRS: [&str; 4] = ["src", "lib", "vendor", "a"];
const EXTS: [&str; 3] = ["rs", "js", "py"];

/// Globs with simple, independently checkable meaning.
#[derive(Debug, Clone)]
enum SimpleGlob {
    /// `D/**`: everything under root directory D.
    Under(&'static str),
    /// `*.E`: any file with extension E at any depth.
    Ext(&'static str),
    /// An exact Target-relative file path.
    Exact(String),
}

impl SimpleGlob {
    fn text(&self) -> String {
        match self {
            SimpleGlob::Under(d) => format!("{d}/**"),
            SimpleGlob::Ext(e) => format!("*.{e}"),
            SimpleGlob::Exact(p) => p.clone(),
        }
    }
    fn matches(&self, file: &str) -> bool {
        match self {
            SimpleGlob::Under(d) => file.starts_with(&format!("{d}/")),
            SimpleGlob::Ext(e) => file.ends_with(&format!(".{e}")),
            // A glob without `/` matches the base name at any depth.
            SimpleGlob::Exact(p) if !p.contains('/') => {
                file == p || file.ends_with(&format!("/{p}"))
            }
            SimpleGlob::Exact(p) => p == file,
        }
    }
}

fn rel_file() -> impl Strategy<Value = String> {
    (
        prop::collection::vec(proptest::sample::select(DIRS.to_vec()), 0..3),
        "[a-z]{1,4}",
        proptest::sample::select(EXTS.to_vec()),
    )
        .prop_map(|(dirs, name, ext)| {
            let mut p: Vec<String> = dirs.into_iter().map(str::to_owned).collect();
            p.push(format!("{name}.{ext}"));
            p.join("/")
        })
}

fn simple_glob() -> impl Strategy<Value = SimpleGlob> {
    prop_oneof![
        proptest::sample::select(DIRS.to_vec()).prop_map(SimpleGlob::Under),
        proptest::sample::select(EXTS.to_vec()).prop_map(SimpleGlob::Ext),
        rel_file().prop_map(SimpleGlob::Exact),
    ]
}

proptest! {
    #![proptest_config(ProptestConfig::with_cases(256))]

    // Feature: bellu-scan, Property 19: Ignore_File round trip
    /// **Validates: Requirements 5.5, 5.6**
    #[test]
    fn prop19_round_trip_with_comments(
        entries in prop::collection::vec(entry(), 0..12),
        fillers in prop::collection::vec(filler(), 13),
        crlf in any::<bool>(),
    ) {
        let printed = print_ignore_entries(&entries);
        prop_assert_eq!(parse_ignore_entries(&printed, Path::new(IGN)).unwrap(), entries.clone());

        let mut lines = Vec::new();
        for (i, e) in entries.iter().enumerate() {
            lines.extend(fillers[i].iter().cloned());
            lines.push(e.to_string());
        }
        lines.extend(fillers[12].iter().cloned());
        let text = lines.join(if crlf { "\r\n" } else { "\n" });
        let parsed = parse_ignore_entries(&text, Path::new(IGN)).unwrap();
        prop_assert_eq!(&parsed, &entries);
        prop_assert_eq!(IgnoreFile::parse(&text, Path::new(IGN)).unwrap().print(), printed);
    }

    // Feature: bellu-scan, Property 19: Ignore_File round trip (suppression matching)
    /// **Validates: Requirements 5.5, 5.6**
    #[test]
    fn prop19_suppression_matches_globs_and_stable_ids(
        globs in prop::collection::vec(simple_glob(), 0..4),
        files in prop::collection::vec((rel_file(), 1u32..200), 1..12),
        listed in prop::collection::vec(any::<bool>(), 12),
        vulns in prop::collection::vec((vuln_id(), reason()), 0..3),
    ) {
        let findings: Vec<Finding> = files
            .iter()
            .enumerate()
            .map(|(i, (f, line))| code_finding("code.js.eval", f, *line, &i.to_string()))
            .collect();
        let ids: BTreeSet<String> = findings
            .iter()
            .zip(&listed)
            .filter(|(_, l)| **l)
            .map(|(f, _)| f.stable_id().to_owned())
            .collect();
        let mut entries: Vec<IgnoreEntry> = globs
            .iter()
            .map(|g| IgnoreEntry::Path(PathGlob::new(g.text()).unwrap()))
            .collect();
        entries.extend(ids.iter().map(|s| IgnoreEntry::StableId(StableIdEntry::new(s.clone()).unwrap())));
        // vuln entries never touch non-vulnerability findings.
        entries.extend(vulns.into_iter().map(|(id, r)| IgnoreEntry::Vuln(VulnIgnore::new(id, None, r).unwrap())));
        let ig = IgnoreFile::parse(&print_ignore_entries(&entries), Path::new(IGN)).unwrap();

        let out = apply_suppressions(findings.clone(), Some(&ig), &InlineIndex::new(), IgnoreDate::parse("2026-01-01").unwrap());
        let (want_sup, want_kept): (Vec<&Finding>, Vec<&Finding>) = findings.iter().partition(|f| {
            globs.iter().any(|g| g.matches(f.file().as_str())) || ids.contains(f.stable_id())
        });
        prop_assert_eq!(out.kept.iter().collect::<Vec<_>>(), want_kept);
        prop_assert_eq!(out.suppressed.iter().map(|s| &s.finding).collect::<Vec<_>>(), want_sup);
        for s in &out.suppressed {
            prop_assert_eq!(s.suppression.source, SuppressionSource::IgnoreFile);
        }
    }
}

// ------------------------------------------------------------ Property 20

const RULES: [&str; 3] = ["a.b", "a.bc", "c.d"];

#[derive(Debug, Clone)]
enum SrcLine {
    Code,
    /// A string literal containing the marker; not a comment.
    Decoy(usize),
    /// `bellu-scan:ignore RULES[rule]` in comment style `style`, optionally after code.
    Comment {
        rule: usize,
        style: usize,
        after_code: bool,
    },
}

fn src_line() -> impl Strategy<Value = SrcLine> {
    prop_oneof![
        3 => Just(SrcLine::Code),
        1 => (0..RULES.len()).prop_map(SrcLine::Decoy),
        3 => (0..RULES.len(), 0usize..6, any::<bool>())
            .prop_map(|(rule, style, after_code)| SrcLine::Comment { rule, style, after_code }),
    ]
}

fn render(line: &SrcLine, no: usize) -> String {
    match line {
        SrcLine::Code => format!("let v{no} = f({no});"),
        SrcLine::Decoy(r) => format!("let s = \"bellu-scan:ignore {}\";", RULES[*r]),
        SrcLine::Comment {
            rule,
            style,
            after_code,
        } => {
            let r = RULES[*rule];
            let c = match style {
                0 => format!("// bellu-scan:ignore {r} why{no}"),
                1 => format!("# bellu-scan:ignore {r} why{no}"),
                2 => format!("-- bellu-scan:ignore {r} why{no}"),
                3 => format!("/* bellu-scan:ignore {r} why{no} */"),
                4 => format!("<!-- bellu-scan:ignore {r} why{no} -->"),
                _ => format!(";; bellu-scan:ignore {r} why{no}"),
            };
            if *after_code {
                format!("call({no}); {c}")
            } else {
                c
            }
        }
    }
}

proptest! {
    #![proptest_config(ProptestConfig::with_cases(256))]

    // Feature: bellu-scan, Property 20: Inline suppression scope
    /// **Validates: Requirements 5.7, 5.8, 22.3, 22.4**
    #[test]
    fn prop20_inline_scope(
        src in prop::collection::vec(src_line(), 1..40),
        raw_findings in prop::collection::vec((0..RULES.len(), any::<proptest::sample::Index>()), 0..15),
        crlf in any::<bool>(),
    ) {
        const FILE: &str = "web/app.js";
        let text = src
            .iter()
            .enumerate()
            .map(|(i, l)| render(l, i + 1))
            .collect::<Vec<_>>()
            .join(if crlf { "\r\n" } else { "\n" });
        // (1-based comment line, rule index)
        let comments: BTreeSet<(u32, usize)> = src
            .iter()
            .enumerate()
            .filter_map(|(i, l)| match l {
                SrcLine::Comment { rule, .. } => Some((u32::try_from(i + 1).unwrap(), *rule)),
                _ => None,
            })
            .collect();
        let findings: Vec<(usize, Finding)> = raw_findings
            .iter()
            .enumerate()
            .map(|(i, (r, at))| {
                let line = u32::try_from(at.index(src.len()) + 1).unwrap();
                (*r, code_finding(RULES[*r], FILE, line, &i.to_string()))
            })
            .collect();
        let inline = BTreeMap::from([(FILE.to_owned(), scan_inline_suppressions(&text))]);
        let out = apply_suppressions(
            findings.iter().map(|(_, f)| f.clone()).collect(),
            None,
            &inline,
            IgnoreDate::parse("2026-01-01").unwrap(),
        );

        let mut want_kept = Vec::new();
        let mut want_sup = Vec::new();
        for (r, f) in &findings {
            let k = f.start_line();
            let same = comments.contains(&(k, *r));
            let prev = k > 1 && comments.contains(&(k - 1, *r));
            if same {
                want_sup.push((f, format!("why{k}")));
            } else if prev {
                want_sup.push((f, format!("why{}", k - 1)));
            } else {
                want_kept.push(f);
            }
        }
        prop_assert_eq!(out.kept.iter().collect::<Vec<_>>(), want_kept, "{}", text);
        prop_assert_eq!(out.suppressed.len(), want_sup.len(), "{}", text);
        for (got, (f, why)) in out.suppressed.iter().zip(&want_sup) {
            prop_assert_eq!(&got.finding, *f);
            prop_assert_eq!(got.suppression.source, SuppressionSource::Inline);
            prop_assert_eq!(&got.suppression.reason, why);
        }
    }
}

// ------------------------------------------------------------ Property 21

/// Flips the ASCII case of letters where `mask` has a set bit.
fn recase(s: &str, mask: u64) -> String {
    s.chars()
        .enumerate()
        .map(|(i, c)| {
            if mask >> (i % 64) & 1 == 1 {
                if c.is_ascii_uppercase() {
                    c.to_ascii_lowercase()
                } else {
                    c.to_ascii_uppercase()
                }
            } else {
                c
            }
        })
        .collect()
}

proptest! {
    #![proptest_config(ProptestConfig::with_cases(256))]

    // Feature: bellu-scan, Property 21: Vulnerability ignore expiry
    /// **Validates: Requirements 5.10, 5.11, 16.1**
    #[test]
    fn prop21_vuln_expiry(
        advisory in vuln_id(),
        alias in vuln_id(),
        which in 0usize..3,
        mask in any::<u64>(),
        base in 1i64..40_000,
        delta in -3i64..=3,
        has_expiry in any::<bool>(),
        why in reason(),
    ) {
        prop_assume!(!alias.eq_ignore_ascii_case(&advisory));
        let rule = format!("vuln.{advisory}");
        let f = vuln_finding(&advisory, &rule, std::slice::from_ref(&alias));
        let named = match which { 0 => advisory.clone(), 1 => alias.clone(), _ => rule.clone() };
        let expires = has_expiry.then(|| IgnoreDate::from_unix_days(base).unwrap());
        // today = expires + delta days; delta <= 0 means not yet past expiry.
        let today = IgnoreDate::from_unix_days(base + delta).unwrap();
        let entry = VulnIgnore::new(recase(&named, mask), expires, why.clone()).unwrap();
        prop_assert_eq!(entry.is_active(today), !has_expiry || delta <= 0);
        let ig = IgnoreFile::from_entries(vec![IgnoreEntry::Vuln(entry)]);

        let out = apply_suppressions(vec![f.clone()], Some(&ig), &InlineIndex::new(), today);
        if !has_expiry || delta <= 0 {
            prop_assert!(out.kept.is_empty());
            prop_assert_eq!(out.suppressed.len(), 1);
            let s = &out.suppressed[0];
            prop_assert_eq!(&s.finding, &f);
            prop_assert_eq!(s.suppression.source, SuppressionSource::IgnoreFile);
            prop_assert_eq!(&s.suppression.reason, why.trim());
        } else {
            prop_assert!(out.suppressed.is_empty());
            prop_assert_eq!(out.kept.len(), 1);
            let k = &out.kept[0];
            prop_assert!(k.tags().contains(TAG_IGNORE_EXPIRED));
            prop_assert_eq!(k.stable_id(), f.stable_id());
            let Details::Vulnerability(v) = k.details() else { panic!("not a vulnerability") };
            prop_assert_eq!(v.ignore_expired, Some(true));
        }

        // An entry naming a different advisory never touches the Finding.
        let other = IgnoreFile::from_entries(vec![IgnoreEntry::Vuln(
            VulnIgnore::new(format!("{advisory}-X"), expires, why).unwrap(),
        )]);
        let out = apply_suppressions(vec![f.clone()], Some(&other), &InlineIndex::new(), today);
        prop_assert_eq!(out.kept, vec![f]);
        prop_assert!(out.suppressed.is_empty());
    }
}
