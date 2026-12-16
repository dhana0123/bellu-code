//! docker-compose, Ansible, ARM and Bicep, Pulumi, Serverless, OpenAPI, gRPC,
//! Crossplane and Knative loaders and rules (Requirement 24.10, task 21.52).
use std::collections::BTreeSet;
use std::path::PathBuf;
use std::sync::Arc;
use std::time::Duration;

use bellu_scan_config::Settings;
use bellu_scan_core::{ArtifactStore, Budget, BufferSink, Engine, NetPolicy, ScanContext};
use bellu_scan_finding::{Finding, RelPath};
use bellu_scan_iac::bicep::{BicepCompiler, WARN_ERROR, WARN_MISSING};
use bellu_scan_iac::proto::load_proto;
use bellu_scan_iac::{IacEngine, IacFormat, detect, load_file};
use bellu_scan_rules::RulePack;
use bellu_scan_walker::{Exclusions, FileInput, FileMeta, WalkOptions};
use proptest::prelude::*;

/// Default skip rules for `root`, as a hand-built `ScanContext` gets.
fn excl(root: &std::path::Path) -> Exclusions {
    Exclusions::new(root, &WalkOptions::default()).unwrap()
}

fn formats_of(name: &str, text: &str) -> Vec<IacFormat> {
    let out = load_file(name, text);
    assert!(out.warnings.is_empty(), "{name}: {:?}", out.warnings);
    out.docs.iter().map(|d| d.format).collect()
}

const COMPOSE: &str = "services:\n  web:\n    image: nginx:1.27\n    ports:\n      - \"127.0.0.1:8080:80\"\n      - \"6379\"\n      - \"[::1]:9000:9000/udp\"\n      - target: 5432\n        published: 5432\n        host_ip: 0.0.0.0\n    environment:\n      A: one\n      B:\n      C: 3\n  db:\n    image: postgres:16\n    environment:\n      - D=four\n      - E\n";

#[test]
fn content_and_names_pick_the_format() {
    let arm = "{\"$schema\":\"https://schema.management.azure.com/schemas/2019-04-01/deploymentTemplate.json#\",\"contentVersion\":\"1.0.0.0\",\"resources\":[]}";
    let cases: Vec<(&str, &str, IacFormat)> = vec![
        ("docker-compose.yml", COMPOSE, IacFormat::DockerCompose),
        ("x.yml", COMPOSE, IacFormat::DockerCompose),
        ("compose.yaml", "services: {}\n", IacFormat::DockerCompose),
        (
            "site.yml",
            "- hosts: all\n  tasks:\n    - ping:\n",
            IacFormat::Ansible,
        ),
        (
            "roles/web/tasks/main.yml",
            "- name: x\n  ping:\n",
            IacFormat::Ansible,
        ),
        ("azuredeploy.json", arm, IacFormat::Arm),
        (
            "api.yaml",
            "openapi: 3.1.0\ninfo: {title: t, version: '1'}\npaths: {}\n",
            IacFormat::OpenApi,
        ),
        (
            "api.json",
            "{\"swagger\": \"2.0\", \"paths\": {}}",
            IacFormat::OpenApi,
        ),
        (
            "serverless.yml",
            "service: s\nprovider:\n  name: aws\n",
            IacFormat::Serverless,
        ),
        (
            "Pulumi.yaml",
            "name: p\nruntime: nodejs\n",
            IacFormat::Pulumi,
        ),
        (
            "Pulumi.dev.yaml",
            "config:\n  aws:region: us-east-1\n",
            IacFormat::Pulumi,
        ),
        ("svc.proto", "syntax = \"proto3\";\n", IacFormat::Grpc),
    ];
    for (name, text, want) in cases {
        assert_eq!(formats_of(name, text), vec![want], "{name}");
        assert!(
            detect(name, text.as_bytes()).contains(&want),
            "detect {name}"
        );
    }
}

