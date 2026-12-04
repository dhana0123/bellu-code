# METADATA
# title: "Role can run commands in pods"
# custom:
#   id: iac.k8s.rbac-pods-exec
#   severity: high
#   description: "Role can run commands in pods. Exec gives shell access to workloads."
#   resolution: "Remove pods/exec."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
#   compliance: ["NIST-800-53:AC-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.k8s.rbac_pods_exec
import rego.v1

deny contains res if {
	input.kind in {"Role", "ClusterRole"}
	some i, r in input.rules
	some x_resources in r.resources
	x_resources in {"pods/exec", "pods/attach", "*"}
	some x_verbs in r.verbs
	x_verbs in {"create", "get", "*"}

	res := {"msg": "Role can run commands in pods", "path": ["rules", i]}
}
