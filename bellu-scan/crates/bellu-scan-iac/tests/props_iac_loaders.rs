//! Property tests for the CloudFormation and Terraform plan loaders
//! (Property 74) and the GitHub Actions pin check (Property 75).
use std::collections::{BTreeMap, BTreeSet};
use std::fs;
use std::path::{Path, PathBuf};
use std::sync::Arc;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::time::Duration;

use bellu_scan_config::Settings;
use bellu_scan_core::{ArtifactStore, Budget, BufferSink, Engine, NetPolicy, ScanContext};
use bellu_scan_finding::RelPath;
use bellu_scan_iac::{IacDoc, IacEngine, IacFormat, SpanIndex, ci, load_file, load_terraform};
use bellu_scan_rules::{LoadOptions, RulePack};
use bellu_scan_walker::{FileInput, FileMeta};
use proptest::prelude::*;
use serde_json::{Map, Value, json};

fn tmp(name: &str) -> PathBuf {
    static N: AtomicUsize = AtomicUsize::new(0);
    let d = std::env::temp_dir().join(format!(
        "bellu-iac-props-{name}-{}-{}",
        std::process::id(),
        N.fetch_add(1, Ordering::Relaxed)
    ));
    let _ = fs::remove_dir_all(&d);
    fs::create_dir_all(&d).unwrap();
    d
}

fn lines_of(text: &str) -> usize {
    text.lines().count().max(1)
}

/// Every span lies inside the source text (1-based, inclusive).
fn spans_within(spans: &SpanIndex, source: &str) -> Result<(), TestCaseError> {
    let n = lines_of(source);
    for (path, s) in spans.iter() {
        prop_assert!(
            s.start >= 1 && s.start <= s.end && s.end <= n,
            "{path}: {}-{} outside 1-{n}",
            s.start,
            s.end
        );
    }
    Ok(())
}

// ------------------------------------------------------------ Property 74

/// A property value of a CloudFormation resource.
fn cfn_value() -> impl Strategy<Value = Value> {
    let leaf = prop_oneof![
        3 => "[a-z0-9-]{1,8}".prop_map(Value::from),
        2 => (0i64..1000).prop_map(Value::from),
        2 => any::<bool>().prop_map(Value::from),
        1 => Just(json!({"Ref": "P0"})),
        1 => Just(json!({"Ref": "AWS::Region"})),
        1 => Just(json!({"Fn::Join": ["-", ["a", {"Ref": "P0"}]]})),
        1 => Just(json!({"Fn::Sub": "x-${P0}"})),
    ];
    leaf.prop_recursive(2, 8, 3, |inner| {
        prop_oneof![
            prop::collection::vec(inner.clone(), 0..3).prop_map(Value::Array),
            prop::collection::btree_map("[A-Z][a-z]{1,6}", inner, 0..3)
                .prop_map(|m| Value::Object(m.into_iter().collect())),
        ]
    })
}

fn template() -> impl Strategy<Value = Value> {
    let resource = (
        prop::sample::select(vec![
            "AWS::S3::Bucket",
            "AWS::EC2::Volume",
            "AWS::SQS::Queue",
        ]),
        prop::collection::btree_map("[A-Z][a-z]{2,8}", cfn_value(), 0..4),
    );
    (
        "[a-z]{1,6}",
        prop::collection::vec(resource, 1..4),
        any::<bool>(),
    )
        .prop_map(|(default, resources, version)| {
            let mut t = Map::new();
            if version {
                t.insert("AWSTemplateFormatVersion".into(), json!("2010-09-09"));
            }
            t.insert(
                "Parameters".into(),
                json!({"P0": {"Type": "String", "Default": default}}),
            );
            let mut rs = Map::new();
            for (i, (ty, props)) in resources.into_iter().enumerate() {
                let props: Map<String, Value> = props.into_iter().collect();
                rs.insert(
                    format!("Res{i}"),
                    json!({"Type": ty, "Properties": Value::Object(props)}),
                );
            }
            t.insert("Resources".into(), Value::Object(rs));
            Value::Object(t)
        })
}

fn yaml_scalar(v: &Value) -> String {
    serde_json::to_string(v).unwrap()
}