#[test]
fn other_files_are_not_these_formats() {
    for (name, text) in [
        ("a.yml", "key: value\n"),
        ("a.yml", "- 1\n- 2\n"),
        ("a.yml", "- hosts: all\n"),
        ("a.yml", "config:\n  a: 1\n"),
        ("a.yml", "service: s\n"),
        ("a.json", "{\"openapi\": \"3.0.0\"}"),
        ("a.json", "{\"resources\": []}"),
    ] {
        assert!(formats_of(name, text).is_empty(), "{name}: {text}");
    }
}

#[test]
fn crossplane_and_knative_come_with_the_kubernetes_document() {
    let kn = "apiVersion: serving.knative.dev/v1\nkind: Service\nmetadata:\n  name: hello\nspec:\n  template:\n    spec:\n      containers:\n        - image: a:1\n      initContainers:\n        - image: b:1\n";
    assert_eq!(
        formats_of("k.yaml", kn),
        vec![IacFormat::Knative, IacFormat::Kubernetes]
    );
    let out = load_file("k.yaml", kn);
    let list = out.docs[0].value["knative_containers"].as_array().unwrap();
    assert_eq!(list.len(), 2);
    assert_eq!(
        list[0]["at"],
        serde_json::json!(["spec", "template", "spec", "containers", 0])
    );

    let xp = "apiVersion: apiextensions.crossplane.io/v1\nkind: Composition\nmetadata:\n  name: c\nspec:\n  resources:\n    - name: b\n      base:\n        apiVersion: rds.aws.upbound.io/v1beta1\n        kind: Instance\n        spec:\n          forProvider:\n            publiclyAccessible: true\n";
    assert_eq!(
        formats_of("c.yaml", xp),
        vec![IacFormat::Crossplane, IacFormat::Kubernetes]
    );
    let out = load_file("c.yaml", xp);
    let r = &out.docs[0].value["crossplane_resources"][0];
    assert_eq!(
        (
            r["provider"].as_str(),
            r["service"].as_str(),
            r["kind"].as_str()
        ),
        (Some("aws"), Some("rds"), Some("Instance"))
    );
    assert_eq!(
        r["at"],
        serde_json::json!(["spec", "resources", 0, "base", "spec", "forProvider"])
    );
    // A plain Kubernetes manifest is not changed.
    assert_eq!(
        formats_of(
            "p.yaml",
            "apiVersion: v1\nkind: Pod\nmetadata: {name: p}\nspec: {}\n"
        ),
        vec![IacFormat::Kubernetes]
    );
}

#[test]
fn compose_lists_env_and_ports() {
    let out = load_file("docker-compose.yml", COMPOSE);
    let v = &out.docs[0].value;
    let env: Vec<(String, Option<String>)> = v["compose_env"]
        .as_array()
        .unwrap()
        .iter()
        .map(|e| {
            (
                format!(
                    "{}.{}",
                    e["service"].as_str().unwrap(),
                    e["name"].as_str().unwrap()
                ),
                e["value"].as_str().map(str::to_owned),
            )
        })
        .collect();
    assert_eq!(
        env,
        [
            // Services are listed in key order.
            ("db.D".to_owned(), Some("four".to_owned())),
            ("db.E".to_owned(), None),
            ("web.A".to_owned(), Some("one".to_owned())),
            ("web.B".to_owned(), None),
            ("web.C".to_owned(), Some("3".to_owned())),
        ]
    );
    let ports: Vec<(&str, &str, &str, &str)> = v["compose_ports"]
        .as_array()
        .unwrap()
        .iter()
        .map(|p| {
            (
                p["host_ip"].as_str().unwrap(),
                p["published"].as_str().unwrap(),
                p["target"].as_str().unwrap(),
                p["protocol"].as_str().unwrap(),
            )
        })
        .collect();
    assert_eq!(
        ports,
        [
            ("127.0.0.1", "8080", "80", "tcp"),
            ("", "", "6379", "tcp"),
            ("::1", "9000", "9000", "udp"),
            ("0.0.0.0", "5432", "5432", "tcp"),
        ]
    );
}

