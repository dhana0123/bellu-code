//! `bellu-scan-iac`: loaders that turn Dockerfiles, Kubernetes manifests,
//! CloudFormation templates and Terraform HCL into one common input document
//! ([`IacDoc`]) for Rego evaluation.
//!
//! Unknown values are the sentinel `{"__unknown__": true}` ([`unknown`]).
//! Rules must gate on it (`is_known`), so no finding depends on a value that
//! could not be resolved (Req 23.5).
//!
//! Parse failures never abort a load: they become [`Warning`]s that name the
//! file and the error (Req 23.11).

pub mod bicep;
pub mod ci;
pub mod cloudformation;
pub mod discover;
pub mod dockerfile;
pub mod engine;
pub mod eval;
pub mod formats;
pub mod gotpl;
pub mod kubernetes;
pub mod proto;
pub mod render;
pub mod run;
pub mod span;
pub mod terraform;
pub mod tfplan;
pub mod yaml;

use serde_json::{Map, Value};

pub use engine::IacEngine;
pub use eval::CompiledRule;
pub use run::run_fixture;
pub use span::{Span, SpanIndex};
pub use terraform::{load_terraform, load_terraform_files};

/// The input kinds a loader can produce.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, PartialOrd, Ord)]
pub enum IacFormat {
    Dockerfile,
    Kubernetes,
    Terraform,
    CloudFormation,
    GithubActions,
    GitlabCi,
    AzurePipelines,
    CircleCi,
    BitbucketPipelines,
    DockerCompose,
    Ansible,
    Arm,
    Pulumi,
    Serverless,
    OpenApi,
    Grpc,
    Crossplane,
    Knative,
}

impl IacFormat {
    /// Name used in rule metadata `inputs` selectors.
    #[must_use]
    pub fn as_str(self) -> &'static str {
        match self {
            IacFormat::Dockerfile => "dockerfile",
            IacFormat::Kubernetes => "kubernetes",
            IacFormat::Terraform => "terraform",
            IacFormat::CloudFormation => "cloudformation",
            IacFormat::GithubActions => "github-actions",
            IacFormat::GitlabCi => "gitlab-ci",
            IacFormat::AzurePipelines => "azure-pipelines",
            IacFormat::CircleCi => "circleci",
            IacFormat::BitbucketPipelines => "bitbucket-pipelines",
            IacFormat::DockerCompose => "docker-compose",
            IacFormat::Ansible => "ansible",
            IacFormat::Arm => "arm",
            IacFormat::Pulumi => "pulumi",
            IacFormat::Serverless => "serverless",
            IacFormat::OpenApi => "openapi",
            IacFormat::Grpc => "grpc",
            IacFormat::Crossplane => "crossplane",
            IacFormat::Knative => "knative",
        }
    }
}

/// Common input document handed to the rule evaluator.
#[derive(Debug, Clone)]
pub struct IacDoc {
    pub format: IacFormat,
    /// File name (Terraform: the root module directory).
    pub file: String,
    /// Position of the document inside a multi-document YAML file.
    pub doc_index: usize,
    pub value: Value,
    pub spans: SpanIndex,
}
impl IacDoc {
    /// Names `file` as the source of the whole document: sets
    /// [`IacDoc::file`] and points every span at line 1 of `file`. Used when
    /// the real source is a file the Walker skips (Requirement 1.11, 1.12).
    pub fn reattribute(&mut self, file: &str) {
        file.clone_into(&mut self.file);
        for s in self.spans.spans_mut() {
            *s = Span {
                file: Some(file.to_owned()),
                start: 1,
                end: 1,
            };
        }
    }
}

/// A non-fatal problem, tied to a file.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Warning {
    pub file: String,
    pub message: String,
}

#[derive(Debug, Clone, Default)]
pub struct LoadOutcome {
    pub docs: Vec<IacDoc>,
    pub warnings: Vec<Warning>,
}

/// The unknown sentinel.
#[must_use]
pub fn unknown() -> Value {
    let mut m = Map::new();
    m.insert("__unknown__".into(), Value::Bool(true));
    Value::Object(m)
}

/// True for the sentinel itself.
#[must_use]
pub fn is_unknown(v: &Value) -> bool {
    v.as_object()
        .is_some_and(|m| m.len() == 1 && m.get("__unknown__") == Some(&Value::Bool(true)))
}