/// Block-style YAML for mappings (`!Ref` short form for `Ref`); sequences
/// and their items are flow style, which is JSON and so valid YAML.
fn emit_yaml(m: &Map<String, Value>, indent: usize, out: &mut String) {
    let pad = " ".repeat(indent);
    for (k, v) in m {
        let key = yaml_scalar(&Value::from(k.as_str()));
        match v {
            Value::Object(o) if o.len() == 1 && o.get("Ref").is_some_and(Value::is_string) => {
                let r = o["Ref"].as_str().unwrap();
                out.push_str(&format!("{pad}{key}: !Ref {}\n", yaml_scalar(&r.into())));
            }
            Value::Object(o) if !o.is_empty() => {
                out.push_str(&format!("{pad}{key}:\n"));
                emit_yaml(o, indent + 2, out);
            }
            Value::Array(a) if !a.is_empty() => {
                out.push_str(&format!("{pad}{key}:\n"));
                for item in a {
                    out.push_str(&format!("{pad}  - {}\n", yaml_scalar(item)));
                }
            }
            other => out.push_str(&format!("{pad}{key}: {}\n", yaml_scalar(other))),
        }
    }
}

fn single_doc(text: &str, name: &str) -> Result<IacDoc, TestCaseError> {
    let out = load_file(name, text);
    prop_assert!(out.warnings.is_empty(), "{name}: {:?}", out.warnings);
    prop_assert_eq!(out.docs.len(), 1, "{}", name);
    Ok(out.docs.into_iter().next().unwrap())
}

fn has_intrinsic(v: &Value) -> bool {
    match v {
        Value::Object(m) => {
            m.keys().any(|k| k == "Ref" || k.starts_with("Fn::")) || m.values().any(has_intrinsic)
        }
        Value::Array(a) => a.iter().any(has_intrinsic),
        _ => false,
    }
}

/// The resource view the rules read: `(type, name, address, attributes)`.
fn view(doc: &Value) -> Vec<(String, String, String, Value)> {
    let mut out: Vec<_> = doc["resources"]
        .as_array()
        .unwrap()
        .iter()
        .map(|r| {
            (
                r["type"].as_str().unwrap().to_owned(),
                r["name"].as_str().unwrap().to_owned(),
                r["address"].as_str().unwrap().to_owned(),
                r["attributes"].clone(),
            )
        })
        .collect();
    out.sort_by(|a, b| a.2.cmp(&b.2));
    out
}

/// Terraform attributes that a plan and HCL both express.
fn tf_attrs() -> impl Strategy<Value = BTreeMap<&'static str, Value>> {
    let keys = [
        "bucket",
        "acl",
        "size",
        "enabled",
        "cidrs",
        "tags",
        "versioning",
    ];
    let slots: Vec<BoxedStrategy<(&'static str, Option<Value>)>> = keys
        .iter()
        .map(|k| {
            let value: BoxedStrategy<Value> = match *k {
                "size" => (0i64..1000).prop_map(Value::from).boxed(),
                "enabled" => any::<bool>().prop_map(Value::from).boxed(),
                "cidrs" => prop::collection::vec("[a-z0-9./-]{1,8}", 0..3)
                    .prop_map(|v| json!(v))
                    .boxed(),
                "tags" => prop::collection::btree_map("[a-z]{1,5}", "[a-z0-9]{1,5}", 1..3)
                    .prop_map(|m| json!(m))
                    .boxed(),
                "versioning" => any::<bool>().prop_map(|b| json!([{"enabled": b}])).boxed(),
                _ => "[a-z0-9-]{1,8}".prop_map(Value::from).boxed(),
            };
            let key: &'static str = k;
            prop::option::of(value).prop_map(move |v| (key, v)).boxed()
        })
        .collect();
    slots.prop_map(|v| {
        v.into_iter()
            .filter_map(|(k, v)| v.map(|v| (k, v)))
            .collect()
    })
}

fn hcl_value(v: &Value) -> String {
    match v {
        Value::Object(m) => {
            let items: Vec<String> = m
                .iter()
                .map(|(k, v)| format!("{k} = {}", hcl_value(v)))
                .collect();
            format!("{{ {} }}", items.join(", "))
        }
        other => serde_json::to_string(other).unwrap(),
    }
}

