//! Writer examples for Requirement 4.1–4.10 and 1.7. Documents are checked
//! against the published schemas: the bellu-scan output schema, SARIF 2.1.0
//! and CycloneDX 1.6 (stored in `testdata/schemas/`).
use std::path::{Path, PathBuf};

use bellu_scan_finding::{
    Dependency, Details, Engine, Finding, FingerprintSource, LineRange, MisconfigurationDetails,
    NewFinding, Package, RelPath, Relationship, Report, SecretDetails, Severity, Tool, Warning,
    output_schema,
};
use bellu_scan_output::{
    Format, OutputError, RenderOptions, color_enabled, cyclonedx, render, sarif, table, write_file,
};
use serde_json::{Value, json};

const SECRET: &str = "AKIAZZQQ7777XXXXYYYY";

fn schemas_dir() -> PathBuf {
    PathBuf::from(env!("CARGO_MANIFEST_DIR")).join("../../testdata/schemas")
}

fn load(name: &str) -> Value {
    let path = schemas_dir().join(name);
    let text = std::fs::read_to_string(&path).unwrap_or_else(|e| panic!("{}: {e}", path.display()));
    serde_json::from_str(&text).unwrap()
}

fn assert_valid(validator: &jsonschema::Validator, doc: &Value) {
    let errors: Vec<String> = validator
        .iter_errors(doc)
        .map(|e| format!("{} at {}", e, e.instance_path))
        .collect();
    assert!(errors.is_empty(), "{errors:#?}\n{doc:#}");
}

fn sarif_validator() -> jsonschema::Validator {
    jsonschema::validator_for(&load("sarif-schema-2.1.0.json")).unwrap()
}

fn cyclonedx_validator() -> jsonschema::Validator {
    let base = "http://cyclonedx.org/schema/";
    let mut opts = jsonschema::options();
    for name in ["spdx.schema.json", "jsf-0.82.schema.json"] {
        opts = opts.with_resource(
            format!("{base}{name}"),
            jsonschema::Resource::from_contents(load(name)).unwrap(),
        );
    }
    opts.build(&load("bom-1.6.schema.json")).unwrap()
}

fn misconfig(rule: &str, file: &str, line: u32, severity: Severity) -> Finding {
    Finding::new(NewFinding {
        rule_id: rule.into(),
        title: format!("Title of {rule}"),
        description: format!("Description of {rule}"),
        severity,
        file: RelPath::parse(file).unwrap(),
        lines: LineRange::new(line, line + 1).unwrap(),
        evidence: format!("resource at line {line}"),
        fingerprint: FingerprintSource::Snippet(rule),
        tags: vec!["CWE-284".into()],
        engines: vec![Engine::Iac],
        resolution: Some("Restrict access".into()),
        details: Details::Misconfiguration(MisconfigurationDetails {
            resource: Some("aws_s3_bucket.b".into()),
            resolution: "Restrict access".into(),
        }),
    })
    .unwrap()
}

fn secret_finding() -> Finding {
    Finding::new(NewFinding {
        rule_id: "aws-access-key".into(),
        title: "AWS access key".into(),
        description: "An AWS access key id".into(),
        severity: Severity::Critical,
        file: RelPath::parse("conf/my app.env").unwrap(),
        lines: LineRange::new(3, 3).unwrap(),
        evidence: format!("AWS_KEY={SECRET}"),
        fingerprint: FingerprintSource::Secret(SECRET),
        tags: vec![],
        engines: vec![Engine::Secrets],
        resolution: None,
        details: Details::Secret(SecretDetails {
            redacted: String::new(),
            verification: None,
            ..Default::default()
        }),
    })
    .unwrap()
}

fn package(name: &str, version: &str, rel: Relationship, src: &str, lic: &[&str]) -> Package {
    Package {
        name: name.into(),
        version: version.into(),
        ecosystem: "npm".into(),
        purl: format!("pkg:npm/{name}@{version}"),
        cpe: None,
        relationship: rel,
        source_file: RelPath::parse(src).unwrap(),
        licenses: lic.iter().map(|s| s.to_string()).collect(),
        tags: vec![],
    }
}

