# METADATA
# title: "Role can create pods"
# custom:
#   id: iac.k8s.rbac-creates-pods
#   severity: medium
#   description: "Role can create pods. Pod creation allows running any image with chosen privileges."
#   resolution: "Limit pod creation to controllers."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
#   compliance: ["CIS:K8S-5.1.4", "NIST-800-53:AC-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.k8s.rbac_creates_pods
import rego.v1

deny contains res if {
	input.kind in {"Role", "ClusterRole"}
	some i, r in input.rules
	some x_resources in r.resources
	x_resources in {"pods", "*"}
	some x_verbs in r.verbs
	x_verbs in {"create", "*"}

	res := {"msg": "Role can create pods", "path": ["rules", i]}
}
