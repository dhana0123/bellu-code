//! Kubernetes manifests: `apiVersion` + `kind` documents with a normalized
//! `pod_specs` view so one rule covers every workload kind.

use serde_json::{Value, json};

/// A document is Kubernetes when it has string `apiVersion` and `kind` keys.
#[must_use]
pub fn is_kubernetes(v: &Value) -> bool {
    v.get("apiVersion").is_some_and(Value::is_string) && v.get("kind").is_some_and(Value::is_string)
}

/// Pointer (relative to the document) of the pod spec for a workload kind.
fn pod_spec_path(kind: &str) -> Option<&'static [&'static str]> {
    Some(match kind {
        "Pod" => &["spec"],
        "Deployment"
        | "StatefulSet"
        | "DaemonSet"
        | "ReplicaSet"
        | "ReplicationController"
        | "Job" => &["spec", "template", "spec"],
        "CronJob" => &["spec", "jobTemplate", "spec", "template", "spec"],
        _ => return None,
    })
}

/// Add `pod_specs: [{ "path": "/spec/template/spec", "spec": {..} }]` to a
/// Kubernetes document. Non-workload kinds get an empty list.
#[must_use]
pub fn with_pod_specs(mut doc: Value) -> Value {
    let kind = doc
        .get("kind")
        .and_then(Value::as_str)
        .unwrap_or("")
        .to_owned();
    let mut specs = Vec::new();
    if let Some(segs) = pod_spec_path(&kind) {
        let mut cur = Some(&doc);
        for s in segs {
            cur = cur.and_then(|c| c.get(*s));
        }
        if let Some(spec) = cur.filter(|s| s.is_object()) {
            let path: String = segs.iter().map(|s| format!("/{s}")).collect();
            specs.push(json!({ "path": path, "spec": spec }));
        }
    }
    if let Value::Object(m) = &mut doc {
        m.insert("pod_specs".into(), Value::Array(specs));
    }
    doc
}
