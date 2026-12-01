//! Loader behaviour: Dockerfile, Kubernetes, CloudFormation, Terraform.

use std::fs;
use std::path::Path;

use bellu_scan_iac::{IacFormat, contains_unknown, detect, is_unknown, load_file, load_terraform};
use proptest::prelude::*;
use serde_json::{Value, json};

fn write(dir: &Path, name: &str, text: &str) {
    fs::create_dir_all(dir.join(name).parent().unwrap()).unwrap();
    fs::write(dir.join(name), text).unwrap();
}

fn tmp(name: &str) -> std::path::PathBuf {
    let d = std::env::temp_dir().join(format!("bellu-iac-{name}-{}", std::process::id()));
    let _ = fs::remove_dir_all(&d);
    fs::create_dir_all(&d).unwrap();
    d
}

fn res<'a>(v: &'a Value, addr: &str) -> &'a Value {
    v["resources"]
        .as_array()
        .unwrap()
        .iter()
        .find(|r| r["address"] == addr)
        .unwrap_or_else(|| panic!("no resource {addr} in {v}"))
}

#[test]
fn dockerfile_stages_flags_heredoc_and_arg() {
    let src = "# syntax=docker/dockerfile:1\nARG V=3.19\nFROM --platform=linux/amd64 alpine:${V} AS build\nRUN apk add \\\n  # comment\n  curl\nCOPY --chown=a:b <<EOF /x\nhello\nEOF\nFROM scratch\nCMD [\"/app\", \"-v\"]\nUSER root\n";
    let out = load_file("Dockerfile", src);
    assert_eq!(out.docs.len(), 1);
    let d = &out.docs[0];
    assert_eq!(d.format, IacFormat::Dockerfile);
    let st = &d.value["stages"];
    assert_eq!(st.as_array().unwrap().len(), 2);
    assert_eq!(st[0]["from"], "alpine:3.19");
    assert_eq!(st[0]["name"], "build");
    assert_eq!(st[0]["platform"], "linux/amd64");
    let run = &st[0]["commands"][0];
    assert_eq!(run["cmd"], "RUN");
    assert_eq!(run["value"][0], "apk add curl");
    assert_eq!(
        (run["start"].as_u64(), run["end"].as_u64()),
        (Some(4), Some(6))
    );
    let copy = &st[0]["commands"][1];
    assert_eq!(copy["flags"][0], "--chown=a:b");
    assert_eq!(copy["end"], 9);
    let cmd = &st[1]["commands"][0];
    assert_eq!(cmd["json_form"], true);
    assert_eq!(cmd["value"], json!(["/app", "-v"]));
    assert_eq!(d.value["preamble"][0]["cmd"], "ARG");
    let sp = d.spans.resolve("/stages/0/commands/0");
    assert_eq!((sp.start, sp.end), (4, 6));
}

#[test]
fn kubernetes_multidoc_with_pod_specs_and_spans() {
    let src = "apiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: a\nspec:\n  template:\n    spec:\n      containers:\n        - name: c\n          image: x\n          securityContext:\n            privileged: true\n---\napiVersion: v1\nkind: ConfigMap\ndata:\n  a: \"1\"\n---\nfoo: bar\n";
    let out = load_file("m.yaml", src);
    assert_eq!(out.docs.len(), 2, "non-k8s document is skipped");
    let d = &out.docs[0];
    assert_eq!(d.format, IacFormat::Kubernetes);
    assert_eq!(d.value["pod_specs"][0]["path"], "/spec/template/spec");
    assert_eq!(
        d.value["pod_specs"][0]["spec"]["containers"][0]["securityContext"]["privileged"],
        true
    );
    let sp = d
        .spans
        .resolve("/spec/template/spec/containers/0/securityContext/privileged");
    assert_eq!((sp.start, sp.end), (12, 12));
    let sp = d.spans.resolve("/spec/template/spec/containers/0");
    assert_eq!((sp.start, sp.end), (9, 12));
    assert_eq!(out.docs[1].doc_index, 1);
    assert_eq!(out.docs[1].value["pod_specs"], json!([]));
}

#[test]
fn yaml_anchors_merge_keys_and_errors() {
    let src = "apiVersion: v1\nkind: Pod\nx: &a {p: 1, q: 2}\ny:\n  <<: *a\n  q: 3\n";
    let out = load_file("a.yml", src);
    assert_eq!(out.docs[0].value["y"], json!({"p": 1, "q": 3}));
    let bad = load_file("bad.yaml", "a: [1, 2\nb: : :\n");
    assert!(bad.docs.is_empty());
    assert_eq!(bad.warnings.len(), 1);
    assert_eq!(bad.warnings[0].file, "bad.yaml");
}

