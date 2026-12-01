//! Property tests for the writers (task 7.4; Properties 1, 13, 14). The
//! example tests and the schema files are in `writers.rs`.
use std::collections::{BTreeMap, BTreeSet};
use std::path::PathBuf;
use std::sync::OnceLock;

use bellu_scan_finding::{
    Dependency, Details, Engine, Finding, FingerprintSource, LineRange, MisconfigurationDetails,
    NewFinding, Package, RelPath, Relationship, Report, Severity, Tool,
};
use bellu_scan_output::{Format, cyclonedx, sarif};
use proptest::prelude::*;
use serde_json::Value;

fn load(name: &str) -> Value {
    let path = PathBuf::from(env!("CARGO_MANIFEST_DIR"))
        .join("../../testdata/schemas")
        .join(name);
    let text = std::fs::read_to_string(&path).unwrap_or_else(|e| panic!("{}: {e}", path.display()));
    serde_json::from_str(&text).unwrap()
}

fn sarif_validator() -> &'static jsonschema::Validator {
    static V: OnceLock<jsonschema::Validator> = OnceLock::new();
    V.get_or_init(|| jsonschema::validator_for(&load("sarif-schema-2.1.0.json")).unwrap())
}

fn cyclonedx_validator() -> &'static jsonschema::Validator {
    static V: OnceLock<jsonschema::Validator> = OnceLock::new();
    V.get_or_init(|| {
        let base = "http://cyclonedx.org/schema/";
        let mut opts = jsonschema::options();
        for name in ["spdx.schema.json", "jsf-0.82.schema.json"] {
            opts = opts.with_resource(
                format!("{base}{name}"),
                jsonschema::Resource::from_contents(load(name)).unwrap(),
            );
        }
        opts.build(&load("bom-1.6.schema.json")).unwrap()
    })
}

fn errors(v: &jsonschema::Validator, doc: &Value) -> Vec<String> {
    v.iter_errors(doc)
        .map(|e| format!("{} at {}", e, e.instance_path))
        .collect()
}

fn severity() -> impl Strategy<Value = Severity> {
    prop::sample::select(Severity::ALL.to_vec())
}

prop_compose! {
    fn finding()(
        rule in prop::sample::select(vec!["iac.a.one", "iac.b.two", "code.py.three", "secrets.x.y"]),
        file in prop::sample::select(vec!["main.tf", "a b/c.tf", "src/ü.py", "x/y/z.yaml"]),
        line in 1u32..500,
        span in 0u32..5,
        sev in severity(),
        title in "[A-Za-z ]{0,12}",
        evidence in "[ -~]{0,30}",
    ) -> Finding {
        Finding::new(NewFinding {
            rule_id: rule.into(),
            title,
            description: "d".into(),
            severity: sev,
            file: RelPath::parse(file).unwrap(),
            lines: LineRange::new(line, line + span).unwrap(),
            evidence,
            fingerprint: FingerprintSource::Snippet(rule),
            tags: vec!["CWE-284".into()],
            engines: vec![Engine::Iac],
            resolution: None,
            details: Details::Misconfiguration(MisconfigurationDetails {
                resource: None,
                resolution: "fix".into(),
            }),
        })
        .unwrap()
    }
}

const NAMES: [&str; 5] = ["a", "b", "c", "@scope/d", "e"];
const VERSIONS: [&str; 3] = ["1.0.0", "2.0.0-rc.1", ""];

fn purl(name: &str, version: &str) -> String {
    let name = name.replace('@', "%40");
    if version.is_empty() {
        format!("pkg:npm/{name}")
    } else {
        format!("pkg:npm/{name}@{version}")
    }
}

prop_compose! {
    fn package()(
        name in prop::sample::select(NAMES.to_vec()),
        version in prop::sample::select(VERSIONS.to_vec()),
        rel in prop::sample::select(vec![Relationship::Direct, Relationship::Transitive, Relationship::Unknown]),
        src in prop::sample::select(vec!["package-lock.json", "web/package-lock.json"]),
        licenses in prop::sample::subsequence(vec!["MIT", "Apache-2.0 OR MIT", "Custom License"], 0..2),
    ) -> Package {
        Package {
            name: name.into(),
            version: version.into(),
            ecosystem: "npm".into(),
            purl: purl(name, version),
            cpe: None,
            relationship: rel,
            source_file: RelPath::parse(src).unwrap(),
            licenses: licenses.into_iter().map(String::from).collect(),
            tags: vec![],
        }
    }
}

/// Edges between generated purls, plus edges to purls no package has.
fn edges() -> impl Strategy<Value = Vec<Dependency>> {
    let any_purl = (
        prop::sample::select(NAMES.to_vec()),
        prop::sample::select(VERSIONS.to_vec()),
    )
        .prop_map(|(n, v)| purl(n, v));
    let endpoint = prop_oneof![9 => any_purl, 1 => Just("pkg:npm/missing@9".to_owned())];
    prop::collection::vec(
        (endpoint.clone(), endpoint).prop_map(|(from, to)| Dependency { from, to }),
        0..12,
    )
}

