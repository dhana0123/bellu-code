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
#   compliance: ["NIST-800-53:AC-6", "NIST-800-53:CM-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3", "SOC2:CC7.1"]
package bellu.iac.k8s.namespace_privileged_enforcement
import rego.v1

deny contains res if {
	input.kind in {"Namespace"}
	input.metadata.labels["pod-security.kubernetes.io/enforce"] == "privileged"
	res := {"msg": "Namespace enforces the privileged profile", "path": ["metadata", "labels"]}
}
