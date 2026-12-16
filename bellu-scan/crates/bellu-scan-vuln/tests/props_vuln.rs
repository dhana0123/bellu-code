//! Property tests for the Vuln_Engine (task 11.5; Properties 35, 36, 37,
//! 38). Properties 39 and 40 use the client's fake transport and live in
//! `src/client_tests.rs`. No socket is opened (Req 14.20).
use std::cmp::Ordering;
use std::collections::BTreeSet;
use std::path::PathBuf;
use std::sync::{Arc, Mutex};

use bellu_scan_config::{Secret, Settings};
use bellu_scan_core::{ArtifactStore, BufferSink, Engine, NetPolicy, ScanContext};
use bellu_scan_finding::{Package, RelPath, Relationship, Severity, cvss_band};
use bellu_scan_rules::{LoadOptions, RulePack};
use bellu_scan_vuln::{
    Advisory, HttpRequest, HttpResponse, PackageRef, Record, Scheme, Transport, TransportError,
    VulnEngine, assess, group_records, match_advisory,
};
use proptest::prelude::*;
use serde_json::{Value, json};

// ------------------------------------------------------------ Property 35

fn semver_text(parts: usize, labels: &'static [&'static str]) -> impl Strategy<Value = String> {
    (
        prop::collection::vec(0u32..4, 1..=parts),
        prop::option::of(prop::sample::select(labels)),
        prop::option::of(prop::sample::select(vec!["b1", "001", "x.y"])),
    )
        .prop_map(|(nums, pre, build)| {
            let mut s = nums
                .iter()
                .map(u32::to_string)
                .collect::<Vec<_>>()
                .join(".");
            if let Some(p) = pre {
                s.push('-');
                s.push_str(p);
            }
            if let Some(b) = build {
                s.push('+');
                s.push_str(b);
            }
            s
        })
}

const SEMVER_PRE: &[&str] = &["alpha", "alpha.1", "beta", "rc.1", "1", "0.3", "alpha.beta"];
const NUGET_PRE: &[&str] = &["alpha", "Alpha", "BETA", "rc1", "RC.2", "1"];

fn pep440_text() -> impl Strategy<Value = String> {
    (
        prop::option::of(1u32..3),
        prop::collection::vec(0u32..4, 1..4),
        prop::option::of((prop::sample::select(vec!["a", "b", "rc"]), 0u32..3)),
        prop::option::of(0u32..3),
        prop::option::of(0u32..3),
        prop::option::of("[a-z0-9]{1,4}"),
    )
        .prop_map(|(epoch, rel, pre, post, dev, local)| {
            let mut s = String::new();
            if let Some(e) = epoch {
                s.push_str(&format!("{e}!"));
            }
            s.push_str(&rel.iter().map(u32::to_string).collect::<Vec<_>>().join("."));
            if let Some((l, n)) = pre {
                s.push_str(&format!("{l}{n}"));
            }
            if let Some(n) = post {
                s.push_str(&format!(".post{n}"));
            }
            if let Some(n) = dev {
                s.push_str(&format!(".dev{n}"));
            }
            if let Some(l) = local {
                s.push_str(&format!("+{l}"));
            }
            s
        })
}

fn maven_text() -> impl Strategy<Value = String> {
    let item = prop_oneof![
        (0u32..4).prop_map(|n| n.to_string()),
        prop::sample::select(vec![
            "alpha",
            "a1",
            "beta",
            "milestone",
            "m2",
            "rc",
            "cr",
            "SNAPSHOT",
            "ga",
            "final",
            "release",
            "sp",
            "sp1",
            "jre",
            "x",
        ])
        .prop_map(String::from),
    ];
    (
        0u32..4,
        prop::collection::vec((prop::sample::select(vec![".", "-"]), item), 0..4),
    )
        .prop_map(|(first, rest)| {
            let mut s = first.to_string();
            for (sep, it) in rest {
                s.push_str(sep);
                s.push_str(&it);
            }
            s
        })
}