#[test]
fn yaml_alias_bomb_is_bounded() {
    let mut s = String::from("apiVersion: v1\nkind: X\na0: &a0 [x, x, x, x, x, x, x, x, x, x]\n");
    for i in 1..8 {
        s.push_str(&format!(
            "a{i}: &a{i} [*a{p}, *a{p}, *a{p}, *a{p}, *a{p}, *a{p}, *a{p}, *a{p}, *a{p}, *a{p}]\n",
            p = i - 1
        ));
    }
    let out = load_file("bomb.yaml", &s);
    assert!(out.docs.is_empty());
    assert_eq!(out.warnings.len(), 1);
}

#[test]
fn cloudformation_yaml_intrinsics() {
    let src = "AWSTemplateFormatVersion: '2010-09-09'\nParameters:\n  Env:\n    Type: String\n    Default: prod\n  Free:\n    Type: String\nConditions:\n  IsProd: !Equals [!Ref Env, prod]\n  IsFree: !Equals [!Ref Free, x]\nResources:\n  B:\n    Type: AWS::S3::Bucket\n    Properties:\n      BucketName: !Sub '${Env}-${AWS::Region}'\n      Tags: !If [IsProd, [a, b], !Ref 'AWS::NoValue']\n      Other: !Join ['-', [x, !Ref Env]]\n      Unk: !GetAtt Q.Arn\n      Free: !Ref Free\n  Gone:\n    Type: AWS::S3::Bucket\n    Condition: NotProd\n  C:\n    Type: AWS::SQS::Queue\n    Condition: IsFree\n";
    let out = load_file("t.yaml", src);
    assert_eq!(out.docs.len(), 1, "{:?}", out.warnings);
    let d = &out.docs[0];
    assert_eq!(d.format, IacFormat::CloudFormation);
    let b = res(&d.value, "B");
    assert_eq!(b["type"], "AWS::S3::Bucket");
    let a = &b["attributes"];
    assert_eq!(a["BucketName"], "prod-us-east-1");
    assert_eq!(a["Tags"], json!(["a", "b"]));
    assert_eq!(a["Other"], "x-prod");
    assert!(is_unknown(&a["Unk"]));
    assert!(is_unknown(&a["Free"]));
    // Unknown condition keeps the resource; the undefined one is unknown too.
    assert!(
        d.value["resources"]
            .as_array()
            .unwrap()
            .iter()
            .any(|r| r["address"] == "C")
    );
    let sp = d.spans.resolve("/resources/0/attributes/BucketName");
    assert_eq!((sp.start, sp.end), (15, 15));
}

#[test]
fn cloudformation_json_detected() {
    let src = r#"{"Resources":{"B":{"Type":"AWS::S3::Bucket","Properties":{"BucketName":{"Fn::Join":["",["a","b"]]}}}}}"#;
    assert!(detect("t.json", src.as_bytes()).contains(&IacFormat::CloudFormation));
    let out = load_file("t.json", src);
    assert_eq!(
        res(&out.docs[0].value, "B")["attributes"]["BucketName"],
        "ab"
    );
    let bad = load_file("t.json", "{");
    assert_eq!(bad.warnings.len(), 1);
}

#[test]
fn detect_by_name_and_content() {
    assert_eq!(detect("a/Dockerfile.dev", b""), vec![IacFormat::Dockerfile]);
    assert_eq!(detect("x.dockerfile", b""), vec![IacFormat::Dockerfile]);
    assert_eq!(detect("main.tf", b""), vec![IacFormat::Terraform]);
    assert!(detect("x.yaml", b"apiVersion: v1\nkind: Pod").contains(&IacFormat::Kubernetes));
    assert!(detect("x.yaml", b"nothing").is_empty());
    assert_eq!(
        detect("p.tfplan.json", b"Resources"),
        vec![IacFormat::Terraform]
    );
}

