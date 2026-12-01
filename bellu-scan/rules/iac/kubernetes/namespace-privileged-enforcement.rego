# METADATA
# title: "Namespace enforces the privileged profile"
# custom:
#   id: iac.k8s.namespace-privileged-enforcement
#   severity: high
#   description: "Namespace enforces the privileged profile. Every pod is allowed."
#   resolution: "Use baseline or restricted."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
package bellu.iac.k8s.namespace_privileged_enforcement
import rego.v1

deny contains res if {
	input.kind in {"Namespace"}
	input.metadata.labels["pod-security.kubernetes.io/enforce"] == "privileged"
	res := {"msg": "Namespace enforces the privileged profile", "path": ["metadata", "labels"]}
}