fn rubygems_text() -> impl Strategy<Value = String> {
    (
        0u32..4,
        prop::collection::vec(
            prop_oneof![
                (0u32..4).prop_map(|n| n.to_string()),
                prop::sample::select(vec!["pre", "rc1", "beta4", "a", "b1"]).prop_map(String::from),
            ],
            0..4,
        ),
    )
        .prop_map(|(first, rest)| {
            let mut s = first.to_string();
            for it in rest {
                s.push('.');
                s.push_str(&it);
            }
            s
        })
}

fn scheme_and_versions() -> impl Strategy<Value = (Scheme, Vec<String>)> {
    let n = 3..7;
    prop_oneof![
        prop::collection::vec(semver_text(3, SEMVER_PRE), n.clone())
            .prop_map(|v| (Scheme::Semver, v)),
        prop::collection::vec(
            semver_text(3, SEMVER_PRE).prop_map(|s| format!("v{s}")),
            n.clone()
        )
        .prop_map(|v| (Scheme::Go, v)),
        prop::collection::vec(semver_text(4, NUGET_PRE), n.clone())
            .prop_map(|v| (Scheme::NuGet, v)),
        prop::collection::vec(semver_text(4, SEMVER_PRE), n.clone())
            .prop_map(|v| (Scheme::Packagist, v)),
        prop::collection::vec(
            (semver_text(3, SEMVER_PRE), 0_u8..3).prop_map(|(s, b)| match b {
                0 => s,
                1 => format!("{s}+{b}"),
                _ => format!("{s}+build.{b}"),
            }),
            n.clone()
        )
        .prop_map(|v| (Scheme::Pub, v)),
        prop::collection::vec(pep440_text(), n.clone()).prop_map(|v| (Scheme::Pep440, v)),
        prop::collection::vec(maven_text(), n.clone()).prop_map(|v| (Scheme::Maven, v)),
        prop::collection::vec(rubygems_text(), n).prop_map(|v| (Scheme::RubyGems, v)),
    ]
}

proptest! {
    #![proptest_config(ProptestConfig::with_cases(512))]

    // Feature: bellu-scan, Property 35: Version comparer is a total order
    /// **Validates: Requirements 15.1, 15.14**
    #[test]
    fn version_comparer_is_a_total_order((scheme, texts) in scheme_and_versions()) {
        let vs: Vec<_> = texts
            .iter()
            .filter_map(|t| scheme.parse(t).ok().map(|v| (t, v)))
            .collect();
        for (ta, a) in &vs {
            prop_assert_eq!(a.cmp(a), Ordering::Equal, "{:?} {}", scheme, ta);
            for (tb, b) in &vs {
                prop_assert_eq!(a.cmp(b), b.cmp(a).reverse(), "{:?} {} vs {}", scheme, ta, tb);
                for (tc, c) in &vs {
                    if a < b && b < c {
                        prop_assert!(a < c, "{:?} {} < {} < {}", scheme, ta, tb, tc);
                    }
                    if a <= b && b <= c {
                        prop_assert!(a <= c, "{:?} {} <= {} <= {}", scheme, ta, tb, tc);
                    }
                }
            }
        }
    }
}

// ------------------------------------------------------------ Property 36

type V3 = (u32, u32, u32);

fn v3() -> impl Strategy<Value = V3> {
    (0u32..4, 0u32..4, 0u32..4)
}

fn text(v: V3) -> String {
    format!("{}.{}.{}", v.0, v.1, v.2)
}

#[derive(Debug, Clone)]
struct GenRange {
    /// `None` is `introduced: "0"`.
    lo: Option<V3>,
    hi: V3,
    /// `fixed` (exclusive) or `last_affected` (inclusive).
    fixed: bool,
    reversed: bool,
    semver_type: bool,
}

fn gen_range() -> impl Strategy<Value = GenRange> {
    (
        prop::option::of(v3()),
        v3(),
        any::<bool>(),
        any::<bool>(),
        any::<bool>(),
    )
        .prop_filter("lower bound below upper bound", |(lo, hi, ..)| {
            lo.is_none_or(|l| l < *hi)
        })
        .prop_map(|(lo, hi, fixed, reversed, semver_type)| GenRange {
            lo,
            hi,
            fixed,
            reversed,
            semver_type,
        })
}

