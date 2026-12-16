//! Property tests for Finding construction, evidence truncation, Stable_ID,
//! JSON round trip and schema validity, output order and secret redaction
//! (design.md Properties 3, 4, 5, 6, 7 and 15).

use std::cmp::Reverse;
use std::collections::BTreeSet;
use std::sync::LazyLock;

use bellu_scan_finding::{
    AdvisorySource, AiInventoryDetails, CodeDetails, DataClassificationDetails, Dependency,
    Details, Engine, EngineStatus, Finding, FingerprintSource, Kind, LineRange, MAX_EVIDENCE_CHARS,
    MisconfigurationDetails, NewFinding, Package, REDACTION_MASK, Reachable, RelPath, Relationship,
    Report, SbomDetails, SecretDetails, Severity, SkipReason, Skipped, SuppressedFinding,
    Suppression, SuppressionSource, TRUNCATION_MARKER, Tool, TraceStep, TraceStepKind,
    Verification, VulnerabilityDetails, Warning, is_stable_id, output_schema, redact, redact_in,
    sort_findings, truncate_evidence,
};
use proptest::collection::vec;
use proptest::option;
use proptest::prelude::*;
use proptest::sample::select;
use serde_json::Value;

// ---------------------------------------------------------------------------
// Generators
// ---------------------------------------------------------------------------

/// Any Unicode text, including control characters and newlines.
fn text() -> impl Strategy<Value = String> {
    "(?s).{0,24}"
}

/// One path segment: ASCII, accented and CJK letters, emoji, spaces and dots,
/// but never `.` or `..` (`.env` and `..x` are legal).
fn segment() -> impl Strategy<Value = String> {
    "[a-zA-Z0-9_ .\\-éß日本😀]{1,8}".prop_filter("not . or ..", |s| s != "." && s != "..")
}

fn rel_path() -> impl Strategy<Value = RelPath> {
    vec(segment(), 1..4)
        .prop_map(|segs| RelPath::parse(&segs.join("/")).expect("generator yields valid paths"))
}

fn lines() -> impl Strategy<Value = LineRange> {
    (1u32..100_000, 0u32..200)
        .prop_map(|(s, len)| LineRange::new(s, s + len).expect("start ≥ 1, end ≥ start"))
}

fn rule_id() -> impl Strategy<Value = String> {
    "[a-z][a-z0-9._-]{0,20}"
}

fn severity() -> impl Strategy<Value = Severity> {
    select(Severity::ALL.to_vec())
}

/// Short and multi-line evidence, plus long values around the 1000-character
/// limit built from arbitrary `char`s.
fn evidence() -> impl Strategy<Value = String> {
    prop_oneof![
        3 => "(?s).{0,80}",
        1 => vec(any::<char>(), 990..1010).prop_map(String::from_iter),
        1 => vec(any::<char>(), 1010..1600).prop_map(String::from_iter),
    ]
}

/// Secret values of every length class: ≤ 8 characters (fully masked) and
/// longer (first four kept), with multi-byte characters.
fn secret_value() -> impl Strategy<Value = String> {
    prop_oneof!["(?s).{1,8}", "(?s).{9,40}", "[A-Za-z0-9+/]{9,40}"]
}

fn tags() -> impl Strategy<Value = Vec<String>> {
    // A small pool makes duplicates likely; arbitrary text adds odd values.
    let tag = prop_oneof![
        select(vec![
            "CWE-79",
            "CWE-89",
            "CWE-798",
            "OWASP-A03",
            "CVE-2021-23337"
        ])
        .prop_map(str::to_owned),
        text(),
    ];
    vec(tag, 0..6)
}

fn engines() -> impl Strategy<Value = Vec<Engine>> {
    vec(select(Engine::ALL.to_vec()), 1..5)
}

fn trace_step() -> impl Strategy<Value = TraceStep> {
    (
        rel_path(),
        1u32..10_000,
        select(vec![
            TraceStepKind::Source,
            TraceStepKind::Propagate,
            TraceStepKind::Sink,
        ]),
    )
        .prop_map(|(file, line, step)| TraceStep { file, line, step })
}

fn relationship() -> impl Strategy<Value = Relationship> {
    select(vec![
        Relationship::Direct,
        Relationship::Transitive,
        Relationship::Unknown,
    ])
}

fn misconfig() -> impl Strategy<Value = MisconfigurationDetails> {
    (option::of(text()), text()).prop_map(|(resource, resolution)| MisconfigurationDetails {
        resource,
        resolution,
    })
}