#[test]
fn terraform_variables_locals_modules_and_unknowns() {
    let d = tmp("tf1");
    write(
        &d,
        "main.tf",
        r#"variable "region" { default = "eu-west-1" }
variable "needs_input" {}
variable "enc" { default = false }
locals {
  b = local.a
  a = "${var.region}-x"
  cfg = { open = var.needs_input, name = "n" }
}
module "net" {
  source = "./modules/net"
  cidr   = "0.0.0.0/0"
}
module "remote" {
  source = "hashicorp/consul/aws"
}
resource "aws_s3_bucket" "b" {
  bucket = local.b
  acl    = var.needs_input
  tags   = local.cfg
  versioning {
    enabled = var.enc
  }
  dynamic "rule" {
    for_each = var.needs_input
    content {
      x = 1
    }
  }
}
resource "aws_instance" "many" {
  count = 2
  ami   = "ami-${count.index}"
}
resource "aws_instance" "unk" {
  count = var.needs_input
  ami   = "ami-1"
  type  = module.remote.out
  open  = module.net.cidr
}
resource "aws_sg" "e" {
  for_each = { a = "x", b = "y" }
  name     = each.key
}
"#,
    );
    write(
        &d,
        "modules/net/main.tf",
        "variable \"cidr\" {}\noutput \"cidr\" { value = var.cidr }\nresource \"aws_sg\" \"in\" {\n  cidr = var.cidr\n}\n",
    );
    let out = load_terraform(&d, &[d.clone(), d.join("modules/net")]);
    assert_eq!(out.docs.len(), 1, "child module is not a root");
    let v = &out.docs[0].value;
    let b = &res(v, "aws_s3_bucket.b")["attributes"];
    assert_eq!(b["bucket"], "eu-west-1-x");
    assert!(is_unknown(&b["acl"]));
    assert!(
        contains_unknown(&b["tags"]),
        "partial local is unknown for consumers"
    );
    assert_eq!(b["versioning"][0]["enabled"], false);
    assert!(is_unknown(&b["rule"]));
    assert_eq!(res(v, "aws_instance.many[1]")["attributes"]["ami"], "ami-1");
    let u = res(v, "aws_instance.unk");
    assert_eq!(u["__expanded_unknown__"], true);
    assert_eq!(u["attributes"]["ami"], "ami-1");
    assert!(is_unknown(&u["attributes"]["type"]));
    assert_eq!(u["attributes"]["open"], "0.0.0.0/0");
    assert_eq!(res(v, "aws_sg.e[\"a\"]")["attributes"]["name"], "a");
    assert_eq!(
        res(v, "module.net.aws_sg.in")["attributes"]["cidr"],
        "0.0.0.0/0"
    );
    assert!(
        out.warnings
            .iter()
            .any(|w| w.message.contains("remote") && w.file == "main.tf"),
        "{:?}",
        out.warnings
    );
    let sp = out.docs[0].spans.resolve("/resources/0");
    assert_eq!(sp.file.as_deref(), Some("main.tf"));
    assert_eq!((sp.start, sp.end), (16, 29));
    let _ = fs::remove_dir_all(&d);
}

#[test]
fn terraform_tfvars_parse_error_and_cycles() {
    let d = tmp("tf2");
    write(
        &d,
        "main.tf",
        "variable \"x\" {}\nmodule \"me\" {\n  source = \"./\"\n}\nresource \"t\" \"r\" {\n  v = var.x\n}\n",
    );
    write(&d, "terraform.tfvars", "x = \"hello\"\n");
    write(&d, "other/bad.tf", "resource \"a\" {{{\n");
    let out = load_terraform(&d, &[d.clone(), d.join("other")]);
    assert_eq!(res(&out.docs[0].value, "t.r")["attributes"]["v"], "hello");
    assert!(
        out.warnings
            .iter()
            .any(|w| w.file == "other/bad.tf" && w.message.contains("parse"))
    );
    assert!(
        out.warnings.iter().any(|w| w.message.contains("cycle")),
        "{:?}",
        out.warnings
    );
    let _ = fs::remove_dir_all(&d);
}

#[test]
fn terraform_block_lines_handle_strings_comments_heredocs() {
    let src = "# c {\nresource \"a\" \"b\" {\n  s = \"}{ ${ \"}\" }\"\n  h = <<EOT\n}\nEOT\n  /* } */\n}\n\nresource \"c\" \"d\" {\n}\n";
    assert_eq!(
        bellu_scan_iac::terraform::top_level_block_lines(src),
        vec![(2, 8), (10, 11)]
    );
}

proptest! {
    /// Any text must load without panicking; failures are warnings.
    #[test]
    fn loaders_never_panic(s in ".{0,200}") {
        let _ = load_file("Dockerfile", &s);
        let _ = load_file("x.yaml", &s);
        let _ = load_file("x.json", &s);
        let _ = bellu_scan_iac::terraform::top_level_block_lines(&s);
    }

    /// Unresolvable variables never leak a concrete value into attributes.
    #[test]
    fn unresolved_variable_is_unknown(name in "[a-z][a-z0-9_]{0,10}") {
        let d = tmp(&format!("p-{name}"));
        write(&d, "main.tf", &format!("variable \"{name}\" {{}}\nresource \"t\" \"r\" {{\n  a = var.{name}\n  b = \"p-${{var.{name}}}\"\n}}\n"));
        let out = load_terraform(&d, std::slice::from_ref(&d));
        let a = &out.docs[0].value["resources"][0]["attributes"];
        prop_assert!(is_unknown(&a["a"]) && is_unknown(&a["b"]));
        let _ = fs::remove_dir_all(&d);
    }
}