fn range_json(r: &GenRange) -> Value {
    let intro = json!({ "introduced": r.lo.map_or("0".to_owned(), text) });
    let end = if r.fixed {
        json!({ "fixed": text(r.hi) })
    } else {
        json!({ "last_affected": text(r.hi) })
    };
    let events = if r.reversed {
        vec![end, intro]
    } else {
        vec![intro, end]
    };
    json!({ "type": if r.semver_type { "SEMVER" } else { "ECOSYSTEM" }, "events": events })
}

proptest! {
    #![proptest_config(ProptestConfig::with_cases(512))]

    // Feature: bellu-scan, Property 36: Local range matching
    /// **Validates: Requirements 15.2, 15.3, 15.4, 15.5, 15.6**
    ///
    /// Affected iff the installed version is in some range by the local
    /// comparer, whatever the record says about other packages; the fixed
    /// version is the lowest `fixed` bound above the installed version.
    #[test]
    fn local_range_matching(
        ranges in prop::collection::vec(gen_range(), 0..5),
        installed in v3(),
    ) {
        let adv: Advisory = serde_json::from_value(json!({
            "id": "GHSA-prop",
            "affected": [
                { "package": { "ecosystem": "npm", "name": "pkg" },
                  "ranges": ranges.iter().map(range_json).collect::<Vec<_>>() },
                // Another package of the same record covers every version.
                { "package": { "ecosystem": "npm", "name": "other" },
                  "ranges": [{ "type": "SEMVER", "events": [{ "introduced": "0" }] }] },
            ],
        }))
        .unwrap();
        let got = match_advisory(
            &PackageRef { ecosystem: "npm", name: "pkg", version: &text(installed) },
            &adv,
        )
        .unwrap();
        let inside = |r: &GenRange| {
            r.lo.is_none_or(|l| l <= installed)
                && if r.fixed { installed < r.hi } else { installed <= r.hi }
        };
        let affected = ranges.iter().any(inside);
        let fixed = ranges
            .iter()
            .filter(|r| r.fixed && r.hi > installed)
            .map(|r| r.hi)
            .min()
            .filter(|_| affected)
            .map(text);
        prop_assert_eq!(got.affected, affected);
        prop_assert_eq!(got.fixed, fixed);
        prop_assert!(got.warnings.is_empty());
    }
}

// ------------------------------------------------------------ Property 37

const ALIASES: [&str; 5] = [
    "CVE-2024-1",
    "CVE-2024-2",
    "CVE-2024-3",
    "PYSEC-2024-1",
    "GO-2024-1",
];
const LABELS: [&str; 4] = ["critical", "high", "moderate", "low"];

#[derive(Debug, Clone)]
struct GenRecord {
    aliases: Vec<&'static str>,
    score: Option<u32>,
    label: Option<&'static str>,
    kev: Option<bool>,
    epss: Option<u32>,
}

fn gen_record() -> impl Strategy<Value = GenRecord> {
    (
        prop::sample::subsequence(ALIASES.to_vec(), 0..3),
        prop::option::of(0u32..=100),
        prop::option::of(prop::sample::select(LABELS.to_vec())),
        prop::option::of(any::<bool>()),
        prop::option::of(0u32..=100),
    )
        .prop_map(|(aliases, score, label, kev, epss)| GenRecord {
            aliases,
            score,
            label,
            kev,
            epss,
        })
}

fn record(i: usize, g: &GenRecord) -> Record {
    let mut v = json!({ "id": format!("GHSA-{i}"), "aliases": g.aliases });
    if let Some(l) = g.label {
        v["database_specific"] = json!({ "severity": l });
    }
    let mut bskg = serde_json::Map::new();
    if let Some(s) = g.score {
        bskg.insert("cvss".into(), json!({ "score": f64::from(s) / 10.0 }));
    }
    if let Some(k) = g.kev {
        bskg.insert("kev".into(), json!(k));
    }
    if let Some(e) = g.epss {
        bskg.insert("epss".into(), json!({ "score": f64::from(e) / 100.0 }));
    }
    if !bskg.is_empty() {
        v["bskg"] = Value::Object(bskg);
    }
    serde_json::from_value(v).unwrap()
}

fn label(s: &str) -> Severity {
    match s {
        "critical" => Severity::Critical,
        "high" => Severity::High,
        "moderate" => Severity::Medium,
        _ => Severity::Low,
    }
}