fn hcl_resource(ty: &str, name: &str, attrs: &BTreeMap<&str, Value>) -> String {
    let mut s = format!("resource \"{ty}\" \"{name}\" {{\n");
    for (k, v) in attrs {
        if *k == "versioning" {
            let enabled = &v[0]["enabled"];
            s.push_str(&format!("  versioning {{\n    enabled = {enabled}\n  }}\n"));
        } else {
            s.push_str(&format!("  {k} = {}\n", hcl_value(v)));
        }
    }
    s.push_str("}\n");
    s
}

proptest! {
    #![proptest_config(ProptestConfig::with_cases(100))]

    // Feature: bellu-scan, Property 74: CloudFormation and tfplan loader equivalence
    /// **Validates: Requirements 23.3, 23.15, 24.1**
    #[test]
    fn prop74_cloudformation_json_and_yaml_load_to_the_same_document(t in template()) {
        let json_text = serde_json::to_string_pretty(&t).unwrap();
        let mut yaml_text = String::new();
        emit_yaml(t.as_object().unwrap(), 0, &mut yaml_text);

        let from_json = single_doc(&json_text, "stack.template.json")?;
        let from_yaml = single_doc(&yaml_text, "stack.template.yaml")?;
        prop_assert_eq!(from_json.format, IacFormat::CloudFormation);
        prop_assert_eq!(from_yaml.format, IacFormat::CloudFormation);
        prop_assert_eq!(&from_json.value, &from_yaml.value, "yaml:\n{}", yaml_text);

        // Compact JSON is the same document too.
        let compact = single_doc(&serde_json::to_string(&t).unwrap(), "stack.template.json")?;
        prop_assert_eq!(&compact.value, &from_json.value);

        // One resource per template resource; plain properties load unchanged.
        let loaded = from_json.value["resources"].as_array().unwrap();
        let declared = t["Resources"].as_object().unwrap();
        prop_assert_eq!(loaded.len(), declared.len());
        for r in loaded {
            let src = &declared[r["name"].as_str().unwrap()];
            prop_assert_eq!(&r["type"], &src["Type"]);
            if !has_intrinsic(&src["Properties"]) {
                prop_assert_eq!(&r["attributes"], &src["Properties"]);
            }
        }

        // Spans stay within the source of their form.
        spans_within(&from_json.spans, &json_text)?;
        spans_within(&from_yaml.spans, &yaml_text)?;
    }

    // Feature: bellu-scan, Property 74: CloudFormation and tfplan loader equivalence
    /// **Validates: Requirements 23.3, 23.15, 24.1**
    #[test]
    fn prop74_tfplan_resources_equal_the_hcl_resources(
        resources in prop::collection::vec(
            (prop::sample::select(vec!["aws_s3_bucket", "aws_ebs_volume", "aws_sqs_queue"]), tf_attrs()),
            1..4,
        ),
    ) {
        let named: Vec<(String, &str, &BTreeMap<&str, Value>)> = resources
            .iter()
            .enumerate()
            .map(|(i, (ty, attrs))| (format!("r{i}"), *ty, attrs))
            .collect();
        let entry = |name: &str, ty: &str, attrs: &BTreeMap<&str, Value>| {
            (
                format!("{ty}.{name}"),
                ty.to_owned(),
                name.to_owned(),
                json!(attrs),
            )
        };

        // planned_values only.
        let planned = json!({
            "format_version": "1.2",
            "terraform_version": "1.9.0",
            "planned_values": {"root_module": {"resources": named.iter().map(|(n, ty, a)| {
                let (address, ty, name, values) = entry(n, ty, a);
                json!({"address": address, "mode": "managed", "type": ty, "name": name, "values": values})
            }).collect::<Vec<_>>()}},
        });
        // resource_changes only.
        let changes = json!({
            "format_version": "1.2",
            "terraform_version": "1.9.0",
            "resource_changes": named.iter().map(|(n, ty, a)| {
                let (address, ty, name, values) = entry(n, ty, a);
                json!({"address": address, "mode": "managed", "type": ty, "name": name,
                       "change": {"actions": ["create"], "before": null, "after": values, "after_unknown": {}}})
            }).collect::<Vec<_>>(),
        });
        let planned_text = serde_json::to_string_pretty(&planned).unwrap();
        let changes_text = serde_json::to_string_pretty(&changes).unwrap();
        let a = single_doc(&planned_text, "p.tfplan.json")?;
        let b = single_doc(&changes_text, "q.tfplan.json")?;
        prop_assert_eq!(a.format, IacFormat::Terraform);
        prop_assert_eq!(b.format, IacFormat::Terraform);
        prop_assert_eq!(view(&a.value), view(&b.value));
        spans_within(&a.spans, &planned_text)?;
        spans_within(&b.spans, &changes_text)?;

        // The same resources written as HCL.
        let dir = tmp("hcl");
        let hcl: String = named.iter().map(|(n, ty, a)| hcl_resource(ty, n, a)).collect();
        fs::write(dir.join("main.tf"), &hcl).unwrap();
        let out = load_terraform(&dir, std::slice::from_ref(&dir));
        let _ = fs::remove_dir_all(&dir);
        prop_assert!(out.warnings.is_empty(), "{:?}\n{}", out.warnings, hcl);
        prop_assert_eq!(out.docs.len(), 1);
        prop_assert_eq!(view(&out.docs[0].value), view(&a.value), "hcl:\n{}", hcl);
        spans_within(&out.docs[0].spans, &hcl)?;
    }
}

