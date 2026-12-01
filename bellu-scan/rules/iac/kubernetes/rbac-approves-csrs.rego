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
package bellu.iac.k8s.rbac_approves_csrs
import rego.v1

deny contains res if {
	input.kind in {"Role", "ClusterRole"}
	some i, r in input.rules
	some x_resources in r.resources
	x_resources in {"certificatesigningrequests/approval"}

	res := {"msg": "Role can approve certificate requests", "path": ["rules", i]}
}
