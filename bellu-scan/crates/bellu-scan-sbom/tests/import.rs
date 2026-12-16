//! SBOM import (`--sbom`, Req 12.10 to 12.12): component rules, error
//! cases, the Orchestrator path, and the round trip with the output writers
//! (design Properties 58 and 59).
use std::collections::{BTreeMap, BTreeSet};
use std::path::PathBuf;
use std::sync::Arc;
use std::sync::atomic::{AtomicU64, Ordering};

use bellu_scan_config::{IgnoreDate, Settings};
use bellu_scan_core::{Engine, EngineName, Orchestrator, ScanRequest};
use bellu_scan_finding::{Dependency, Package, RelPath, Relationship, Report, Tool};
use bellu_scan_output::{cyclonedx, cyclonedx_xml, spdx};
use bellu_scan_rules::RulePack;
use bellu_scan_sbom::{
    Imported, Purl, SbomImportEngine, cpe_for, import_bytes, import_file, source_label,
};
use proptest::prelude::*;

fn src() -> RelPath {
    RelPath::parse("bom.json").unwrap()
}

fn import(doc: &str) -> Imported {
    import_bytes(doc.as_bytes(), &src()).unwrap()
}

fn names(i: &Imported) -> Vec<(String, String, String)> {
    i.packages
        .iter()
        .map(|p| (p.ecosystem.clone(), p.name.clone(), p.version.clone()))
        .collect()
}

fn t(a: &str, b: &str, c: &str) -> (String, String, String) {
    (a.to_owned(), b.to_owned(), c.to_owned())
}

// ---- Property 59: component rules --------------------------------------

#[test]
fn cyclonedx_nested_components_are_visited() {
    let i = import(
        r#"{"bomFormat":"CycloneDX","specVersion":"1.5","components":[
        {"name":"a","version":"1","purl":"pkg:npm/a@1","components":[
          {"name":"b","version":"2","purl":"pkg:npm/b@2","components":[
            {"name":"c","version":"3","purl":"pkg:pypi/c@3"}]}]}]}"#,
    );
    assert_eq!(
        names(&i),
        [t("npm", "a", "1"), t("npm", "b", "2"), t("pypi", "c", "3")]
    );
    assert!(i.packages.iter().all(|p| p.source_file == src()));
}

#[test]
fn component_without_purl_and_cpe_is_skipped_with_a_warning() {
    let i = import(
        r#"{"bomFormat":"CycloneDX","specVersion":"1.6","components":[
        {"type":"file","name":"/app/Cargo.lock"},
        {"name":"lonely","version":"1"},{"name":"ok","version":"1","purl":"pkg:npm/ok@1"}]}"#,
    );
    assert_eq!(names(&i), [t("npm", "ok", "1")]);
    assert_eq!(i.warnings.len(), 1);
    assert!(i.warnings[0].contains("lonely@1"), "{:?}", i.warnings);
}

#[test]
fn unparsable_purl_keeps_name_and_version() {
    let i = import(
        r#"{"bomFormat":"CycloneDX","specVersion":"1.6","components":[
        {"name":"odd","version":"4.5","purl":"pkg:npm/odd@%zz"}]}"#,
    );
    assert_eq!(names(&i), [t("generic", "odd", "4.5")]);
    assert_eq!(i.packages[0].purl, "pkg:generic/odd@4.5");
    assert!(
        i.warnings[0].contains("unparsable purl"),
        "{:?}",
        i.warnings
    );
}

#[test]
fn missing_name_and_version_come_from_the_purl() {
    let i = import(
        r#"{"bomFormat":"CycloneDX","specVersion":"1.6","components":[
        {"purl":"pkg:maven/org.apache/commons-lang3@3.12.0"},
        {"name":"x","purl":"pkg:gem/rails"},
        {"name":"x","version":"9","purl":"pkg:gem/rails"}]}"#,
    );
    assert_eq!(
        names(&i)[0],
        t("maven", "org.apache:commons-lang3", "3.12.0")
    );
    // The third entry has the same name but a version the purl lacked.
    assert!(names(&i).contains(&t("gem", "rails", "9")));
}