#[test]
fn ansible_tasks_blocks_and_module_names() {
    let text = "- hosts: all\n  tasks:\n    - name: a\n      ansible.builtin.shell: echo a\n    - block:\n        - name: b\n          get_url: {url: http://x, dest: /t}\n      rescue:\n        - name: c\n          action: command id\n  handlers:\n    - name: d\n      service: {name: x, state: restarted}\n      when: x\n";
    let out = load_file("play.yml", text);
    let doc = &out.docs[0];
    let tasks = doc.value["ansible_tasks"].as_array().unwrap();
    let names: Vec<(&str, &str)> = tasks
        .iter()
        .map(|t| (t["name"].as_str().unwrap(), t["module"].as_str().unwrap()))
        .collect();
    assert_eq!(
        names,
        [
            ("a", "shell"),
            ("b", "get_url"),
            ("c", "command"),
            ("d", "service")
        ]
    );
    assert_eq!(tasks[0]["cmd"], "echo a");
    assert_eq!(tasks[2]["cmd"], "id");
    assert_eq!(tasks[0]["key"], "ansible.builtin.shell");
    assert_eq!(
        tasks[1]["at"],
        serde_json::json!(["plays", 0, "tasks", 1, "block", 0])
    );
    // The remapped span index still finds the lines of a task.
    let span = doc.spans.resolve("/plays/0/tasks/0");
    assert_eq!((span.start, span.end), (3, 4));
}

#[test]
fn arm_expressions_are_unknown_and_children_get_full_types() {
    let text = r#"{
  "$schema": "https://schema.management.azure.com/schemas/2019-04-01/deploymentTemplate.json#",
  "contentVersion": "1.0.0.0",
  "resources": [
    {
      "type": "Microsoft.Network/networkSecurityGroups",
      "name": "nsg",
      "properties": {"tag": "[parameters('t')]", "literal": "[[x]"},
      "resources": [{"type": "securityRules", "name": "r", "properties": {}}]
    },
    {"type": "Microsoft.Resources/deployments", "name": "n",
     "properties": {"template": {"resources": [{"type": "Microsoft.Web/sites", "name": "w"}]}}}
  ]
}"#;
    let out = load_file("t.json", text);
    let doc = &out.docs[0];
    assert_eq!(doc.format, IacFormat::Arm);
    let list = doc.value["arm_resources"].as_array().unwrap();
    let types: Vec<&str> = list.iter().map(|r| r["type"].as_str().unwrap()).collect();
    assert_eq!(
        types,
        [
            "Microsoft.Network/networkSecurityGroups",
            "Microsoft.Network/networkSecurityGroups/securityRules",
            "Microsoft.Resources/deployments",
            "Microsoft.Web/sites",
        ]
    );
    assert!(bellu_scan_iac::is_unknown(&list[0]["properties"]["tag"]));
    assert_eq!(list[0]["properties"]["literal"], "[[x]");
    assert_eq!(
        list[1]["at"],
        serde_json::json!(["resources", 0, "resources", 0])
    );
}