/// Details of all eight Kinds. CVSS and EPSS are arbitrary finite floats in
/// their ranges, which exercises float formatting in the JSON round trip.
fn details() -> impl Strategy<Value = Details> {
    prop_oneof![
        (
            text(),
            text(),
            text(),
            text(),
            option::of(text()),
            relationship(),
            rel_path(),
            vec(text(), 0..3)
        )
            .prop_map(
                |(name, version, ecosystem, purl, cpe, relationship, source_file, licenses)| {
                    Details::Sbom(SbomDetails {
                        name,
                        version,
                        ecosystem,
                        purl,
                        cpe,
                        relationship,
                        source_file,
                        licenses,
                    })
                }
            ),
        (
            (text(), vec(text(), 0..3), text(), text(), text()),
            (
                option::of(0.0f64..=10.0),
                option::of(text()),
                option::of(any::<bool>()),
                option::of(0.0f64..=1.0),
                select(vec![AdvisorySource::Bskg, AdvisorySource::Osv]),
                option::of(any::<bool>()),
                option::of(select(vec![
                    Reachable::Yes,
                    Reachable::No,
                    Reachable::Unknown
                ])),
            ),
        )
            .prop_map(
                |(
                    (advisory_id, aliases, purl, installed_version, fixed_version),
                    (cvss, cvss_vector, kev, epss, source, ignore_expired, reachable),
                )| {
                    Details::Vulnerability(VulnerabilityDetails {
                        advisory_id,
                        aliases,
                        purl,
                        installed_version,
                        fixed_version,
                        cvss,
                        cvss_vector,
                        kev,
                        epss,
                        source,
                        ignore_expired,
                        reachable,
                    })
                }
            ),
        misconfig().prop_map(Details::Misconfiguration),
        option::of(select(vec![
            Verification::Active,
            Verification::Inactive,
            Verification::Unknown
        ]))
        .prop_map(|verification| Details::Secret(SecretDetails {
            redacted: String::new(),
            verification,
            ..Default::default()
        })),
        misconfig().prop_map(Details::Posture),
        text().prop_map(
            |category| Details::DataClassification(DataClassificationDetails { category })
        ),
        (text(), text()).prop_map(|(provider, model_or_sdk)| Details::AiInventory(
            AiInventoryDetails {
                provider,
                model_or_sdk
            }
        )),
        (text(), text(), vec(trace_step(), 0..3), option::of(text())).prop_map(
            |(language, cwe, trace, context)| Details::Code(CodeDetails {
                language,
                cwe,
                trace,
                context,
                fix: None,
            })
        ),
    ]
}

/// Owned form of a [`FingerprintSource`].
#[derive(Debug, Clone)]
enum Src {
    Snippet(String),
    Secret(String),
    Package { purl: String, group: Option<String> },
}

/// Owned engine-side input; [`Spec::build`] turns it into a Finding.
#[derive(Debug, Clone)]
struct Spec {
    rule_id: String,
    title: String,
    description: String,
    severity: Severity,
    file: RelPath,
    lines: LineRange,
    evidence: String,
    src: Src,
    tags: Vec<String>,
    engines: Vec<Engine>,
    resolution: Option<String>,
    details: Details,
}

impl Spec {
    fn source(&self) -> FingerprintSource<'_> {
        match &self.src {
            Src::Snippet(s) => FingerprintSource::Snippet(s),
            Src::Secret(v) => FingerprintSource::Secret(v),
            Src::Package { purl, group } => FingerprintSource::Package {
                purl,
                advisory_group: group.as_deref(),
            },
        }
    }

    fn input(&self) -> NewFinding<'_> {
        NewFinding {
            rule_id: self.rule_id.clone(),
            title: self.title.clone(),
            description: self.description.clone(),
            severity: self.severity,
            file: self.file.clone(),
            lines: self.lines,
            evidence: self.evidence.clone(),
            fingerprint: self.source(),
            tags: self.tags.clone(),
            engines: self.engines.clone(),
            resolution: self.resolution.clone(),
            details: self.details.clone(),
        }
    }

    fn build(&self) -> Finding {
        Finding::new(self.input()).expect("generated input is valid")
    }

    fn with_lines(&self, lines: LineRange) -> Spec {
        Spec {
            lines,
            ..self.clone()
        }
    }
}