#[test]
fn cpe_only_component_is_kept() {
    let i = import(
        r#"{"bomFormat":"CycloneDX","specVersion":"1.6","components":[
        {"name":"openssl","cpe":"cpe:2.3:a:openssl:openssl:1.1.1k:*:*:*:*:*:*:*"}]}"#,
    );
    assert_eq!(names(&i), [t("generic", "openssl", "1.1.1k")]);
    assert!(
        i.packages[0]
            .cpe
            .as_deref()
            .unwrap()
            .starts_with("cpe:2.3:a:openssl")
    );
}

#[test]
fn nesting_beyond_the_limit_is_an_error() {
    let mut doc = String::new();
    let depth = bellu_scan_sbom::MAX_DEPTH + 3;
    for _ in 0..depth {
        doc.push_str(r#"{"name":"n","purl":"pkg:npm/n@1","components":["#);
    }
    doc.push_str(&"]}".repeat(depth));
    let doc = format!(r#"{{"bomFormat":"CycloneDX","specVersion":"1.6","components":[{doc}]}}"#);
    let e = import_bytes(doc.as_bytes(), &src())
        .unwrap_err()
        .to_string();
    assert!(e.contains("nested deeper"), "{e}");
}

#[test]
fn invalid_and_unsupported_documents_fail() {
    for (doc, want) in [
        (r#"{"bomFormat":"CycloneDX"}"#, "specVersion"),
        (
            r#"{"bomFormat":"CycloneDX","specVersion":"2.0"}"#,
            "unsupported",
        ),
        (
            r#"{"bomFormat":"CycloneDX","specVersion":"1.6","components":{}}"#,
            "must be an array",
        ),
        (r#"{"spdxVersion":"SPDX-3.0"}"#, "unsupported SPDX"),
        (
            r#"{"spdxVersion":"SPDX-2.3","packages":3}"#,
            "must be an array",
        ),
        ("SPDXVersion: SPDX-2.3\nthis line has no tag", "line 2"),
        ("PackageName: x\n", "not recognized"),
        (
            "<bom xmlns=\"urn:other\"><components/></bom>",
            "not recognized",
        ),
        (
            "<bom xmlns=\"http://cyclonedx.org/schema/bom/1.6\"><components>",
            "invalid XML",
        ),
    ] {
        let e = import_bytes(doc.as_bytes(), &src())
            .unwrap_err()
            .to_string();
        assert!(e.contains(want), "{doc:?}: {e}");
    }
}

#[test]
fn import_file_errors_name_the_path() {
    let dir = tmp_dir("errs");
    let bad = dir.join("bad.json");
    std::fs::write(&bad, "{\"x\": 1}").unwrap();
    let missing = dir.join("missing.json");
    for p in [&bad, &missing, &dir] {
        let e = import_file(p, &src()).unwrap_err().to_string();
        assert!(e.contains(&p.display().to_string()), "{e}");
    }
    let _ = std::fs::remove_dir_all(&dir);
}

#[test]
fn cyclonedx_xml_and_relationships() {
    let i = import(
        r#"<?xml version="1.0"?>
<bom xmlns="http://cyclonedx.org/schema/bom/1.4" version="1">
  <metadata><component type="application" bom-ref="root"><name>app</name></component></metadata>
  <components>
    <component type="library" bom-ref="a"><name>a</name><version>1</version><purl>pkg:npm/a@1</purl>
      <licenses><license><id>MIT</id></license></licenses>
      <components><component type="library" bom-ref="n"><name>n</name><version>1</version><purl>pkg:npm/n@1</purl></component></components>
    </component>
    <component type="library" bom-ref="b"><name>b</name><version>2</version><purl>pkg:npm/b@2</purl></component>
    <component type="library" bom-ref="z"><name>z</name><version>3</version><purl>pkg:npm/z@3</purl></component>
  </components>
  <dependencies>
    <dependency ref="root"><dependency ref="a"/></dependency>
    <dependency ref="a"><dependency ref="b"/></dependency>
  </dependencies>
</bom>"#,
    );
    let rel: BTreeMap<_, _> = i
        .packages
        .iter()
        .map(|p| (p.name.as_str(), p.relationship))
        .collect();
    assert_eq!(rel["a"], Relationship::Direct);
    assert_eq!(rel["b"], Relationship::Transitive);
    assert_eq!(rel["z"], Relationship::Unknown);
    assert_eq!(i.packages[0].licenses, ["MIT"]);
    assert_eq!(
        i.dependencies,
        [Dependency {
            from: "pkg:npm/a@1".into(),
            to: "pkg:npm/b@2".into()
        }]
    );
}

#[test]
fn spdx_json_and_tag_value_read_the_same_packages() {
    let json = r#"{"spdxVersion":"SPDX-2.3","SPDXID":"SPDXRef-DOCUMENT","packages":[
      {"SPDXID":"SPDXRef-root","name":"app"},
      {"SPDXID":"SPDXRef-a","name":"a","versionInfo":"1","licenseDeclared":"LicenseRef-x",
       "externalRefs":[{"referenceCategory":"PACKAGE-MANAGER","referenceType":"purl","referenceLocator":"pkg:npm/a@1"}]},
      {"SPDXID":"SPDXRef-b","name":"b","externalRefs":[{"referenceCategory":"PACKAGE-MANAGER","referenceType":"purl","referenceLocator":"pkg:npm/b@2"}]},
      {"SPDXID":"SPDXRef-nothing","name":"nothing","versionInfo":"1"}],
      "hasExtractedLicensingInfos":[{"licenseId":"LicenseRef-x","name":"Custom License"}],
      "relationships":[
       {"spdxElementId":"SPDXRef-DOCUMENT","relationshipType":"DESCRIBES","relatedSpdxElement":"SPDXRef-root"},
       {"spdxElementId":"SPDXRef-root","relationshipType":"DEPENDS_ON","relatedSpdxElement":"SPDXRef-a"},
       {"spdxElementId":"SPDXRef-b","relationshipType":"DEPENDENCY_OF","relatedSpdxElement":"SPDXRef-a"}]}"#;
    let tv = "SPDXVersion: SPDX-2.3\nDataLicense: CC0-1.0\nSPDXID: SPDXRef-DOCUMENT\n\
        # a comment\n\
        PackageName: app\nSPDXID: SPDXRef-root\n\n\
        PackageName: a\nSPDXID: SPDXRef-a\nPackageVersion: 1\nPackageLicenseDeclared: LicenseRef-x\n\
        ExternalRef: PACKAGE-MANAGER purl pkg:npm/a@1\n\n\
        PackageName: b\nSPDXID: SPDXRef-b\nExternalRef: PACKAGE-MANAGER purl pkg:npm/b@2\n\n\
        PackageName: nothing\nSPDXID: SPDXRef-nothing\nPackageVersion: 1\n\n\
        LicenseID: LicenseRef-x\nExtractedText: <text>some\nmultiline text</text>\nLicenseName: Custom License\n\n\
        Relationship: SPDXRef-DOCUMENT DESCRIBES SPDXRef-root\n\
        Relationship: SPDXRef-root DEPENDS_ON SPDXRef-a\n\
        Relationship: SPDXRef-b DEPENDENCY_OF SPDXRef-a\n";
    for doc in [json, tv] {
        let i = import(doc);
        assert_eq!(names(&i), [t("npm", "a", "1"), t("npm", "b", "2")], "{doc}");
        assert_eq!(i.packages[0].licenses, ["Custom License"]);
        assert_eq!(i.packages[0].relationship, Relationship::Direct);
        // `a DEPENDENCY_OF b` is read as b -> a, so b depends on a here.
        assert_eq!(i.dependencies.len(), 1);
        // The document root has no purl and is skipped silently; the
        // package without identifiers gets one warning.
        assert_eq!(i.warnings.len(), 1, "{:?}", i.warnings);
        assert!(i.warnings[0].contains("nothing@1"));
    }
}

// ---- Orchestrator path ---------------------------------------------------

fn tmp_dir(tag: &str) -> PathBuf {
    static N: AtomicU64 = AtomicU64::new(0);
    let n = N.fetch_add(1, Ordering::Relaxed);
    let p = std::env::temp_dir().join(format!("bellu-import-{tag}-{}-{n}", std::process::id()));
    let _ = std::fs::remove_dir_all(&p);
    std::fs::create_dir_all(&p).unwrap();
    p
}

fn run(target: PathBuf, imported: Imported, merge: bool, no_walk: bool) -> Report {
    let mut settings = Settings::defaults(None);
    settings.engines = [EngineName::Sbom].into_iter().collect();
    let req = ScanRequest {
        target,
        settings,
        threads: None,
        fail_on: None,
        rules: Arc::new(RulePack::builtin().unwrap()),
        ignore_file: None,
        cache: None,
        tool_version: "0.0.0-test".into(),
        today: IgnoreDate::new(2025, 1, 1).unwrap(),
    };
    let mut o = Orchestrator::new(vec![
        Arc::new(SbomImportEngine::new(imported, merge)) as Arc<dyn Engine>
    ]);
    if no_walk {
        o = o.no_walk();
    }
    o.run(req).unwrap().report
}

#[test]
fn imported_inventory_replaces_or_joins_the_lockfile_scan() {
    let dir = tmp_dir("orch");
    std::fs::write(dir.join("requirements.txt"), "locked==1.0\n").unwrap();
    let doc = dir.join("bom.json");
    std::fs::write(
        &doc,
        r#"{"bomFormat":"CycloneDX","specVersion":"1.6","components":[
        {"name":"a","version":"1","purl":"pkg:npm/a@1"}]}"#,
    )
    .unwrap();
    let imported = import_file(&doc, &source_label(&doc).unwrap()).unwrap();
    let only =
        |r: &Report| -> BTreeSet<String> { r.packages.iter().map(|p| p.name.clone()).collect() };
    let r = run(dir.clone(), imported.clone(), false, false);
    assert_eq!(only(&r), ["a".to_owned()].into());
    assert_eq!(r.findings.len(), 1);
    let r = run(dir.clone(), imported.clone(), true, false);
    assert_eq!(only(&r), ["a".to_owned(), "locked".to_owned()].into());
    let r = run(dir.clone(), imported, true, true);
    assert_eq!(only(&r), ["a".to_owned()].into(), "no_walk reads no file");
    let _ = std::fs::remove_dir_all(&dir);
}