proptest! {
    #![proptest_config(ProptestConfig::with_cases(256))]

    // Feature: bellu-scan, Property 37: Advisory alias grouping and severity
    /// **Validates: Requirements 15.7, 15.8, 15.9, 15.10, 15.11, 15.13**
    ///
    /// Groups are the connected components of "shares an identifier"; each
    /// group takes its highest score, else its strongest label, else medium,
    /// and at least high with KEV; KEV and EPSS are absent without BSKG data.
    /// One Finding per group and file is checked in `tests/engine.rs`
    /// (`bskg_groups_aliases_and_emits_one_finding_per_file`).
    #[test]
    fn alias_grouping_and_severity(gens in prop::collection::vec(gen_record(), 1..7)) {
        let records: Vec<Record> = gens.iter().enumerate().map(|(i, g)| record(i, g)).collect();
        let refs: Vec<&Record> = records.iter().collect();
        let groups = group_records(&refs);

        // Connected components by shared alias (record ids are unique).
        let n = gens.len();
        let mut comp: Vec<usize> = (0..n).collect();
        loop {
            let mut changed = false;
            for i in 0..n {
                for j in 0..n {
                    let share = gens[i].aliases.iter().any(|a| gens[j].aliases.contains(a));
                    if share && comp[j] < comp[i] {
                        comp[i] = comp[j];
                        changed = true;
                    }
                }
            }
            if !changed {
                break;
            }
        }
        let want: BTreeSet<BTreeSet<String>> = (0..n)
            .map(|c| {
                (0..n)
                    .filter(|i| comp[*i] == c)
                    .map(|i| format!("GHSA-{i}"))
                    .collect::<BTreeSet<_>>()
            })
            .filter(|s| !s.is_empty())
            .collect();
        let got: BTreeSet<BTreeSet<String>> = groups
            .iter()
            .map(|g| g.members.iter().map(|m| m.osv.id.clone()).collect())
            .collect();
        prop_assert_eq!(got, want);

        for g in &groups {
            let members: Vec<&GenRecord> = g
                .members
                .iter()
                .map(|m| &gens[m.osv.id["GHSA-".len()..].parse::<usize>().unwrap()])
                .collect();
            let a = assess(&g.members);
            let score = members.iter().filter_map(|m| m.score).max().map(|s| f64::from(s) / 10.0);
            let mut sev = score
                .and_then(cvss_band)
                .or(members.iter().filter_map(|m| m.label.map(label)).max())
                .unwrap_or(Severity::Medium);
            let kev = members
                .iter()
                .filter_map(|m| m.kev)
                .reduce(|x, y| x || y);
            if kev == Some(true) {
                sev = sev.max(Severity::High);
            }
            let epss = members.iter().filter_map(|m| m.epss).max().map(|e| f64::from(e) / 100.0);
            prop_assert_eq!(a.score, score);
            prop_assert_eq!(a.severity, sev);
            prop_assert_eq!(a.kev, kev);
            prop_assert_eq!(a.epss, epss);
            if members.iter().all(|m| m.score.is_none() && m.kev.is_none() && m.epss.is_none()) {
                prop_assert_eq!((a.kev, a.epss), (None, None), "OSV-only data");
            }
        }
    }
}

// ------------------------------------------------------------ Property 38

const KEY: &str = "sk-prop-0123456789";

struct Fake {
    log: Mutex<Vec<HttpRequest>>,
}

impl Transport for Fake {
    fn send(&self, req: &HttpRequest) -> Result<HttpResponse, TransportError> {
        self.log.lock().unwrap().push(req.clone());
        let body: Value = serde_json::from_slice(&req.body).unwrap_or(Value::Null);
        let queries = body["queries"].as_array().cloned().unwrap_or_default();
        let reply = if req.url.contains("bskg.test") {
            // Every other purl is not covered, so OSV is asked as well.
            let results: Vec<Value> = queries
                .iter()
                .enumerate()
                .map(|(i, q)| {
                    let status = if i % 2 == 0 { "ok" } else { "not_covered" };
                    json!({ "purl": q["purl"], "status": status, "advisories": [] })
                })
                .collect();
            json!({ "schema": 1, "results": results })
        } else {
            let results: Vec<Value> = queries.iter().map(|_| json!({ "vulns": [] })).collect();
            json!({ "results": results })
        };
        Ok(HttpResponse {
            status: 200,
            body: serde_json::to_vec(&reply).unwrap(),
        })
    }
}