fn report(findings: Vec<Finding>, packages: Vec<Package>, deps: Vec<Dependency>) -> Report {
    let mut r = Report::new(Tool::new("0.1.0", "2025.1.0"), ".");
    r.findings = findings;
    r.packages = packages;
    r.dependencies = deps;
    r
}

proptest! {
    #![proptest_config(ProptestConfig::with_cases(64))]

    // Feature: bellu-scan, Property 13: SARIF mapping
    /// **Validates: Requirements 4.2, 4.3**
    #[test]
    fn sarif_mapping(findings in prop::collection::vec(finding(), 0..8)) {
        let r = report(findings, vec![], vec![]);
        let doc: Value = serde_json::from_str(&sarif::render(&r).unwrap()).unwrap();
        let errs = errors(sarif_validator(), &doc);
        prop_assert!(errs.is_empty(), "{:#?}", errs);
        let results = doc["runs"][0]["results"].as_array().unwrap();
        prop_assert_eq!(results.len(), r.findings.len());
        for (res, f) in results.iter().zip(&r.findings) {
            let want = match f.severity() {
                Severity::Critical | Severity::High => "error",
                Severity::Medium => "warning",
                Severity::Low | Severity::Info => "note",
            };
            prop_assert_eq!(res["level"].as_str(), Some(want));
            prop_assert_eq!(res["ruleId"].as_str(), Some(f.rule_id()));
            prop_assert_eq!(
                res["partialFingerprints"][sarif::FINGERPRINT_KEY].as_str(),
                Some(f.stable_id())
            );
        }
    }

    // Feature: bellu-scan, Property 14: CycloneDX components
    /// **Validates: Requirements 4.6, 4.7, 12.7, 12.8**
    #[test]
    fn cyclonedx_components(
        packages in prop::collection::vec(package(), 0..10),
        deps in edges(),
    ) {
        let r = report(vec![], packages, deps);
        let doc: Value = serde_json::from_str(&cyclonedx::render(&r).unwrap()).unwrap();
        let errs = errors(cyclonedx_validator(), &doc);
        prop_assert!(errs.is_empty(), "{:#?}", errs);

        let purls: BTreeSet<&str> = r.packages.iter().map(|p| p.purl.as_str()).collect();
        let comps = doc["components"].as_array().unwrap();
        let listed: Vec<&str> = comps.iter().map(|c| c["purl"].as_str().unwrap()).collect();
        prop_assert_eq!(listed.len(), purls.len(), "each purl exactly once");
        prop_assert_eq!(listed.iter().copied().collect::<BTreeSet<_>>(), purls.clone());

        // One dependency entry per recorded edge between known components.
        let want: BTreeSet<(&str, &str)> = r
            .dependencies
            .iter()
            .filter(|d| purls.contains(d.from.as_str()) && purls.contains(d.to.as_str()))
            .map(|d| (d.from.as_str(), d.to.as_str()))
            .collect();
        let mut got: BTreeSet<(String, String)> = BTreeSet::new();
        let mut per_ref: BTreeMap<String, usize> = BTreeMap::new();
        for entry in doc["dependencies"].as_array().unwrap() {
            let from = entry["ref"].as_str().unwrap().to_owned();
            *per_ref.entry(from.clone()).or_default() += 1;
            if from == cyclonedx::ROOT_REF {
                continue;
            }
            for to in entry["dependsOn"].as_array().unwrap() {
                let fresh = got.insert((from.clone(), to.as_str().unwrap().to_owned()));
                prop_assert!(fresh, "edge listed twice");
            }
        }
        let want: BTreeSet<(String, String)> =
            want.into_iter().map(|(a, b)| (a.to_owned(), b.to_owned())).collect();
        prop_assert_eq!(got, want);
        prop_assert!(per_ref.values().all(|n| *n == 1), "one entry per ref");
    }

    // Feature: bellu-scan, Property 1: Engine selection and argument validation
    /// **Validates: Requirements 1.10**
    ///
    /// `--format` accepts exactly the supported names; the error for any
    /// other value names it and every valid format.
    #[test]
    fn format_values_are_validated(
        value in prop_oneof![
            prop::sample::select(Format::ALL.iter().map(|f| f.as_str().to_owned()).collect::<Vec<_>>()),
            "[a-zA-Z-]{0,10}",
        ],
    ) {
        let valid = Format::ALL.iter().any(|f| f.as_str() == value);
        match value.parse::<Format>() {
            Ok(f) => {
                prop_assert!(valid);
                prop_assert_eq!(f.as_str(), value.as_str());
            }
            Err(e) => {
                prop_assert!(!valid);
                let msg = e.to_string();
                let quoted = format!("`{value}`");
                prop_assert!(msg.contains(&quoted), "{}", msg);
                for f in Format::ALL {
                    prop_assert!(msg.contains(f.as_str()), "{}", msg);
                }
            }
        }
    }
}