#[test]
fn proto_is_parsed_with_lines() {
    let text = "syntax = \"proto3\";\n// comment { with brace\npackage a.b;\nimport \"google/protobuf/any.proto\";\noption java_package = \"x\";\nmessage Outer {\n  string name = 1;\n  map<string, int32> m = 2;\n  repeated bytes secret = 3 [deprecated = true, debug_redact = true];\n  oneof k {\n    string a = 4;\n  }\n  message Inner {\n    int32 n = 1;\n  }\n  enum E { Z = 0; }\n  reserved 9;\n}\nenum Role {\n  option allow_alias = true;\n  ROLE_ADMIN = 0;\n  ROLE_USER = 1;\n}\nservice S {\n  rpc A (Req) returns (stream Resp);\n  rpc B (stream Req) returns (Resp) {\n    option (x) = true;\n  }\n}\n";
    let (v, spans) = load_proto(text);
    assert_eq!(v["syntax"], "proto3");
    assert_eq!(v["package"], "a.b");
    assert_eq!(v["imports"][0]["path"], "google/protobuf/any.proto");
    assert_eq!(v["options"]["java_package"], "x");
    let names: Vec<&str> = v["messages"]
        .as_array()
        .unwrap()
        .iter()
        .map(|m| m["name"].as_str().unwrap())
        .collect();
    assert_eq!(names, ["Outer", "Outer.Inner"]);
    let fields = v["messages"][0]["fields"].as_array().unwrap();
    let f: Vec<(&str, &str, bool)> = fields
        .iter()
        .map(|f| {
            (
                f["name"].as_str().unwrap(),
                f["type"].as_str().unwrap(),
                f["in_oneof"].as_bool().unwrap(),
            )
        })
        .collect();
    assert_eq!(
        f,
        [
            ("name", "string", false),
            ("m", "map<string,int32>", false),
            ("secret", "bytes", false),
            ("a", "string", true)
        ]
    );
    assert_eq!(fields[2]["label"], "repeated");
    assert_eq!(fields[2]["options"]["debug_redact"], "true");
    let enums: Vec<&str> = v["enums"]
        .as_array()
        .unwrap()
        .iter()
        .map(|m| m["name"].as_str().unwrap())
        .collect();
    assert_eq!(enums, ["Outer.E", "Role"]);
    assert_eq!(v["enums"][1]["values"][0]["number"], "0");
    let rpcs = &v["services"][0]["rpcs"];
    assert_eq!(rpcs[0]["server_streaming"], true);
    assert_eq!(rpcs[0]["client_streaming"], false);
    assert_eq!(rpcs[1]["client_streaming"], true);
    let line = |p: &str| {
        let s = spans.resolve(p);
        (s.start, s.end)
    };
    assert_eq!(line("/messages/0"), (6, 18));
    assert_eq!(line("/messages/0/fields/2"), (9, 9));
    assert_eq!(line("/messages/1"), (13, 15));
    assert_eq!(line("/enums/1/values/0"), (21, 21));
    assert_eq!(line("/services/0/rpcs/1"), (26, 28));
}

proptest! {
    #[test]
    fn loaders_never_panic(text in "(?s).{0,300}") {
        let _ = load_proto(&text);
        for name in ["a.proto", "docker-compose.yml", "site.yml", "tasks/main.yml", "t.json", "serverless.yml", "Pulumi.yaml"] {
            let _ = load_file(name, &text);
        }
    }

    #[test]
    fn proto_message_lines_are_ordered(n in 1usize..8) {
        let text: String = (0..n).map(|i| format!("message M{i} {{\n  int32 a = 1;\n}}\n")).collect();
        let (v, spans) = load_proto(&text);
        prop_assert_eq!(v["messages"].as_array().unwrap().len(), n);
        for i in 0..n {
            let s = spans.resolve(&format!("/messages/{i}"));
            prop_assert_eq!((s.start, s.end), (i * 3 + 1, i * 3 + 3));
        }
    }
}

// ----------------------------------------------------------------- engine

fn context(root: PathBuf) -> ScanContext {
    let pack = RulePack::builtin().unwrap();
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
        target_root: root,
    }
}

fn scan(path: &str, text: &str) -> Vec<Finding> {
    let ctx = context(std::env::temp_dir());
    let engine = IacEngine::new();
    engine.prepare(&ctx).unwrap();
    let mut sink = BufferSink::default();
    let file = FileInput {
        meta: FileMeta {
            path: RelPath::parse(path).unwrap(),
            size: text.len() as u64,
            binary: false,
            minified: false,
            vendored: false,
            generated: false,
        },
        abs_path: PathBuf::from(path),
        content: Arc::from(text.as_bytes()),
    };
    assert!(
        engine.wants(&file.meta) != bellu_scan_core::Interest::Skip,
        "{path}"
    );
    engine
        .scan_file(
            &ctx,
            &file,
            &Budget::new(Duration::from_secs(60)),
            &mut sink,
        )
        .unwrap();
    sink.findings.into_iter().map(|f| f.finding).collect()
}

