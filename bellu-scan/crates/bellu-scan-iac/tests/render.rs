//! Helm and Kustomize rendering (Req 24.2 to 24.4): the built-in renderer on
//! own chart and overlay fixtures, and the external-binary path with fake
//! `helm` / `kustomize` scripts.
use std::fs;
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicUsize, Ordering};
use std::time::{Duration, Instant};

use bellu_scan_iac::render::{RenderOutcome, Renderer, WARN_ERROR, WARN_LIMITED};
use bellu_scan_iac::{IacDoc, contains_unknown, is_unknown};
use bellu_scan_walker::{Exclusions, WalkOptions};
use proptest::prelude::*;
use serde_json::Value;

fn tmp(name: &str) -> PathBuf {
    static N: AtomicUsize = AtomicUsize::new(0);
    let d = std::env::temp_dir().join(format!(
        "bellu-iac-render-{name}-{}-{}",
        std::process::id(),
        N.fetch_add(1, Ordering::Relaxed)
    ));
    let _ = fs::remove_dir_all(&d);
    fs::create_dir_all(&d).unwrap();
    d
}

fn copy_dir(from: &Path, to: &Path) {
    fs::create_dir_all(to).unwrap();
    for e in fs::read_dir(from).unwrap() {
        let e = e.unwrap();
        let t = to.join(e.file_name());
        if e.file_type().unwrap().is_dir() {
            copy_dir(&e.path(), &t);
        } else {
            fs::copy(e.path(), t).unwrap();
        }
    }
}

fn fixture(name: &str) -> PathBuf {
    let d = tmp(name);
    copy_dir(
        &Path::new(env!("CARGO_MANIFEST_DIR"))
            .join("tests/fixtures")
            .join(name),
        &d,
    );
    d
}

/// Default skip rules for `root`, as a hand-built `ScanContext` gets.
fn excl(root: &Path) -> Exclusions {
    Exclusions::new(root, &WalkOptions::default()).unwrap()
}

/// No binaries on the search path, so the built-in renderer runs.
fn builtin() -> Renderer {
    Renderer::new(Vec::new(), Duration::from_secs(30))
}

fn doc<'a>(out: &'a RenderOutcome, kind: &str, name: &str) -> &'a IacDoc {
    out.docs
        .iter()
        .find(|d| d.value["kind"] == kind && d.value["metadata"]["name"] == name)
        .unwrap_or_else(|| {
            let have: Vec<_> = out
                .docs
                .iter()
                .map(|d| (&d.value["kind"], &d.value["metadata"]["name"]))
                .collect();
            panic!("no {kind}/{name}; have {have:?}")
        })
}

fn line_of(file: &Path, needle: &str) -> usize {
    fs::read_to_string(file)
        .unwrap()
        .lines()
        .position(|l| l.contains(needle))
        .unwrap()
        + 1
}

#[test]
fn helm_builtin_renders_values_include_range_and_subchart() {
    let root = fixture("charts");
    let out = builtin().render(&root, &excl(&root));
    let d = doc(&out, "Deployment", "release-name-web");
    let c = &d.value["spec"]["template"]["spec"]["containers"][0];
    assert_eq!(c["image"], "nginx:1.25");
    assert_eq!(c["securityContext"]["privileged"], true);
    assert_eq!(c["resources"]["limits"]["cpu"], "100m");
    assert_eq!(c["env"].as_array().unwrap().len(), 2);
    assert_eq!(c["env"][1]["value"], "debug");
    assert_eq!(d.value["spec"]["replicas"], 2);
    assert_eq!(
        d.value["metadata"]["labels"]["app.kubernetes.io/version"],
        "1.25"
    );
    assert!(!d.value["pod_specs"].as_array().unwrap().is_empty());
    // `if` on a false value drops the Ingress; the second document stays.
    assert!(out.docs.iter().all(|d| d.value["kind"] != "Ingress"));
    doc(&out, "Service", "release-name-web");
    doc(&out, "Pod", "release-name-cache");
}

