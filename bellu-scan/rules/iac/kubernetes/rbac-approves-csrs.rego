# METADATA
# title: "Role can approve certificate requests"
# custom:
#   id: iac.k8s.rbac-approves-csrs
#   severity: high
#   description: "Role can approve certificate requests. Approved certificates can authenticate as other identities."
#   resolution: "Limit approval to administrators."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
#   compliance: ["NIST-800-53:AC-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.k8s.rbac_approves_csrs
import rego.v1

deny contains res if {
	input.kind in {"Role", "ClusterRole"}
	some i, r in input.rules
	some x_resources in r.resources
	x_resources in {"certificatesigningrequests/approval"}

	res := {"msg": "Role can approve certificate requests", "path": ["rules", i]}
}