fn empty_report() -> Report {
    Report::new(Tool::new("0.1.0", "2025.1.0"), ".")
}

fn full_report() -> Report {
    let mut r = empty_report();
    r.findings = vec![
        secret_finding(),
        misconfig("iac-s3-public", "main.tf", 10, Severity::High),
        misconfig("iac-sg-open", "net/sg.tf", 4, Severity::Medium),
        misconfig("iac-s3-public", "other.tf", 2, Severity::Low),
        misconfig("iac-tag", "z.tf", 1, Severity::Info),
    ];
    r.warnings
        .push(Warning::new("regex_timeout", "rule x timed out"));
    r.packages = vec![
        package(
            "a",
            "1.0.0",
            Relationship::Direct,
            "package-lock.json",
            &["MIT"],
        ),
        package(
            "b",
            "2.0.0",
            Relationship::Transitive,
            "package-lock.json",
            &["Apache-2.0 OR MIT"],
        ),
        package(
            "b",
            "2.0.0",
            Relationship::Transitive,
            "web/package-lock.json",
            &[],
        ),
        package(
            "c",
            "3.0.0",
            Relationship::Transitive,
            "package-lock.json",
            &["Some Custom License"],
        ),
    ];
    r.dependencies = vec![
        Dependency {
            from: "pkg:npm/a@1.0.0".into(),
            to: "pkg:npm/b@2.0.0".into(),
        },
        Dependency {
            from: "pkg:npm/b@2.0.0".into(),
            to: "pkg:npm/c@3.0.0".into(),
        },
        Dependency {
            from: "pkg:npm/a@1.0.0".into(),
            to: "pkg:npm/missing@1".into(),
        },
    ];
    r
}

fn render_plain(format: Format, r: &Report) -> String {
    render(format, r, &RenderOptions::default()).unwrap()
}

#[test]
fn format_names_round_trip() {
    for f in Format::ALL {
        assert_eq!(f.as_str().parse::<Format>().unwrap(), f);
    }
    let err = "xml".parse::<Format>().unwrap_err();
    assert!(err.to_string().contains("`xml`"));
}

#[test]
fn json_validates_and_round_trips() {
    let validator = jsonschema::validator_for(&output_schema()).unwrap();
    for r in [empty_report(), full_report()] {
        let text = render_plain(Format::Json, &r);
        assert!(text.ends_with("}\n"));
        let v: Value = serde_json::from_str(&text).unwrap();
        assert_valid(&validator, &v);
        assert_eq!(serde_json::from_value::<Report>(v).unwrap(), r);
    }
}

#[test]
fn sarif_validates_against_2_1_0() {
    let validator = sarif_validator();
    for r in [empty_report(), full_report()] {
        let v: Value = serde_json::from_str(&render_plain(Format::Sarif, &r)).unwrap();
        assert_valid(&validator, &v);
        assert_eq!(v["version"], "2.1.0");
        assert_eq!(v["runs"].as_array().unwrap().len(), 1);
    }
    // The validator is not vacuous.
    let mut bad = sarif::document(&full_report());
    bad["runs"][0]["results"][0]["level"] = json!("fatal");
    assert!(!validator.is_valid(&bad));
}