#[test]
fn helm_spans_point_at_template_lines() {
    let root = fixture("charts");
    let out = builtin().render(&root, &excl(&root));
    let d = doc(&out, "Deployment", "release-name-web");
    let tpl = root.join("web/templates/deployment.yaml");
    assert_eq!(d.file, "web/templates/deployment.yaml");
    let s = d
        .spans
        .resolve("/spec/template/spec/containers/0/securityContext/privileged");
    assert_eq!(s.file.as_deref(), Some("web/templates/deployment.yaml"));
    assert_eq!(s.start, line_of(&tpl, "privileged:"));
    // A value produced by a multi-line action maps to the action's line.
    let cpu = d
        .spans
        .resolve("/spec/template/spec/containers/0/resources/limits/cpu");
    assert_eq!(cpu.start, line_of(&tpl, "toYaml"));
    // Subchart documents point into the subchart template.
    let pod = doc(&out, "Pod", "release-name-cache");
    assert_eq!(pod.file, "web/charts/cache/templates/pod.yaml");
}

#[test]
fn helm_unsupported_constructs_are_unknown_and_warned() {
    let root = fixture("charts");
    let out = builtin().render(&root, &excl(&root));
    let d = doc(&out, "Deployment", "limited");
    let c = &d.value["spec"]["template"]["spec"]["containers"][0];
    assert!(is_unknown(&c["image"]), "{c}");
    assert!(is_unknown(&c["securityContext"]["privileged"]), "{c}");
    // The condition on an unsupported function is unknown, so its body is dropped.
    assert!(c.get("args").is_none());
    let w = out
        .warnings
        .iter()
        .find(|w| w.code == WARN_LIMITED && w.file.ends_with("templates/limited.yaml"))
        .expect("limited warning");
    assert!(
        w.message.contains("tpl") && w.message.contains("lookup"),
        "{}",
        w.message
    );
    // Remote dependency: warned, never fetched.
    assert!(
        out.warnings
            .iter()
            .any(|w| w.code == WARN_LIMITED && w.message.contains("remote-db"))
    );
}

#[test]
fn kustomize_builtin_resources_patches_prefix_images_and_remote() {
    let root = fixture("kustomize");
    let out = builtin().render(&root, &excl(&root));
    // Only the overlay is built; the base is its resource.
    assert_eq!(
        out.docs.len(),
        1,
        "{:?}",
        out.docs.iter().map(|d| &d.value).collect::<Vec<_>>()
    );
    let d = doc(&out, "Deployment", "prod-app");
    let v = &d.value;
    assert_eq!(v["metadata"]["namespace"], "prod");
    assert_eq!(v["metadata"]["labels"]["env"], "prod");
    assert_eq!(v["spec"]["replicas"], 5);
    let c = &v["spec"]["template"]["spec"]["containers"][0];
    assert_eq!(c["image"], "nginx:2.0");
    assert_eq!(c["securityContext"]["privileged"], true);
    // Spans keep pointing at the base file.
    assert_eq!(d.file, "base/deployment.yaml");
    let s = d
        .spans
        .resolve("/spec/template/spec/containers/0/securityContext/privileged");
    assert_eq!(s.file.as_deref(), Some("base/deployment.yaml"));
    assert_eq!(
        s.start,
        line_of(&root.join("base/deployment.yaml"), "privileged:")
    );
    let kinds: Vec<_> = out
        .warnings
        .iter()
        .map(|w| (w.code, w.message.as_str()))
        .collect();
    assert!(
        kinds
            .iter()
            .any(|(c, m)| *c == WARN_LIMITED && m.contains("remote resource")),
        "{kinds:?}"
    );
    assert!(
        kinds
            .iter()
            .any(|(c, m)| *c == WARN_LIMITED && m.contains("configMapGenerator")),
        "{kinds:?}"
    );
    assert!(
        out.warnings
            .iter()
            .all(|w| w.file == "overlay/kustomization.yaml")
    );
}