/// Valid Finding inputs. The fingerprint source follows the Kind: secrets
/// use the secret value (planted in the evidence, possibly past the
/// truncation point), sbom and vulnerability use a purl, the rest a snippet.
fn spec_from(
    rule: impl Strategy<Value = String>,
    file: impl Strategy<Value = RelPath>,
    lines: impl Strategy<Value = LineRange>,
) -> impl Strategy<Value = Spec> {
    (
        (details(), rule, text(), text(), severity(), file, lines),
        (
            evidence(),
            secret_value(),
            text(),
            text(),
            option::of(text()),
        ),
        (tags(), engines(), option::of(text())),
    )
        .prop_map(
            |(
                (details, rule_id, title, description, severity, file, lines),
                (raw, secret, suffix, purl, group),
                (tags, engines, resolution),
            )| {
                let (src, evidence) = match details.kind() {
                    Kind::Secret => (
                        Src::Secret(secret.clone()),
                        format!("{raw}{secret}{suffix}{secret}"),
                    ),
                    Kind::Sbom | Kind::Vulnerability => (Src::Package { purl, group }, raw),
                    _ => (Src::Snippet(raw.clone()), raw),
                };
                Spec {
                    rule_id,
                    title,
                    description,
                    severity,
                    file,
                    lines,
                    evidence,
                    src,
                    tags,
                    engines,
                    resolution,
                    details,
                }
            },
        )
}

fn spec() -> impl Strategy<Value = Spec> {
    spec_from(rule_id(), rel_path(), lines())
}

fn engine_status() -> impl Strategy<Value = EngineStatus> {
    (
        select(Engine::ALL.to_vec()),
        0u8..3,
        text(),
        option::of(text()),
        option::of(any::<u64>()),
    )
        .prop_map(|(e, state, reason, data_source, unresolved_purls)| {
            let mut s = match state {
                0 => EngineStatus::ran(e),
                1 => EngineStatus::skipped(e, reason),
                _ => EngineStatus::failed(e, reason),
            };
            s.data_source = data_source;
            s.unresolved_purls = unresolved_purls;
            s
        })
}

fn package() -> impl Strategy<Value = Package> {
    (
        (text(), text(), text(), text(), option::of(text())),
        (
            relationship(),
            rel_path(),
            vec(text(), 0..3),
            vec(text(), 0..3),
        ),
    )
        .prop_map(
            |(
                (name, version, ecosystem, purl, cpe),
                (relationship, source_file, licenses, tags),
            )| Package {
                name,
                version,
                ecosystem,
                purl,
                cpe,
                relationship,
                source_file,
                licenses,
                tags,
            },
        )
}

fn report() -> impl Strategy<Value = Report> {
    let suppression = (
        select(vec![
            SuppressionSource::Inline,
            SuppressionSource::IgnoreFile,
            SuppressionSource::Vex,
        ]),
        text(),
    )
        .prop_map(|(source, reason)| Suppression { source, reason });
    let skipped = (
        rel_path(),
        select(vec![
            SkipReason::TooLarge,
            SkipReason::Unreadable,
            SkipReason::SymlinkOutsideTarget,
            SkipReason::Binary,
        ]),
    )
        .prop_map(|(file, reason)| Skipped { file, reason });
    let warning = (
        "[a-z_]{1,20}",
        text(),
        option::of(rel_path()),
        option::of(rule_id()),
    )
        .prop_map(|(code, message, file, rule_id)| Warning {
            code,
            message,
            file,
            rule_id,
        });
    let dependency = (text(), text()).prop_map(|(from, to)| Dependency { from, to });
    (
        (text(), text(), text()),
        (vec(spec(), 0..4), vec((spec(), suppression), 0..3)),
        (
            vec(skipped, 0..3),
            vec(warning, 0..3),
            vec(engine_status(), 0..4),
        ),
        (vec(package(), 0..3), vec(dependency, 0..3)),
    )
        .prop_map(
            |(
                (version, pack, target),
                (findings, suppressed),
                (skipped, warnings, engines),
                (packages, dependencies),
            )| {
                let mut r = Report::new(Tool::new(version, pack), target);
                r.findings = findings.iter().map(Spec::build).collect();
                r.suppressed = suppressed
                    .into_iter()
                    .map(|(s, suppression)| SuppressedFinding {
                        finding: s.build(),
                        suppression,
                    })
                    .collect();
                r.skipped = skipped;
                r.warnings = warnings;
                r.engines = engines;
                r.packages = packages;
                r.dependencies = dependencies;
                r
            },
        )
}

static VALIDATOR: LazyLock<jsonschema::Validator> = LazyLock::new(|| {
    jsonschema::validator_for(&output_schema()).expect("committed schema compiles")
});

fn strictly_increasing(v: &Value) -> bool {
    let items: Vec<&str> = v
        .as_array()
        .expect("array")
        .iter()
        .map(|x| x.as_str().expect("string"))
        .collect();
    items.windows(2).all(|w| w[0] < w[1])
}