proptest! {
    // Each case builds up to ~2500 packages and runs the Engine.
    #![proptest_config(ProptestConfig::with_cases(10))]

    // Feature: bellu-scan, Property 38: Vuln request privacy and batching
    /// **Validates: Requirements 14.1, 14.6, 14.7**
    ///
    /// Every BSKG and OSV request carries at most 1000 purls and no file
    /// path, Target path, purl qualifier or subpath, or secret value; the
    /// BSKG key is only in the BSKG `Authorization` header.
    #[test]
    fn vuln_request_privacy_and_batching(
        n in prop_oneof![1usize..50, 900usize..2600],
        tok in "zq[a-z]{8}",
    ) {
        let packages: Vec<Package> = (0..n)
            .map(|i| Package {
                name: format!("p{i}"),
                version: format!("1.0.{}", i % 7),
                ecosystem: "npm".into(),
                purl: format!(
                    "pkg:npm/p{i}@1.0.{}?repository_url=https://corp-{tok}.example/r#src/{tok}",
                    i % 7
                ),
                cpe: None,
                relationship: Relationship::Direct,
                source_file: RelPath::parse(&format!("{tok}/m{}/package-lock.json", i % 3)).unwrap(),
                licenses: vec![],
                tags: vec![],
            })
            .collect();
        let mut settings = Settings::defaults(None);
        settings.vuln.bskg_url = Some("https://bskg.test/v1".into());
        settings.vuln.bskg_key = Some(Secret::new(KEY));
        let artifacts = ArtifactStore::default();
        artifacts.add(bellu_scan_core::Artifact::Packages(packages));
        let ctx = ScanContext {
            walk: Default::default(),
        progress: None,
            settings: Arc::new(settings),
            rules: Arc::new(
                RulePack::load(&LoadOptions { skip_builtin: true, ..LoadOptions::default() }).unwrap(),
            ),
            selected_rules: Arc::new(BTreeSet::new()),
            cache: None,
            artifacts: Arc::new(artifacts),
            net: NetPolicy { offline: false, proxy_unix: None },
            target_root: PathBuf::from(format!("/home/user/{tok}-target")),
        };
        let fake = Arc::new(Fake { log: Mutex::default() });
        let engine = VulnEngine::with_transport(fake.clone());
        let mut sink = BufferSink::default();
        engine.finish(&ctx, &mut sink).unwrap();

        let reqs = fake.log.lock().unwrap().clone();
        prop_assert!(reqs.iter().any(|r| r.url.contains("bskg.test")));
        // A single purl is covered by BSKG (index 0 is "ok"), so OSV is only asked for n >= 2.
        prop_assert!(n < 2 || reqs.iter().any(|r| r.url.ends_with("/v1/querybatch")));
        let mut bskg_purls = BTreeSet::new();
        for r in &reqs {
            let body = String::from_utf8_lossy(&r.body).into_owned();
            let v: Value = serde_json::from_str(&body).unwrap();
            let queries = v["queries"].as_array().unwrap();
            prop_assert!(queries.len() <= 1000, "{} purls in one request", queries.len());
            for text in [&body, &r.url] {
                prop_assert!(!text.contains(&tok), "path or qualifier text sent: {}", r.url);
                prop_assert!(!text.contains("package-lock.json"));
                prop_assert!(!text.contains("repository_url") && !text.contains('#'));
                prop_assert!(!text.contains(KEY));
            }
            let bskg = r.url.contains("bskg.test");
            let auth = r.header("authorization").map(str::to_owned);
            prop_assert_eq!(auth, bskg.then(|| format!("Bearer {KEY}")));
            for (name, value) in &r.headers {
                if !name.eq_ignore_ascii_case("authorization") {
                    prop_assert!(!value.contains(KEY) && !value.contains(&tok));
                }
            }
            if bskg {
                for q in queries {
                    bskg_purls.insert(q["purl"].as_str().unwrap().to_owned());
                }
            }
        }
        prop_assert_eq!(bskg_purls.len(), n, "every package purl was asked once");
    }
}

