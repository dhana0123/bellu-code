//! Terraform plan JSON and CloudFormation rule application (Req 23.15, 24.1).
use std::time::Duration;

use bellu_scan_iac::{CompiledRule, IacFormat, detect, is_unknown, load_file, run_fixture};
use bellu_scan_rules::{Rule, RulePack};
use serde_json::json;

fn rule(id: &str) -> CompiledRule {
    let pack = RulePack::builtin().expect("builtin pack");
    let l = pack
        .rules()
        .iter()
        .find(|l| l.meta.id == id)
        .unwrap_or_else(|| panic!("no rule {id}"));
    let Rule::Rego(r) = &l.rule else {
        panic!("not rego")
    };
    CompiledRule::compile(r, &l.path, Duration::from_secs(5)).expect("compiles")
}

fn plan(bucket_acl: serde_json::Value, unknown_acl: bool) -> String {
    json!({
        "format_version": "1.2",
        "terraform_version": "1.9.0",
        "planned_values": {"root_module": {"resources": [
            {"address": "aws_s3_bucket.b", "mode": "managed", "type": "aws_s3_bucket", "name": "b",
             "values": {"acl": bucket_acl}}]}},
        "resource_changes": [
            {"address": "aws_s3_bucket.b", "mode": "managed", "type": "aws_s3_bucket", "name": "b",
             "change": {"actions": ["create"], "before": null,
                        "after": {"acl": bucket_acl, "bucket": "x"},
                        "after_unknown": if unknown_acl { json!({"acl": true}) } else { json!({"id": true}) }}},
            {"address": "aws_s3_bucket.old", "mode": "managed", "type": "aws_s3_bucket", "name": "old",
             "change": {"actions": ["delete"], "before": {"acl": "public-read"}, "after": null}},
            {"address": "data.aws_caller_identity.me", "mode": "data", "type": "aws_caller_identity", "name": "me",
             "change": {"actions": ["read"], "after": {}}}
        ]
    })
    .pipe_pretty()
}

trait Pretty {
    fn pipe_pretty(&self) -> String;
}
impl Pretty for serde_json::Value {
    fn pipe_pretty(&self) -> String {
        serde_json::to_string_pretty(self).expect("json")
    }
}

#[test]
fn plan_resources_use_the_terraform_shape() {
    let out = load_file("x.tfplan.json", &plan(json!("public-read"), false));
    assert!(out.warnings.is_empty(), "{:?}", out.warnings);
    assert_eq!(out.docs.len(), 1);
    let d = &out.docs[0];
    assert_eq!(d.format, IacFormat::Terraform);
    let rs = d.value["resources"].as_array().unwrap();
    assert_eq!(rs.len(), 1, "deleted and data resources are skipped");
    assert_eq!(rs[0]["address"], "aws_s3_bucket.b");
    assert_eq!(rs[0]["attributes"]["acl"], "public-read");
    assert!(d.spans.resolve("/resources/0").start > 1);
}

#[test]
fn terraform_rule_fires_on_plan_and_not_on_unknown_or_safe_values() {
    let r = rule("iac.aws.s3-public-acl");
    assert_eq!(
        run_fixture(&r, "p.fail.tfplan.json", &plan(json!("public-read"), false)),
        Ok(1)
    );
    assert_eq!(
        run_fixture(&r, "p.pass.tfplan.json", &plan(json!("private"), false)),
        Ok(0)
    );
    // The planned value is only known after apply: no finding (Req 23.5).
    assert_eq!(
        run_fixture(&r, "p.pass.tfplan.json", &plan(json!("public-read"), true)),
        Ok(0)
    );
}

#[test]
fn unknown_after_apply_becomes_the_sentinel() {
    let out = load_file("x.tfplan.json", &plan(json!(null), true));
    assert!(is_unknown(
        &out.docs[0].value["resources"][0]["attributes"]["acl"]
    ));
}

#[test]
fn plan_is_detected_by_name_and_by_content() {
    assert_eq!(detect("a/b.tfplan.json", b"{}"), vec![IacFormat::Terraform]);
    let body = plan(json!("private"), false);
    assert!(detect("plan.json", body.as_bytes()).contains(&IacFormat::Terraform));
    let out = load_file("plan.json", &body);
    assert_eq!(out.docs.len(), 1);
    assert_eq!(out.docs[0].format, IacFormat::Terraform);
}

#[test]
fn bad_plan_warns_and_continues() {
    let out = load_file("x.tfplan.json", "{ nope");
    assert!(out.docs.is_empty());
    assert_eq!(out.warnings.len(), 1);
    let out = load_file("x.tfplan.json", "{\"a\":1}");
    assert_eq!(out.warnings.len(), 1);
}

#[test]
fn plan_without_resource_changes_uses_planned_values_with_child_modules() {
    let p = json!({"format_version": "1.2", "terraform_version": "1.9.0",
        "planned_values": {"root_module": {"resources": [],
            "child_modules": [{"address": "module.m", "resources": [
                {"address": "module.m.aws_s3_bucket.b", "mode": "managed", "type": "aws_s3_bucket", "name": "b",
                 "values": {"acl": "public-read"}}]}]}}});
    let r = rule("iac.aws.s3-public-acl");
    assert_eq!(run_fixture(&r, "p.fail.tfplan.json", &p.to_string()), Ok(1));
}

#[test]
fn cloudformation_rule_reports_resource_lines_and_skips_unknown() {
    let r = rule("iac.cfn.ebs-volume-unencrypted");
    let bad = "Resources:\n  V:\n    Type: AWS::EC2::Volume\n    Properties:\n      Size: 10\n      Encrypted: false\n";
    assert_eq!(run_fixture(&r, "t.fail.yaml", bad), Ok(1));
    let json_bad =
        r#"{"Resources":{"V":{"Type":"AWS::EC2::Volume","Properties":{"Encrypted":false}}}}"#;
    assert_eq!(run_fixture(&r, "t.fail.json", json_bad), Ok(1));
    let unk = "Parameters:\n  E:\n    Type: String\nResources:\n  V:\n    Type: AWS::EC2::Volume\n    Properties:\n      Encrypted: !Ref E\n";
    assert_eq!(run_fixture(&r, "t.pass.yaml", unk), Ok(0));
    // A Terraform rule never runs on a CloudFormation resource.
    let tf = rule("iac.aws.ebs-volume-unencrypted");
    assert_eq!(run_fixture(&tf, "t.pass.yaml", bad), Ok(0));
}