// ------------------------------------------------------------ Property 75

const SHA: &str = "b4ffde65f46336ab88eb53be808477a3936bae11";

#[derive(Clone, Debug)]
struct Uses {
    text: String,
    /// `./path` or `docker://`: outside the pin rule.
    exempt: bool,
    /// A job-level reusable workflow instead of a step.
    workflow: bool,
}

fn uses_ref() -> impl Strategy<Value = Uses> {
    let hex = |n: usize| {
        prop::collection::vec(
            prop::sample::select("0123456789abcdefABCDEF".chars().collect::<Vec<_>>()),
            n,
        )
        .prop_map(|v| v.into_iter().collect::<String>())
    };
    let name = prop::sample::select(vec!["actions/checkout", "o/r/sub/dir", "o/r"]);
    let reference = prop_oneof![
        3 => hex(40),
        2 => (0usize..60).prop_filter("not 40", |n| *n != 40).prop_flat_map(hex),
        2 => prop::sample::select(vec![
            "v4".to_owned(), "v1.2.3".to_owned(), "main".to_owned(), "latest".to_owned(),
            "release/1.x".to_owned(), "g".repeat(40), format!("{SHA}0"), format!("v1@{SHA}"),
            format!("{SHA}@v1"), String::new(),
        ]),
    ];
    prop_oneof![
        8 => (name, prop::option::of(reference), any::<bool>()).prop_map(|(n, r, wf)| {
            let text = match r {
                Some(r) => format!("{n}@{r}"),
                None => n.to_owned(),
            };
            Uses { text, exempt: false, workflow: wf }
        }),
        1 => prop::sample::select(vec!["./.github/actions/x", "./x", ".\\x"]).prop_map(|t| Uses {
            text: t.to_owned(), exempt: true, workflow: false,
        }),
        1 => prop::sample::select(vec!["docker://alpine:3", "docker://alpine@sha256:abc"]).prop_map(|t| Uses {
            text: t.to_owned(), exempt: true, workflow: false,
        }),
    ]
}

/// What the requirement says: the text after the last `@` is exactly 40
/// hexadecimal characters.
fn model_pinned(uses: &str) -> bool {
    match uses.rfind('@') {
        Some(at) => {
            let r = &uses[at + 1..];
            r.len() == 40 && r.chars().all(|c| c.is_ascii_hexdigit())
        }
        None => false,
    }
}