// ------------------------------------------------------------ Property 86

fn deb_text() -> impl Strategy<Value = String> {
    (
        prop::option::of(0u32..3),
        "[0-9][0-9a-z.+~]{0,7}",
        prop::option::of("[0-9a-z.+~]{1,5}"),
    )
        .prop_map(|(epoch, upstream, revision)| {
            let mut s = String::new();
            if let Some(e) = epoch {
                s.push_str(&format!("{e}:"));
            }
            s.push_str(&upstream);
            if let Some(r) = revision {
                s.push('-');
                s.push_str(&r);
            }
            s
        })
}

fn rpm_text() -> impl Strategy<Value = String> {
    (
        prop::option::of(0u32..3),
        "[0-9a-z][0-9a-z._~^]{0,7}",
        prop::option::of("[0-9a-z._~^]{1,5}"),
    )
        .prop_map(|(epoch, version, release)| {
            let mut s = String::new();
            if let Some(e) = epoch {
                s.push_str(&format!("{e}:"));
            }
            s.push_str(&version);
            if let Some(r) = release {
                s.push('-');
                s.push_str(&r);
            }
            s
        })
}

fn apk_text() -> impl Strategy<Value = String> {
    (
        "[0-9]{1,2}(\\.[0-9]{1,2}){0,2}",
        prop::option::of("[a-z]"),
        prop::collection::vec(
            (
                prop::sample::select(vec![
                    "alpha", "beta", "pre", "rc", "cvs", "svn", "git", "hg", "p",
                ]),
                prop::option::of(0u32..3),
            ),
            0..3,
        ),
        prop::option::of(0u32..3),
    )
        .prop_map(|(base, letter, suffixes, release)| {
            let mut s = base;
            if let Some(l) = letter {
                s.push_str(&l);
            }
            for (name, n) in suffixes {
                s.push('_');
                s.push_str(name);
                if let Some(n) = n {
                    s.push_str(&n.to_string());
                }
            }
            if let Some(r) = release {
                s.push_str(&format!("-r{r}"));
            }
            s
        })
}

fn os_scheme_and_versions() -> impl Strategy<Value = (Scheme, Vec<String>)> {
    let n = 3..7;
    prop_oneof![
        prop::collection::vec(deb_text(), n.clone()).prop_map(|v| (Scheme::Deb, v)),
        prop::collection::vec(rpm_text(), n.clone()).prop_map(|v| (Scheme::Rpm, v)),
        prop::collection::vec(apk_text(), n).prop_map(|v| (Scheme::Apk, v)),
    ]
}