// ---- Property 58: round trip with the output writers ---------------------

type Row = (String, String, String, Option<String>, Vec<String>);

fn rows(packages: &[Package]) -> BTreeMap<String, Row> {
    packages
        .iter()
        .map(|p| {
            (
                p.purl.clone(),
                (
                    p.ecosystem.clone(),
                    p.name.clone(),
                    p.version.clone(),
                    p.cpe.clone(),
                    p.licenses.clone(),
                ),
            )
        })
        .collect()
}

fn report_of(
    spec: &[(&'static str, String, String, bool, Option<&'static str>)],
    edges: &[(usize, usize)],
) -> Report {
    let mut r = Report::new(Tool::new("0.0.0", "rp"), "target");
    let mut purls: Vec<String> = Vec::new();
    for (ty, name, version, direct, license) in spec {
        let Some(p) = Purl::new(ty, name, Some(version)) else {
            continue;
        };
        let purl = p.to_string();
        if purls.contains(&purl) {
            continue;
        }
        purls.push(purl.clone());
        r.packages.push(Package {
            name: p.full_name(),
            version: version.clone(),
            ecosystem: (*ty).to_owned(),
            cpe: cpe_for(ty, &p.full_name(), version),
            purl,
            relationship: if *direct {
                Relationship::Direct
            } else {
                Relationship::Transitive
            },
            source_file: RelPath::parse("lock/package-lock.json").unwrap(),
            licenses: license.map(str::to_owned).into_iter().collect(),
            tags: Vec::new(),
        });
    }
    let n = purls.len();
    if n > 0 {
        for (a, b) in edges {
            let (a, b) = (a % n, b % n);
            if a != b {
                r.dependencies.push(Dependency {
                    from: purls[a].clone(),
                    to: purls[b].clone(),
                });
            }
        }
    }
    r.dependencies.sort();
    r.dependencies.dedup();
    r
}