#[test]
fn sarif_levels_rules_and_fingerprints() {
    let r = full_report();
    let v = sarif::document(&r);
    let run = &v["runs"][0];
    let levels: Vec<&str> = run["results"]
        .as_array()
        .unwrap()
        .iter()
        .map(|x| x["level"].as_str().unwrap())
        .collect();
    assert_eq!(levels, ["error", "error", "warning", "note", "note"]);
    for (s, l) in [
        (Severity::Critical, "error"),
        (Severity::High, "error"),
        (Severity::Medium, "warning"),
        (Severity::Low, "note"),
        (Severity::Info, "note"),
    ] {
        assert_eq!(sarif::level(s), l);
    }
    // Rules are distinct; repeated rule ids share one ruleIndex.
    let rules: Vec<&str> = run["tool"]["driver"]["rules"]
        .as_array()
        .unwrap()
        .iter()
        .map(|x| x["id"].as_str().unwrap())
        .collect();
    assert_eq!(
        rules,
        ["aws-access-key", "iac-s3-public", "iac-sg-open", "iac-tag"]
    );
    assert_eq!(run["results"][1]["ruleIndex"], 1);
    assert_eq!(run["results"][3]["ruleIndex"], 1);
    let res = &run["results"][0];
    assert_eq!(
        res["partialFingerprints"][sarif::FINGERPRINT_KEY],
        r.findings[0].stable_id()
    );
    let loc = &res["locations"][0]["physicalLocation"];
    assert_eq!(loc["artifactLocation"]["uri"], "conf/my%20app.env");
    assert_eq!(loc["region"]["startLine"], 3);
    assert_eq!(
        run["invocations"][0]["toolExecutionNotifications"][0]["descriptor"]["id"],
        "regex_timeout"
    );
}

#[test]
fn table_columns_in_report_order() {
    let r = full_report();
    let text = render_plain(Format::Table, &r);
    let lines: Vec<&str> = text.lines().collect();
    assert_eq!(lines.len(), 1 + r.findings.len());
    let header: Vec<&str> = lines[0].split_whitespace().collect();
    assert_eq!(header, ["Severity", "Rule", "File", "Line", "Title"]);
    for (line, f) in lines[1..].iter().zip(&r.findings) {
        assert!(line.starts_with(f.severity().as_str()), "{line}");
        let cols: Vec<&str> = line
            .split("  ")
            .filter(|c| !c.is_empty())
            .map(str::trim)
            .collect();
        assert_eq!(
            cols,
            [
                f.severity().as_str(),
                f.rule_id(),
                f.file().as_str(),
                &f.start_line().to_string(),
                f.title()
            ]
        );
    }
    // Columns line up: every row has the File column at the same offset.
    let at = lines[0].find("File").unwrap();
    assert!(
        lines[1..]
            .iter()
            .all(|l| l[at..].starts_with(|c: char| c != ' ') && l.as_bytes()[at - 1] == b' ')
    );
    assert!(!text.contains('\x1b'));
}

#[test]
fn table_no_findings() {
    assert_eq!(
        render_plain(Format::Table, &empty_report()),
        "No findings\n"
    );
    assert_eq!(table::render(&empty_report(), true), "No findings\n");
}

#[test]
fn table_color_only_when_enabled() {
    let r = full_report();
    let colored = table::render(&r, true);
    assert!(colored.contains("\x1b[1;31mcritical\x1b[0m"));
    // Stripping the codes gives the plain table.
    let stripped = colored
        .replace("\x1b[0m", "")
        .replace("\x1b[1;31m", "")
        .replace("\x1b[31m", "")
        .replace("\x1b[33m", "")
        .replace("\x1b[36m", "")
        .replace("\x1b[2m", "");
    assert_eq!(stripped, table::render(&r, false));

    use std::ffi::OsStr;
    assert!(color_enabled(true, None));
    assert!(color_enabled(true, Some(OsStr::new(""))));
    assert!(!color_enabled(true, Some(OsStr::new("1"))));
    assert!(!color_enabled(false, None));
}

#[test]
fn cyclonedx_validates_against_1_6() {
    let validator = cyclonedx_validator();
    for r in [empty_report(), full_report()] {
        let v: Value = serde_json::from_str(&render_plain(Format::Cyclonedx, &r)).unwrap();
        assert_valid(&validator, &v);
        assert_eq!(v["specVersion"], "1.6");
        assert_eq!(v["bomFormat"], "CycloneDX");
    }
    let mut bad = cyclonedx::document(&full_report());
    bad["components"][0]["type"] = json!("gadget");
    assert!(!validator.is_valid(&bad));
}