#[test]
fn kustomize_missing_resource_is_a_warning_with_the_path() {
    let root = tmp("missing");
    fs::write(
        root.join("kustomization.yaml"),
        "resources:\n  - nope.yaml\n  - ../outside\n",
    )
    .unwrap();
    let out = builtin().render(&root, &excl(&root));
    assert!(out.docs.is_empty());
    assert_eq!(out.warnings.len(), 2);
    assert!(
        out.warnings
            .iter()
            .all(|w| w.code == WARN_ERROR && w.file == "kustomization.yaml")
    );
}

#[test]
fn template_syntax_error_warns_and_other_templates_still_render() {
    let root = tmp("syntax");
    fs::create_dir_all(root.join("c/templates")).unwrap();
    fs::write(
        root.join("c/Chart.yaml"),
        "apiVersion: v2\nname: c\nversion: 1.0.0\n",
    )
    .unwrap();
    fs::write(root.join("c/templates/bad.yaml"), "a: {{ if .Values.x }}\n").unwrap();
    fs::write(
        root.join("c/templates/ok.yaml"),
        "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: ok\n",
    )
    .unwrap();
    let out = builtin().render(&root, &excl(&root));
    doc(&out, "ConfigMap", "ok");
    assert!(
        out.warnings
            .iter()
            .any(|w| w.code == WARN_LIMITED && w.file == "c/templates/bad.yaml")
    );
}

/// Every file name a render result carries: doc files, span files and
/// warning files.
fn named_files(out: &RenderOutcome) -> Vec<String> {
    let mut names: Vec<String> = Vec::new();
    for d in &out.docs {
        names.push(d.file.clone());
        names.extend(d.spans.iter().filter_map(|(_, s)| s.file.clone()));
    }
    names.extend(out.warnings.iter().map(|w| w.file.clone()));
    names
}

#[test]
fn excluded_subchart_template_is_reported_on_the_parent_chart_yaml() {
    // Req 1.11: `web/charts/cache/` is excluded by a `.gitignore` in the
    // parent chart; the parent still renders it.
    let root = fixture("charts");
    fs::write(root.join("web/.gitignore"), "charts/cache/\n").unwrap();
    fs::write(
        root.join("web/charts/cache/templates/pod.yaml"),
        "apiVersion: v1\nkind: Pod\nmetadata:\n  name: {{ .Release.Name }}-cache\n\
         spec:\n  containers:\n    - name: cache\n      image: redis:7\n\
         \x20     securityContext:\n        privileged: true\n",
    )
    .unwrap();
    let ex = excl(&root);
    assert!(ex.skip_file("web/charts/cache/templates/pod.yaml"));
    let out = builtin().render(&root, &ex);
    let pod = doc(&out, "Pod", "release-name-cache");
    let c = &pod.value["spec"]["containers"][0];
    assert_eq!(c["securityContext"]["privileged"], true);
    assert_eq!(pod.file, "web/Chart.yaml");
    let s = pod
        .spans
        .resolve("/spec/containers/0/securityContext/privileged");
    assert_eq!(s.file.as_deref(), Some("web/Chart.yaml"));
    assert_eq!(s.start, 1);
    // Parent templates keep their own file and lines.
    let web = doc(&out, "Deployment", "release-name-web");
    assert_eq!(web.file, "web/templates/deployment.yaml");
    let names = named_files(&out);
    assert!(
        names.iter().all(|f| !ex.skip_file(f) && !ex.skip_dir(f)),
        "{names:?}"
    );
}