fn lines(f: &[Finding], id: &str) -> Vec<u32> {
    f.iter()
        .filter(|f| f.rule_id() == id)
        .map(Finding::start_line)
        .collect()
}

#[test]
fn findings_carry_the_lines_of_the_file() {
    let compose = "services:\n  web:\n    image: nginx:latest\n    privileged: true\n    environment:\n      DB_PASSWORD: hunter2hunter2\n    ports:\n      - \"6379:6379\"\n";
    let f = scan("deploy/docker-compose.yml", compose);
    assert_eq!(lines(&f, "iac.compose.privileged"), [4]);
    assert_eq!(lines(&f, "iac.compose.image-not-pinned"), [3]);
    assert_eq!(lines(&f, "iac.compose.env-plain-secret"), [6]);
    assert_eq!(lines(&f, "iac.compose.datastore-port-exposed"), [8]);

    let play = "- hosts: all\n  tasks:\n    - name: fetch\n      ansible.builtin.get_url:\n        url: https://x.example/a\n        dest: /tmp/a\n        validate_certs: no\n";
    let f = scan("site.yml", play);
    assert_eq!(lines(&f, "iac.ansible.validate-certs-disabled"), [7]);
    assert_eq!(lines(&f, "iac.ansible.get-url-no-checksum"), [3]);

    let proto = "syntax = \"proto3\";\npackage a.v1;\nmessage L {\n  string password = 1;\n}\nenum Role {\n  ROLE_ADMIN = 0;\n}\n";
    let f = scan("a/login.proto", proto);
    assert_eq!(lines(&f, "iac.grpc.sensitive-field-not-redacted"), [4]);
    assert_eq!(lines(&f, "iac.grpc.enum-privileged-default"), [7]);
    assert!(lines(&f, "iac.grpc.missing-package").is_empty());

    let kn = "apiVersion: serving.knative.dev/v1\nkind: Service\nmetadata:\n  name: hello\nspec:\n  template:\n    spec:\n      containers:\n        - image: app:latest\n";
    let f = scan("kn.yaml", kn);
    assert_eq!(lines(&f, "iac.knative.image-not-pinned"), [9]);
}

#[test]
fn arm_expression_values_give_no_finding() {
    let arm = |v: &str| {
        format!(
            "{{\n  \"$schema\": \"https://schema.management.azure.com/schemas/2019-04-01/deploymentTemplate.json#\",\n  \"contentVersion\": \"1.0.0.0\",\n  \"resources\": [{{\n    \"type\": \"Microsoft.Storage/storageAccounts\",\n    \"name\": \"s\",\n    \"properties\": {{\n      \"supportsHttpsTrafficOnly\": {v}\n    }}\n  }}]\n}}\n"
        )
    };
    let f = scan("azuredeploy.json", &arm("false"));
    assert_eq!(lines(&f, "iac.arm.storage-https-off"), [8]);
    let f = scan("azuredeploy.json", &arm("\"[parameters('https')]\""));
    assert!(lines(&f, "iac.arm.storage-https-off").is_empty());
    // A whole `properties` value that is an expression hides absent keys too.
    let vault = "{\"$schema\": \"https://schema.management.azure.com/schemas/2019-04-01/deploymentTemplate.json#\", \"contentVersion\": \"1.0.0.0\", \"resources\": [{\"type\": \"Microsoft.KeyVault/vaults\", \"name\": \"v\", \"properties\": \"[variables('props')]\"}]}";
    assert!(
        lines(
            &scan("v.json", vault),
            "iac.arm.keyvault-no-purge-protection"
        )
        .is_empty()
    );
}

// ------------------------------------------------------------------ Bicep

#[cfg(unix)]
mod bicep {
    use super::*;
    use std::os::unix::fs::PermissionsExt;

    fn fake_bicep(dir: &std::path::Path, script: &str) {
        let p = dir.join("bicep");
        std::fs::write(&p, format!("#!/bin/sh\n{script}\n")).unwrap();
        std::fs::set_permissions(&p, std::fs::Permissions::from_mode(0o755)).unwrap();
    }