fn check_round_trip(r: &Report) -> Result<(), TestCaseError> {
    let docs: Vec<(&str, String)> = vec![
        ("cdx-json", cyclonedx::render(r).unwrap()),
        ("cdx-xml", cyclonedx_xml::render(r)),
        ("spdx-json", spdx::render_json(r).unwrap()),
        ("spdx-tv", spdx::render_tag_value(r)),
    ];
    for (kind, doc) in docs {
        let i = import_bytes(doc.as_bytes(), &src())
            .map_err(|e| TestCaseError::fail(format!("{kind}: {e}\n{doc}")))?;
        prop_assert_eq!(rows(&i.packages), rows(&r.packages), "{}", kind);
        let direct = |ps: &[Package]| -> BTreeSet<String> {
            ps.iter()
                .filter(|p| p.relationship == Relationship::Direct)
                .map(|p| p.purl.clone())
                .collect()
        };
        prop_assert_eq!(direct(&i.packages), direct(&r.packages), "{}", kind);
        let mut want = r.dependencies.clone();
        want.sort();
        let mut got = i.dependencies.clone();
        got.sort();
        prop_assert_eq!(got, want, "{}", kind);
        prop_assert!(i.packages.iter().all(|p| p.source_file == src()));
    }
    Ok(())
}