fn pin_context() -> ScanContext {
    let src =
        Path::new(env!("CARGO_MANIFEST_DIR")).join("../../rules/iac/ci/gha-action-not-pinned.rego");
    let dir = tmp("pin-rule");
    fs::write(dir.join("pin.rego"), fs::read_to_string(src).unwrap()).unwrap();
    let pack = RulePack::load(&LoadOptions {
        skip_builtin: true,
        user_dir: Some(dir),
        ..LoadOptions::default()
    })
    .unwrap_or_else(|e| panic!("{e}"));
    let selected: BTreeSet<String> = pack.rules().iter().map(|r| r.meta.id.clone()).collect();
    ScanContext {
        walk: Default::default(),
        progress: None,
        settings: Arc::new(Settings::defaults(None)),
        rules: Arc::new(pack),
        selected_rules: Arc::new(selected),
        cache: None,
        artifacts: Arc::new(ArtifactStore::default()),
        net: NetPolicy {
            offline: true,
            proxy_unix: None,
        },
        target_root: std::env::temp_dir(),
    }
}

proptest! {
    #![proptest_config(ProptestConfig::with_cases(40))]

    // Feature: bellu-scan, Property 75: CI pin check
    /// **Validates: Requirements 24.5, 24.6**
    #[test]
    fn prop75_github_uses_is_accepted_iff_pinned_to_a_full_sha(
        entries in prop::collection::vec(uses_ref(), 1..8),
    ) {
        let mut text = String::from("on: push\npermissions:\n  contents: read\njobs:\n");
        let mut line = 4;
        let mut at_line = Vec::new();
        for (i, e) in entries.iter().enumerate() {
            let quoted = serde_json::to_string(&e.text).unwrap();
            if e.workflow {
                text.push_str(&format!("  j{i}:\n    uses: {quoted}\n"));
                at_line.push(line + 2);
                line += 2;
            } else {
                text.push_str(&format!(
                    "  j{i}:\n    runs-on: ubuntu-latest\n    steps:\n      - uses: {quoted}\n"
                ));
                at_line.push(line + 4);
                line += 4;
            }
        }

        // The predicate.
        for e in &entries {
            if !e.exempt {
                prop_assert_eq!(ci::is_full_sha_ref(&e.text), model_pinned(&e.text), "{}", &e.text);
            }
        }

        // The loader lists every non-local reference with its text.
        let doc = single_doc(&text, ".github/workflows/ci.yml")?;
        prop_assert_eq!(doc.format, IacFormat::GithubActions);
        let listed: Vec<(String, String)> = doc.value["ci_images"]
            .as_array()
            .unwrap()
            .iter()
            .map(|i| (i["kind"].as_str().unwrap().to_owned(), i["ref"].as_str().unwrap().to_owned()))
            .collect();
        let mut want: Vec<(String, String)> = entries
            .iter()
            .filter(|e| !e.text.starts_with("./") && !e.text.starts_with(".\\"))
            .map(|e| match e.text.strip_prefix("docker://") {
                Some(img) => ("docker".to_owned(), img.to_owned()),
                None => (if e.workflow { "workflow" } else { "action" }.to_owned(), e.text.clone()),
            })
            .collect();
        let mut listed_sorted = listed;
        listed_sorted.sort();
        want.sort();
        prop_assert_eq!(listed_sorted, want);

        // The rule flags exactly the unpinned actions and workflows, on the
        // line of their `uses:`.
        let ctx = pin_context();
        let engine = IacEngine::new();
        engine.prepare(&ctx).unwrap();
        let file = FileInput {
            meta: FileMeta {
                path: RelPath::parse(".github/workflows/ci.yml").unwrap(),
                size: text.len() as u64,
                binary: false,
                minified: false,
                vendored: false,
                generated: false,
            },
            abs_path: PathBuf::from(".github/workflows/ci.yml"),
            content: Arc::from(text.as_bytes()),
        };
        let mut sink = BufferSink::default();
        engine
            .scan_file(&ctx, &file, &Budget::new(Duration::from_secs(60)), &mut sink)
            .unwrap();
        let mut flagged: Vec<u32> = sink
            .findings
            .iter()
            .filter(|f| f.finding.rule_id() == "iac.ci.gha-action-not-pinned")
            .map(|f| f.finding.start_line())
            .collect();
        flagged.sort_unstable();
        let mut expected: Vec<u32> = entries
            .iter()
            .zip(&at_line)
            .filter(|(e, _)| !e.exempt && !model_pinned(&e.text))
            .map(|(_, l)| u32::try_from(*l).unwrap())
            .collect();
        expected.sort_unstable();
        prop_assert_eq!(flagged, expected, "{}", text);
    }
}