proptest! {
    #![proptest_config(ProptestConfig::with_cases(512))]

    // Feature: bellu-scan, Property 86: Debian/RPM/APK version ordering
    /// **Validates: Requirements 15.14, 15.18**
    ///
    /// For the Debian, RPM and Alpine schemes the order of parsed versions is
    /// total (reflexive, antisymmetric and transitive), and `cmp_to_bound`
    /// equals the order itself.
    #[test]
    fn os_version_order_is_total((scheme, texts) in os_scheme_and_versions()) {
        let vs: Vec<_> = texts
            .iter()
            .filter_map(|t| scheme.parse(t).ok().map(|v| (t, v)))
            .collect();
        for (ta, a) in &vs {
            prop_assert_eq!(a.cmp(a), Ordering::Equal, "{:?} {}", scheme, ta);
            for (tb, b) in &vs {
                prop_assert_eq!(a.cmp(b), b.cmp(a).reverse(), "{:?} {} vs {}", scheme, ta, tb);
                prop_assert_eq!(a.cmp_to_bound(b), a.cmp(b));
                for (tc, c) in &vs {
                    if a <= b && b <= c {
                        prop_assert!(a <= c, "{:?} {} <= {} <= {}", scheme, ta, tb, tc);
                    }
                    if a < b && b < c {
                        prop_assert!(a < c, "{:?} {} < {} < {}", scheme, ta, tb, tc);
                    }
                }
            }
        }
    }

    // Feature: bellu-scan, Property 86: Debian/RPM/APK version ordering
    /// **Validates: Requirements 15.14, 15.18**
    ///
    /// A higher epoch wins over any upstream version and any revision or
    /// release (Debian and RPM), and an absent epoch is 0.
    #[test]
    fn epoch_dominates(
        (scheme, low, high) in prop_oneof![
            (Just(Scheme::Deb), deb_text(), deb_text()),
            (Just(Scheme::Rpm), rpm_text(), rpm_text()),
        ],
        e_low in 0u32..4,
        e_gap in 1u32..4,
    ) {
        // Strip any epoch the generator added, then set our own.
        let bare = |s: &str| match s.split_once(':') {
            Some((e, rest)) if e.bytes().all(|b| b.is_ascii_digit()) => rest.to_owned(),
            _ => s.to_owned(),
        };
        let (low, high) = (bare(&low), bare(&high));
        let a = scheme.parse(&format!("{e_low}:{low}"));
        let b = scheme.parse(&format!("{}:{high}", e_low + e_gap));
        if let (Ok(a), Ok(b)) = (a, b) {
            prop_assert_eq!(a.cmp(&b), Ordering::Less);
            prop_assert_eq!(b.cmp(&a), Ordering::Greater);
        }
        if let (Ok(none), Ok(zero)) = (scheme.parse(&low), scheme.parse(&format!("0:{low}"))) {
            prop_assert_eq!(none.cmp(&zero), Ordering::Equal);
        }
    }

    // Feature: bellu-scan, Property 86: Debian/RPM/APK version ordering
    /// **Validates: Requirements 15.14, 15.18**
    ///
    /// Known orderings hold for any base version: a tilde sorts before the
    /// release without it (Debian and RPM), a caret after it (RPM), a
    /// Debian revision with a tilde before the same revision without one,
    /// and Alpine suffixes order `_alpha < _beta < _pre < _rc < (none) <
    /// _cvs < _svn < _git < _hg < _p`, with a letter and a `-rN` release
    /// above the plain version.
    #[test]
    fn known_pairs_hold(
        base in "[0-9]{1,3}(\\.[0-9]{1,3}){0,2}",
        tag in "[a-z]{1,4}",
        rev in 1u32..9,
    ) {
        let lt = |s: Scheme, a: &str, b: &str| -> Result<(), TestCaseError> {
            let (x, y) = (s.parse(a).unwrap(), s.parse(b).unwrap());
            prop_assert!(x < y, "{:?}: {} < {}", s, a, b);
            prop_assert!(y > x);
            Ok(())
        };
        for s in [Scheme::Deb, Scheme::Rpm] {
            lt(s, &format!("{base}~{tag}"), &base)?;
            lt(s, &format!("{base}~{tag}"), &format!("{base}~{tag}x"))?;
        }
        lt(Scheme::Rpm, &base, &format!("{base}^{tag}"))?;
        lt(Scheme::Rpm, &format!("{base}~{tag}"), &format!("{base}^{tag}"))?;
        lt(Scheme::Rpm, &format!("{base}-1"), &format!("{base}-{}", rev + 1))?;
        lt(Scheme::Deb, &format!("{base}-{rev}~{tag}"), &format!("{base}-{rev}"))?;
        lt(Scheme::Deb, &format!("{base}-{rev}"), &format!("{base}-{}", rev + 1))?;
        lt(Scheme::Deb, &format!("9:{base}"), "10:0.1")?;

        let order = [
            "_alpha", "_beta", "_pre", "_rc", "", "_cvs", "_svn", "_git", "_hg", "_p",
        ];
        for pair in order.windows(2) {
            lt(Scheme::Apk, &format!("{base}{}", pair[0]), &format!("{base}{}", pair[1]))?;
        }
        lt(Scheme::Apk, &format!("{base}_rc"), &format!("{base}_rc1"))?;
        lt(Scheme::Apk, &base, &format!("{base}a"))?;
        lt(Scheme::Apk, &base, &format!("{base}-r{rev}"))?;
        lt(Scheme::Apk, &format!("{base}-r{rev}"), &format!("{base}-r{}", rev + 1))?;
    }
}