    fn tree(name: &str) -> (PathBuf, PathBuf) {
        let base =
            std::env::temp_dir().join(format!("bellu-iac-bicep-{name}-{}", std::process::id()));
        let _ = std::fs::remove_dir_all(&base);
        let root = base.join("repo");
        let bin = base.join("bin");
        std::fs::create_dir_all(root.join("infra")).unwrap();
        std::fs::create_dir_all(&bin).unwrap();
        std::fs::write(root.join("infra/main.bicep"), "param x string\n").unwrap();
        std::fs::write(root.join("infra/main.bicepparam"), "using './main.bicep'\n").unwrap();
        (root, bin)
    }

    const ARM_OUT: &str = "{\"contentVersion\":\"1.0.0.0\",\"resources\":[{\"type\":\"Microsoft.Storage/storageAccounts\",\"name\":\"s\",\"properties\":{\"allowBlobPublicAccess\":true}}]}";

    #[test]
    fn compiled_template_is_loaded() {
        let (root, bin) = tree("ok");
        fake_bicep(&bin, &format!("echo '{ARM_OUT}'"));
        let out =
            BicepCompiler::new(vec![bin], Duration::from_secs(10)).compile(&root, &excl(&root));
        assert!(out.warnings.is_empty(), "{:?}", out.warnings);
        assert_eq!(out.docs.len(), 1);
        assert_eq!(out.docs[0].file, "infra/main.bicep");
        assert_eq!(out.docs[0].format, IacFormat::Arm);
        assert_eq!(out.docs[0].value["arm_resources"][0]["name"], "s");
    }

    #[test]
    fn missing_tool_failure_and_timeout_warn_and_continue() {
        let (root, bin) = tree("bad");
        // No binary on the search path.
        let out = BicepCompiler::new(vec![bin.clone()], Duration::from_secs(10))
            .compile(&root, &excl(&root));
        assert!(out.docs.is_empty());
        assert_eq!(out.warnings.len(), 1);
        assert_eq!(out.warnings[0].code, WARN_MISSING);
        assert_eq!(out.warnings[0].file, "infra/main.bicep");
        // A relative PATH entry is never used.
        let out = BicepCompiler::new(vec![PathBuf::from("bin")], Duration::from_secs(10))
            .compile(&root, &excl(&root));
        assert_eq!(out.warnings[0].code, WARN_MISSING);
        // Compile error.
        fake_bicep(&bin, "echo 'Error BCP018: expected }' >&2; exit 1");
        let out = BicepCompiler::new(vec![bin.clone()], Duration::from_secs(10))
            .compile(&root, &excl(&root));
        assert_eq!(out.warnings[0].code, WARN_ERROR);
        assert!(
            out.warnings[0].message.contains("BCP018"),
            "{:?}",
            out.warnings
        );
        assert!(out.warnings[0].message.contains("infra/main.bicep"));
        // Not JSON.
        fake_bicep(&bin, "echo nope");
        let out = BicepCompiler::new(vec![bin.clone()], Duration::from_secs(10))
            .compile(&root, &excl(&root));
        assert_eq!(out.warnings[0].code, WARN_ERROR);
        // Timeout.
        fake_bicep(&bin, "sleep 30");
        let start = std::time::Instant::now();
        let out =
            BicepCompiler::new(vec![bin], Duration::from_millis(300)).compile(&root, &excl(&root));
        assert_eq!(out.warnings[0].code, WARN_ERROR);
        assert!(start.elapsed() < Duration::from_secs(10));
    }

    #[test]
    fn no_bicep_files_give_nothing() {
        let (root, bin) = tree("none");
        std::fs::remove_file(root.join("infra/main.bicep")).unwrap();
        let out =
            BicepCompiler::new(vec![bin], Duration::from_secs(1)).compile(&root, &excl(&root));
        assert!(out.docs.is_empty() && out.warnings.is_empty());
    }
}