#[test]
fn kustomize_base_in_fixtures_still_builds_and_names_only_kept_files() {
    // Req 1.12: with tests skipped, `fixtures/` is excluded, but the overlay
    // outside it lists a base inside it.
    let root = tmp("kbase");
    fs::create_dir_all(root.join("fixtures/base")).unwrap();
    fs::create_dir_all(root.join("overlay")).unwrap();
    fs::write(
        root.join("fixtures/base/kustomization.yaml"),
        "resources:\n  - deployment.yaml\n  - missing.yaml\n",
    )
    .unwrap();
    fs::write(
        root.join("fixtures/base/deployment.yaml"),
        "apiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: app\nspec:\n  template:\n\
         \x20   spec:\n      containers:\n        - name: app\n          image: nginx\n\
         \x20         securityContext:\n            privileged: true\n",
    )
    .unwrap();
    fs::write(
        root.join("overlay/kustomization.yaml"),
        "resources:\n  - ../fixtures/base\nnamePrefix: prod-\n",
    )
    .unwrap();
    let opts = WalkOptions {
        skip_tests: true,
        ..WalkOptions::default()
    };
    let ex = Exclusions::new(&root, &opts).unwrap();
    assert!(ex.skip_dir("fixtures/base"));
    let out = builtin().render(&root, &ex);
    let d = doc(&out, "Deployment", "prod-app");
    let c = &d.value["spec"]["template"]["spec"]["containers"][0];
    assert_eq!(c["securityContext"]["privileged"], true);
    assert_eq!(d.file, "overlay/kustomization.yaml");
    // The base's missing resource is still warned, on the overlay.
    assert!(
        out.warnings
            .iter()
            .any(|w| w.file == "overlay/kustomization.yaml" && w.message.contains("missing.yaml")),
        "{:?}",
        out.warnings
    );
    let names = named_files(&out);
    assert!(
        names.iter().all(|f| !f.starts_with("fixtures/")),
        "{names:?}"
    );
}

#[cfg(unix)]
mod external {
    use std::os::unix::fs::PermissionsExt;

    use super::*;

    fn fake(dir: &Path, name: &str, body: &str) {
        fs::create_dir_all(dir).unwrap();
        let p = dir.join(name);
        fs::write(&p, format!("#!/bin/sh\n{body}\n")).unwrap();
        fs::set_permissions(&p, fs::Permissions::from_mode(0o755)).unwrap();
    }

    fn with_bin(bin: &Path, timeout: Duration) -> Renderer {
        Renderer::new(vec![bin.to_path_buf()], timeout)
    }

    #[test]
    fn helm_binary_runs_without_shell_env_and_maps_source_lines() {
        let root = fixture("charts");
        let bin = tmp("bin");
        // Prints the argument list and whether any inherited variable leaked.
        fake(
            &bin,
            "helm",
            "echo '---'\necho '# Source: web/templates/deployment.yaml'\n\
             echo 'apiVersion: apps/v1'\necho 'kind: Deployment'\necho 'metadata:'\n\
             echo \"  name: \\\"$1-$2-${SECRET_ENV_FOR_TEST:-clean}\\\"\"\n\
             echo 'spec:'\necho '  template:'\necho '    spec:'\necho '      containers:'\n\
             echo '        - name: web'\necho '          securityContext:'\necho '            privileged: true'",
        );
        let out = with_bin(&bin, Duration::from_secs(30)).render(&root, &excl(&root));
        let helm_docs: Vec<_> = out
            .docs
            .iter()
            .filter(|d| d.value["metadata"]["name"] == "template-release-name-clean")
            .collect();
        assert_eq!(helm_docs.len(), 1, "{:?}", out.warnings);
        let d = helm_docs[0];
        assert_eq!(d.file, "web/templates/deployment.yaml");
        let s = d
            .spans
            .resolve("/spec/template/spec/containers/0/securityContext/privileged");
        assert_eq!(
            s.start,
            line_of(&root.join("web/templates/deployment.yaml"), "privileged:")
        );
        // The built-in renderer did not run.
        assert!(
            out.docs
                .iter()
                .all(|d| d.value["metadata"]["name"] != "release-name-cache")
        );
    }