fn spec() -> impl Strategy<Value = Vec<(&'static str, String, String, bool, Option<&'static str>)>>
{
    let seg = "[A-Za-z0-9][A-Za-z0-9._-]{0,6}";
    let ver = "[0-9][0-9A-Za-z.+~_-]{0,6}";
    let ty = prop_oneof![
        Just("npm"),
        Just("pypi"),
        Just("cargo"),
        Just("gem"),
        Just("nuget"),
        Just("golang"),
        Just("maven"),
    ];
    let lic = prop_oneof![
        Just(None),
        Just(Some("MIT")),
        Just(Some("Apache-2.0")),
        Just(Some("GPL-3.0-only")),
    ];
    proptest::collection::vec(
        (ty, seg, seg, ver, any::<bool>(), lic).prop_map(|(ty, a, b, v, d, l)| {
            let name = match ty {
                "maven" => format!("{a}:{b}"),
                "golang" => format!("{a}.com/{b}/x"),
                _ => a,
            };
            (ty, name, v, d, l)
        }),
        0..8,
    )
}

proptest! {
    // Feature: bellu-scan, Property 58: SBOM import round trip
    /// **Validates: Requirements 12.7, 12.9, 12.10**
    #[test]
    fn prop58_import_round_trips_the_writers(
        spec in spec(),
        edges in proptest::collection::vec((0usize..8, 0usize..8), 0..10),
    ) {
        check_round_trip(&report_of(&spec, &edges))?;
    }
}

// ---- Property 59: component rules, generated -----------------------------

/// One generated component: how much of its identity the document gives.
#[derive(Debug, Clone, Copy)]
enum Kind {
    /// Name and version, no purl and no CPE: skipped with one warning.
    Bare,
    /// Name, version and a purl that does not parse: one generic package.
    BadPurl,
    /// A purl only: name and version come from the purl.
    PurlOnly,
    /// A name and a purl that holds the version.
    NameAndPurl,
}

fn kinds() -> impl Strategy<Value = Vec<(Kind, usize)>> {
    proptest::collection::vec(
        (
            prop_oneof![
                Just(Kind::Bare),
                Just(Kind::BadPurl),
                Just(Kind::PurlOnly),
                Just(Kind::NameAndPurl)
            ],
            0usize..3,
        ),
        0..8,
    )
}