/// True when the sentinel appears anywhere inside `v`.
#[must_use]
pub fn contains_unknown(v: &Value) -> bool {
    match v {
        Value::Object(m) => is_unknown(v) || m.values().any(contains_unknown),
        Value::Array(a) => a.iter().any(contains_unknown),
        _ => false,
    }
}

/// Bytes inspected when sniffing content.
pub const SNIFF_BYTES: usize = 64 * 1024;

fn base_name(name: &str) -> &str {
    name.rsplit(['/', '\\']).next().unwrap_or(name)
}

/// Dockerfile name rule (Req 23.1).
#[must_use]
pub fn is_dockerfile_name(name: &str) -> bool {
    let n = base_name(name).to_ascii_lowercase();
    n == "dockerfile" || n.starts_with("dockerfile.") || n.ends_with(".dockerfile")
}

fn is_yaml_name(n: &str) -> bool {
    let n = n.to_ascii_lowercase();
    n.ends_with(".yaml") || n.ends_with(".yml")
}

fn is_json_name(n: &str) -> bool {
    let n = n.to_ascii_lowercase();
    n.ends_with(".json") && !n.ends_with(".tfplan.json") && !n.ends_with(".tf.json")
}

/// Cheap candidate detection: file name first, then a bounded content sniff
/// of the first [`SNIFF_BYTES`]. A file can match several formats. The full
/// check happens in [`load_file`].
#[must_use]
pub fn detect(name: &str, head: &[u8]) -> Vec<IacFormat> {
    let mut out = Vec::new();
    let base = base_name(name);
    if is_dockerfile_name(base) {
        out.push(IacFormat::Dockerfile);
    }
    if base.to_ascii_lowercase().ends_with(".tf") {
        out.push(IacFormat::Terraform);
    }
    if is_yaml_name(base) || is_json_name(base) {
        let head = &head[..head.len().min(SNIFF_BYTES)];
        let text = String::from_utf8_lossy(head);
        if text.contains("apiVersion") && text.contains("kind") {
            out.push(IacFormat::Kubernetes);
        }
        if text.contains("Resources") {
            out.push(IacFormat::CloudFormation);
        }
        if is_yaml_name(base) {
            out.extend(ci::sniff_text(name, &text));
        }
        for f in formats::sniff_text(name, &text) {
            if !out.contains(&f) {
                out.push(f);
            }
        }
    }
    if base.to_ascii_lowercase().ends_with(".proto") {
        out.push(IacFormat::Grpc);
    }
    let lower = base.to_ascii_lowercase();
    if lower.ends_with(".tfplan.json") {
        out.push(IacFormat::Terraform);
    } else if lower.ends_with(".json") {
        let text = String::from_utf8_lossy(&head[..head.len().min(SNIFF_BYTES)]);
        if text.contains("terraform_version")
            && text.contains("format_version")
            && !out.contains(&IacFormat::Terraform)
        {
            out.push(IacFormat::Terraform);
        }
    }
    out
}