    #[test]
    fn helm_failure_and_timeout_become_warnings_with_the_chart_path() {
        let root = fixture("charts");
        let bin = tmp("bin");
        fake(&bin, "helm", "echo 'Error: missing dependency' >&2\nexit 1");
        let out = with_bin(&bin, Duration::from_secs(30)).render(&root, &excl(&root));
        let w = out
            .warnings
            .iter()
            .find(|w| w.code == WARN_ERROR)
            .expect("error warning");
        assert_eq!(w.file, "web");
        assert!(
            w.message.contains("web") && w.message.contains("missing dependency"),
            "{}",
            w.message
        );
        assert!(out.docs.is_empty());

        // A busy loop (no external commands exist: PATH is empty) is killed.
        let bin = tmp("bin");
        fake(&bin, "helm", "while :; do :; done");
        let start = Instant::now();
        let out = with_bin(&bin, Duration::from_millis(400)).render(&root, &excl(&root));
        assert!(start.elapsed() < Duration::from_secs(10));
        assert!(
            out.warnings
                .iter()
                .any(|w| w.code == WARN_ERROR && w.message.contains("timed out")),
            "{:?}",
            out.warnings
        );
    }

    #[test]
    fn kustomize_binary_is_skipped_when_the_overlay_has_a_remote_base() {
        let root = fixture("kustomize");
        let bin = tmp("bin");
        fake(&bin, "kustomize", "echo 'must not run' >&2\nexit 1");
        let out = with_bin(&bin, Duration::from_secs(30)).render(&root, &excl(&root));
        assert!(
            out.warnings.iter().all(|w| w.code == WARN_LIMITED),
            "{:?}",
            out.warnings
        );
        doc(&out, "Deployment", "prod-app");
    }

    #[test]
    fn kustomize_binary_output_borrows_source_lines_from_the_builtin_build() {
        let root = fixture("kustomize");
        fs::write(
            root.join("overlay/kustomization.yaml"),
            "resources:\n  - ../base\nnamePrefix: prod-\n",
        )
        .unwrap();
        let bin = tmp("bin");
        fake(
            &bin,
            "kustomize",
            "echo 'apiVersion: apps/v1'\necho 'kind: Deployment'\necho 'metadata:'\necho '  name: prod-app'\n\
             echo 'spec:'\necho '  template:'\necho '    spec:'\necho '      containers:'\necho '        - name: app'\n\
             echo '          securityContext:'\necho '            privileged: true'",
        );
        let out = with_bin(&bin, Duration::from_secs(30)).render(&root, &excl(&root));
        let d = doc(&out, "Deployment", "prod-app");
        assert_eq!(d.file, "base/deployment.yaml");
        assert!(out.warnings.is_empty(), "{:?}", out.warnings);
    }
}

proptest! {
    /// Documents never carry an unknown value that came from a known one: a
    /// chart whose only value is a literal renders it unchanged.
    ///
    /// **Validates: Requirements 24.2**
    #[test]
    fn literal_values_render_unchanged(name in "[a-z][a-z0-9-]{0,12}", replicas in 0u32..50) {
        let root = tmp("prop");
        fs::create_dir_all(root.join("c/templates")).unwrap();
        fs::write(root.join("c/Chart.yaml"), "apiVersion: v2\nname: c\nversion: 1.0.0\n").unwrap();
        fs::write(root.join("c/values.yaml"), format!("name: {name}\nreplicas: {replicas}\n")).unwrap();
        fs::write(
            root.join("c/templates/d.yaml"),
            "apiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: {{ .Values.name | quote }}\nspec:\n  replicas: {{ .Values.replicas }}\n",
        ).unwrap();
        let out = builtin().render(&root, &excl(&root));
        prop_assert!(out.warnings.is_empty());
        prop_assert_eq!(out.docs.len(), 1);
        prop_assert_eq!(&out.docs[0].value["metadata"]["name"], &Value::String(name));
        prop_assert_eq!(&out.docs[0].value["spec"]["replicas"], &Value::from(replicas));
        prop_assert!(!contains_unknown(&out.docs[0].value));
        let _ = fs::remove_dir_all(&root);
    }
}
