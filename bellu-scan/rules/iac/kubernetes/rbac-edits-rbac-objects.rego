# METADATA
# title: "Role can change roles or bindings"
# custom:
#   id: iac.k8s.rbac-edits-rbac-objects
#   severity: high
#   description: "Role can change roles or bindings. The subject can grant itself more access."
#   resolution: "Limit RBAC changes to administrators."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
#   compliance: ["NIST-800-53:AC-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.k8s.rbac_edits_rbac_objects
import rego.v1

deny contains res if {
	input.kind in {"Role", "ClusterRole"}
	some i, r in input.rules
	some x_resources in r.resources
	x_resources in {"roles", "clusterroles", "rolebindings", "clusterrolebindings"}
	some x_verbs in r.verbs
	x_verbs in {"create", "update", "patch", "*"}

	res := {"msg": "Role can change roles or bindings", "path": ["rules", i]}
}