/// Load one Dockerfile, YAML or JSON file. Terraform is directory based; use
/// [`load_terraform`]. Files that are valid but not IaC give no documents.
#[must_use]
pub fn load_file(name: &str, text: &str) -> LoadOutcome {
    let mut out = LoadOutcome::default();
    let warn = |out: &mut LoadOutcome, m: String| {
        out.warnings.push(Warning {
            file: name.to_owned(),
            message: m,
        });
    };
    if is_dockerfile_name(name) {
        let (value, spans) = dockerfile::load_dockerfile(text);
        out.docs.push(IacDoc {
            format: IacFormat::Dockerfile,
            file: name.to_owned(),
            doc_index: 0,
            value,
            spans,
        });
        return out;
    }
    if name.to_ascii_lowercase().ends_with(".proto") {
        let (value, spans) = proto::load_proto(text);
        out.docs.push(IacDoc {
            format: IacFormat::Grpc,
            file: name.to_owned(),
            doc_index: 0,
            value,
            spans,
        });
        return out;
    }
    if tfplan::is_tfplan_name(name) || (is_json_name(name) && text.contains("terraform_version")) {
        match serde_json::from_str::<Value>(text) {
            Ok(value) if tfplan::is_tfplan(&value) => {
                let spans = yaml::parse_yaml(text)
                    .ok()
                    .and_then(|mut d| (d.len() == 1).then(|| d.remove(0).spans))
                    .unwrap_or_default();
                let (value, spans) = tfplan::load_plan(&value, &spans);
                out.docs.push(IacDoc {
                    format: IacFormat::Terraform,
                    file: name.to_owned(),
                    doc_index: 0,
                    value,
                    spans,
                });
                return out;
            }
            Ok(_) if tfplan::is_tfplan_name(name) => {
                warn(
                    &mut out,
                    "not a Terraform plan (no terraform_version, format_version and planned state)"
                        .to_owned(),
                );
                return out;
            }
            Err(e) if tfplan::is_tfplan_name(name) => {
                warn(&mut out, format!("JSON parse error: {e}"));
                return out;
            }
            _ => {}
        }
    }
    let docs: Vec<yaml::YamlDoc> = if is_json_name(name) {
        match serde_json::from_str::<Value>(text) {
            Ok(value) => {
                // Spans come from the YAML pass (JSON is a YAML subset).
                let spans = yaml::parse_yaml(text)
                    .ok()
                    .and_then(|mut d| (d.len() == 1).then(|| d.remove(0).spans))
                    .unwrap_or_default();
                vec![yaml::YamlDoc { value, spans }]
            }
            Err(e) => {
                warn(&mut out, format!("JSON parse error: {e}"));
                return out;
            }
        }
    } else if is_yaml_name(name) {
        match yaml::parse_yaml(text) {
            Ok(d) => d,
            Err(e) => {
                warn(&mut out, format!("YAML parse error: {e}"));
                return out;
            }
        }
    } else {
        return out;
    };
    for (i, d) in docs.into_iter().enumerate() {
        if kubernetes::is_kubernetes(&d.value) {
            if let Some((format, value)) = formats::k8s_extra(&d.value) {
                out.docs.push(IacDoc {
                    format,
                    file: name.to_owned(),
                    doc_index: i,
                    value,
                    spans: d.spans.clone(),
                });
            }
            out.docs.push(IacDoc {
                format: IacFormat::Kubernetes,
                file: name.to_owned(),
                doc_index: i,
                value: kubernetes::with_pod_specs(d.value),
                spans: d.spans,
            });
        } else if cloudformation::is_cloudformation(&d.value) {
            let (value, spans) = cloudformation::load_template(&d.value, &d.spans);
            out.docs.push(IacDoc {
                format: IacFormat::CloudFormation,
                file: name.to_owned(),
                doc_index: i,
                value,
                spans,
            });
        } else if let Some(format) = ci::classify(name, &d.value) {
            out.docs.push(IacDoc {
                format,
                file: name.to_owned(),
                doc_index: i,
                value: ci::load(format, d.value),
                spans: d.spans,
            });
        } else if let Some((format, value, spans)) = formats::classify(name, &d.value, &d.spans) {
            out.docs.push(IacDoc {
                format,
                file: name.to_owned(),
                doc_index: i,
                value,
                spans,
            });
        }
    }
    out
}
#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn reattribute_sets_file_and_points_spans_at_line_one() {
        let mut spans = SpanIndex::new();
        spans.insert(
            "/a",
            Span {
                file: Some("vendor/c/templates/d.yaml".into()),
                start: 7,
                end: 9,
            },
        );
        spans.insert(
            "/b",
            Span {
                file: None,
                start: 3,
                end: 4,
            },
        );
        let mut doc = IacDoc {
            format: IacFormat::Kubernetes,
            file: "vendor/c/templates/d.yaml".into(),
            doc_index: 2,
            value: Value::Null,
            spans,
        };
        doc.reattribute("chart/Chart.yaml");
        assert_eq!(doc.file, "chart/Chart.yaml");
        assert_eq!(doc.doc_index, 2);
        assert_eq!(doc.spans.len(), 2);
        for (_, s) in doc.spans.iter() {
            assert_eq!(s.file.as_deref(), Some("chart/Chart.yaml"));
            assert_eq!((s.start, s.end), (1, 1));
        }
    }
}