#[test]
fn cyclonedx_empty_when_no_packages() {
    let v = cyclonedx::document(&empty_report());
    assert_eq!(v["components"], json!([]));
    assert_eq!(
        v["dependencies"],
        json!([{ "ref": cyclonedx::ROOT_REF, "dependsOn": [] }])
    );
}

#[test]
fn cyclonedx_components_unique_and_edges() {
    let v = cyclonedx::document(&full_report());
    let comps = v["components"].as_array().unwrap();
    let refs: Vec<&str> = comps
        .iter()
        .map(|c| c["bom-ref"].as_str().unwrap())
        .collect();
    assert_eq!(
        refs,
        ["pkg:npm/a@1.0.0", "pkg:npm/b@2.0.0", "pkg:npm/c@3.0.0"]
    );
    assert_eq!(
        comps[0]["licenses"],
        json!([{ "license": { "id": "MIT" } }])
    );
    assert_eq!(
        comps[1]["licenses"],
        json!([{ "expression": "Apache-2.0 OR MIT" }])
    );
    assert_eq!(
        comps[2]["licenses"],
        json!([{ "license": { "name": "Some Custom License" } }])
    );
    // b was found in two lockfiles: one component, both sources listed.
    let sources: Vec<&str> = comps[1]["properties"]
        .as_array()
        .unwrap()
        .iter()
        .filter(|p| p["name"] == "bellu-scan:source_file")
        .map(|p| p["value"].as_str().unwrap())
        .collect();
    assert_eq!(sources, ["package-lock.json", "web/package-lock.json"]);
    assert_eq!(
        v["dependencies"],
        json!([
            { "ref": cyclonedx::ROOT_REF, "dependsOn": ["pkg:npm/a@1.0.0"] },
            { "ref": "pkg:npm/a@1.0.0", "dependsOn": ["pkg:npm/b@2.0.0"] },
            { "ref": "pkg:npm/b@2.0.0", "dependsOn": ["pkg:npm/c@3.0.0"] },
            { "ref": "pkg:npm/c@3.0.0", "dependsOn": [] },
        ])
    );
}

#[test]
fn outputs_are_deterministic() {
    let r = full_report();
    for f in Format::ALL {
        assert_eq!(render_plain(f, &r), render_plain(f, &r.clone()), "{f}");
    }
    let mut r2 = r.clone();
    r2.packages.reverse();
    assert_eq!(cyclonedx::document(&r), cyclonedx::document(&r2));
}

#[test]
fn no_format_prints_the_secret() {
    let r = full_report();
    for f in Format::ALL {
        for color in [false, true] {
            let text = render(f, &r, &RenderOptions { color }).unwrap();
            assert!(!text.contains(SECRET), "{f} leaks the secret");
            assert!(!text.contains(&SECRET[..9]), "{f} leaks a secret prefix");
        }
    }
}

#[test]
fn write_file_replaces_atomically_and_names_path() {
    let dir = std::env::temp_dir().join(format!("bellu-scan-output-{}", std::process::id()));
    std::fs::create_dir_all(&dir).unwrap();
    let path = dir.join("out.json");
    std::fs::write(&path, "old").unwrap();
    write_file(&path, "new\n").unwrap();
    assert_eq!(std::fs::read_to_string(&path).unwrap(), "new\n");
    assert!(!Path::new(&format!("{}.tmp", path.display())).exists());

    let bad = dir.join("no-such-dir").join("out.json");
    let err = write_file(&bad, "x").unwrap_err();
    assert!(matches!(err, OutputError::File { .. }));
    assert!(err.to_string().contains(&bad.display().to_string()));
    std::fs::remove_dir_all(&dir).unwrap();
}