fn cdx_component(i: usize, kind: Kind, nest: usize) -> String {
    let body = match kind {
        Kind::Bare => format!(r#""name":"c{i}","version":"1.{i}""#),
        Kind::BadPurl => {
            format!(r#""name":"c{i}","version":"1.{i}","purl":"pkg:npm/c{i}@%zz""#)
        }
        Kind::PurlOnly => format!(r#""purl":"pkg:npm/c{i}@1.{i}""#),
        Kind::NameAndPurl => format!(r#""name":"c{i}","purl":"pkg:npm/c{i}@1.{i}""#),
    };
    // Wrap the component in `nest` parents, each a plain library.
    let mut doc = format!("{{{body}}}");
    for d in 0..nest {
        doc = format!(
            r#"{{"name":"w{i}x{d}","version":"0","purl":"pkg:npm/w{i}x{d}@0","components":[{doc}]}}"#
        );
    }
    doc
}

fn spdx_package(i: usize, kind: Kind) -> String {
    let refs = |loc: &str| {
        format!(
            r#","externalRefs":[{{"referenceCategory":"PACKAGE-MANAGER","referenceType":"purl","referenceLocator":"{loc}"}}]"#
        )
    };
    let head = format!(r#"{{"SPDXID":"SPDXRef-p{i}""#);
    match kind {
        Kind::Bare => format!(r#"{head},"name":"c{i}","versionInfo":"1.{i}"}}"#),
        Kind::BadPurl => format!(
            r#"{head},"name":"c{i}","versionInfo":"1.{i}"{}}}"#,
            refs(&format!("pkg:npm/c{i}@%zz"))
        ),
        Kind::PurlOnly => format!(r#"{head}{}}}"#, refs(&format!("pkg:npm/c{i}@1.{i}"))),
        Kind::NameAndPurl => format!(
            r#"{head},"name":"c{i}"{}}}"#,
            refs(&format!("pkg:npm/c{i}@1.{i}"))
        ),
    }
}

fn expected(kinds: &[(Kind, usize)]) -> (BTreeSet<(String, String, String)>, usize) {
    let mut pkgs = BTreeSet::new();
    let mut warnings = 0;
    for (i, (k, nest)) in kinds.iter().enumerate() {
        for d in 0..*nest {
            pkgs.insert(t("npm", &format!("w{i}x{d}"), "0"));
        }
        match k {
            Kind::Bare => warnings += 1,
            Kind::BadPurl => {
                warnings += 1;
                pkgs.insert(t("generic", &format!("c{i}"), &format!("1.{i}")));
            }
            Kind::PurlOnly | Kind::NameAndPurl => {
                pkgs.insert(t("npm", &format!("c{i}"), &format!("1.{i}")));
            }
        }
    }
    (pkgs, warnings)
}

fn deep_cdx(levels: usize) -> String {
    let mut doc = String::new();
    for _ in 0..levels {
        doc.push_str(r#"{"name":"n","version":"1","purl":"pkg:npm/n@1","components":["#);
    }
    doc.push_str(&"]}".repeat(levels));
    format!(r#"{{"bomFormat":"CycloneDX","specVersion":"1.6","components":[{doc}]}}"#)
}

proptest! {
    #![proptest_config(ProptestConfig::with_cases(128))]

    // Feature: bellu-scan, Property 59: SBOM import component rules
    /// **Validates: Requirements 12.10, 12.11**
    #[test]
    fn prop59_component_rules_cyclonedx_and_spdx(kinds in kinds()) {
        let (want, warnings) = expected(&kinds);
        let comps: Vec<String> = kinds
            .iter()
            .enumerate()
            .map(|(i, (k, nest))| cdx_component(i, *k, *nest))
            .collect();
        let cdx = format!(
            r#"{{"bomFormat":"CycloneDX","specVersion":"1.6","components":[{}]}}"#,
            comps.join(",")
        );
        let got = import(&cdx);
        prop_assert_eq!(names(&got).into_iter().collect::<BTreeSet<_>>(), want);
        prop_assert_eq!(got.warnings.len(), warnings);
        prop_assert!(got.packages.iter().all(|p| p.source_file == src()));

        // SPDX has no nesting: the same top-level components as packages.
        let top: Vec<(Kind, usize)> = kinds.iter().map(|(k, _)| (*k, 0)).collect();
        let (want, warnings) = expected(&top);
        let pkgs: Vec<String> =
            kinds.iter().enumerate().map(|(i, (k, _))| spdx_package(i, *k)).collect();
        let spdx = format!(
            r#"{{"spdxVersion":"SPDX-2.3","SPDXID":"SPDXRef-DOCUMENT","name":"d","packages":[{}]}}"#,
            pkgs.join(",")
        );
        let got = import(&spdx);
        prop_assert_eq!(names(&got).into_iter().collect::<BTreeSet<_>>(), want);
        prop_assert_eq!(got.warnings.len(), warnings);
    }

    // Feature: bellu-scan, Property 59: SBOM import component rules
    /// **Validates: Requirements 12.11, 12.12**
    #[test]
    fn prop59_nesting_limit_and_errors_name_the_path(levels in 1usize..45, junk in "[a-z]{1,8}") {
        let dir = tmp_dir("p59");
        let file = dir.join(format!("{junk}.json"));
        std::fs::write(&file, deep_cdx(levels)).unwrap();
        let r = import_file(&file, &src());
        if levels > bellu_scan_sbom::MAX_DEPTH {
            let e = r.unwrap_err().to_string();
            prop_assert!(e.contains(&file.display().to_string()), "{e}");
            prop_assert!(e.contains("nested deeper"), "{e}");
        } else {
            // All levels are the same package, so the document holds one.
            prop_assert_eq!(r.unwrap().packages.len(), 1);
        }
        // A document that is not an SBOM fails and names the path too.
        std::fs::write(&file, format!("{{\"{junk}\": 1}}")).unwrap();
        let e = import_file(&file, &src()).unwrap_err().to_string();
        prop_assert!(e.contains(&file.display().to_string()), "{e}");
        let _ = std::fs::remove_dir_all(&dir);
    }
}