fn config(cases: u32) -> ProptestConfig {
    ProptestConfig {
        cases,
        ..ProptestConfig::default()
    }
}

// ---------------------------------------------------------------------------
// Properties
// ---------------------------------------------------------------------------

proptest! {
    #![proptest_config(config(200))]

    // Feature: bellu-scan, Property 3: Finding invariants
    /// **Validates: Requirements 2.1, 2.2, 2.3, 2.5, 2.6, 3.4**
    #[test]
    fn prop3_finding_invariants(s in spec()) {
        let f = s.build();
        let v = serde_json::to_value(&f).unwrap();
        let o = v.as_object().unwrap();

        let kinds: Vec<&str> = Kind::ALL.iter().map(|k| k.as_str()).collect();
        prop_assert!(kinds.contains(&v["kind"].as_str().unwrap()));
        prop_assert_eq!(&v["details"]["type"], &v["kind"]);
        for key in [
            "kind", "rule_id", "title", "description", "severity", "file", "start_line", "end_line",
            "evidence", "stable_id", "evidence_fingerprint", "tags", "engines", "details",
        ] {
            prop_assert!(o.contains_key(key), "missing {}", key);
        }
        prop_assert!(!f.rule_id().is_empty());

        let file = v["file"].as_str().unwrap();
        prop_assert!(!file.starts_with('/'));
        prop_assert!(file.split('/').all(|seg| !seg.is_empty() && seg != "." && seg != ".."));
        prop_assert_eq!(file, s.file.as_str());

        let (start, end) = (v["start_line"].as_u64().unwrap(), v["end_line"].as_u64().unwrap());
        prop_assert!(1 <= start && start <= end);
        prop_assert_eq!((start, end), (u64::from(s.lines.start()), u64::from(s.lines.end())));

        prop_assert!(f.evidence().chars().count() <= MAX_EVIDENCE_CHARS);
        prop_assert!(is_stable_id(f.evidence_fingerprint()));

        prop_assert!(strictly_increasing(&v["tags"]), "tags not sorted and distinct: {}", v["tags"]);
        prop_assert!(strictly_increasing(&v["engines"]), "engines not sorted and distinct: {}", v["engines"]);
        let want_tags: BTreeSet<String> = s.tags.iter().cloned().collect();
        prop_assert_eq!(f.tags(), &want_tags);
        let want_engines: BTreeSet<Engine> = s.engines.iter().copied().collect();
        prop_assert_eq!(f.engines(), &want_engines);
    }

    // Feature: bellu-scan, Property 4: Evidence truncation
    /// **Validates: Requirements 2.6**
    #[test]
    fn prop4_evidence_truncation(s in evidence()) {
        let t = truncate_evidence(&s);
        let n = s.chars().count();
        prop_assert!(t.chars().count() <= MAX_EVIDENCE_CHARS);
        if n <= MAX_EVIDENCE_CHARS {
            prop_assert_eq!(t.as_ref(), s.as_str());
        } else {
            prop_assert_eq!(t.chars().count(), MAX_EVIDENCE_CHARS);
            prop_assert!(t.ends_with(TRUNCATION_MARKER));
            let keep = MAX_EVIDENCE_CHARS - TRUNCATION_MARKER.chars().count();
            let prefix: String = s.chars().take(keep).collect();
            prop_assert!(t.starts_with(&prefix));
        }
    }

    // Feature: bellu-scan, Property 5: Stable_ID determinism and line independence
    /// **Validates: Requirements 2.11, 2.12, 2.13**
    #[test]
    fn prop5_stable_id_determinism_and_line_independence(
        s in spec(),
        delta in 0u32..50_000,
        insert in any::<bool>(),
    ) {
        let a = s.build();
        prop_assert!(is_stable_id(a.stable_id()), "{:?}", a.stable_id());

        // Two scans of the same content give the same Finding.
        let again = s.clone().build();
        prop_assert_eq!(&a, &again);

        // Insert `delta` lines above the Finding, or remove up to `delta`
        // lines above it (never more than there are).
        let (start, end) = (s.lines.start(), s.lines.end());
        let shift = if insert { delta } else { delta.min(start - 1) };
        let moved = if insert {
            LineRange::new(start + shift, end + shift)
        } else {
            LineRange::new(start - shift, end - shift)
        }
        .unwrap();
        let b = s.with_lines(moved).build();
        prop_assert_eq!(a.stable_id(), b.stable_id());
        prop_assert_eq!(a.evidence_fingerprint(), b.evidence_fingerprint());
        prop_assert_eq!(b.start_line(), moved.start());
    }

    // Feature: bellu-scan, Property 7: Output ordering
    /// **Validates: Requirements 2.15, 4.4**
    #[test]
    fn prop7_output_ordering(
        specs in vec(
            spec_from(
                select(vec!["a.rule", "b.rule", "c.rule"]).prop_map(str::to_owned),
                select(vec!["a.py", "b/c.py", "b/日本.py", "Z.py"]).prop_map(|p| RelPath::parse(p).unwrap()),
                (1u32..5).prop_map(|l| LineRange::line(l).unwrap()),
            ),
            0..12,
        )
    ) {
        let input: Vec<Finding> = specs.iter().map(Spec::build).collect();
        let mut sorted = input.clone();
        sort_findings(&mut sorted);

        // A permutation of the input.
        let as_json = |v: &[Finding]| {
            let mut out: Vec<String> = v.iter().map(|f| serde_json::to_string(f).unwrap()).collect();
            out.sort();
            out
        };
        prop_assert_eq!(as_json(&input), as_json(&sorted));

        // Severity desc, file asc, start_line asc, rule_id asc.
        let key = |f: &Finding| (Reverse(f.severity()), f.file().clone(), f.start_line(), f.rule_id().to_owned());
        for w in sorted.windows(2) {
            prop_assert!(key(&w[0]) <= key(&w[1]), "{:?} before {:?}", key(&w[0]), key(&w[1]));
        }
    }

    // Feature: bellu-scan, Property 15: Secret redaction
    /// **Validates: Requirements 9.1, 9.4**
    #[test]
    fn prop15_secret_redaction(v in prop_oneof!["(?s).{0,8}", secret_value()], pre in text(), post in text()) {
        let r = redact(&v);
        let n = v.chars().count();
        if n <= 8 {
            prop_assert_eq!(r.as_str(), REDACTION_MASK);
        } else {
            let first4: String = v.chars().take(4).collect();
            prop_assert_eq!(&r, &format!("{first4}{REDACTION_MASK}"));
        }
        // At most 4 characters of v are kept, and they are its prefix.
        let kept = r.strip_suffix(REDACTION_MASK).unwrap();
        prop_assert!(kept.chars().count() <= 4);
        prop_assert!(v.starts_with(kept));

        // In a secret Finding, `details.redacted` is redact(v) and every
        // occurrence of v in the evidence is redacted before truncation.
        if !v.is_empty() {
            let raw = format!("{pre}{v}{post}{v}");
            let f = Finding::new(NewFinding {
                rule_id: "secrets.generic".into(),
                title: String::new(),
                description: String::new(),
                severity: Severity::High,
                file: RelPath::parse(".env").unwrap(),
                lines: LineRange::whole_file(),
                evidence: raw.clone(),
                fingerprint: FingerprintSource::Secret(&v),
                tags: vec![],
                engines: vec![Engine::Secrets],
                resolution: None,
                details: Details::Secret(SecretDetails { redacted: String::new(), verification: None, ..Default::default() }),
            })
            .unwrap();
            prop_assert_eq!(f.details(), &Details::Secret(SecretDetails { redacted: r.clone(), verification: None, ..Default::default() }));
            let want = truncate_evidence(&redact_in(&raw, &v)).into_owned();
            prop_assert_eq!(f.evidence(), want.as_str());
        }
    }
}

proptest! {
    #![proptest_config(config(100))]

    // Feature: bellu-scan, Property 6: Finding_Format JSON round trip and schema validity
    /// **Validates: Requirements 2.7, 2.10, 2.16, 4.1**
    #[test]
    fn prop6_json_round_trip_and_schema_validity(r in report()) {
        let s1 = serde_json::to_string(&r).unwrap();
        let back: Report = serde_json::from_str(&s1).map_err(|e| TestCaseError::fail(format!("{e}: {s1}")))?;
        let s2 = serde_json::to_string(&back).unwrap();
        prop_assert_eq!(&s2, &s1);

        let doc: Value = serde_json::from_str(&s1).unwrap();
        for list in ["findings", "suppressed", "skipped", "warnings", "engines", "packages", "dependencies"] {
            prop_assert!(doc[list].is_array(), "root list {} missing", list);
        }
        let errors: Vec<String> = VALIDATOR.iter_errors(&doc).map(|e| format!("{e} at {}", e.instance_path)).collect();
        prop_assert!(errors.is_empty(), "{:#?}", errors);
    }
}
