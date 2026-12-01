# METADATA
# title: "Role can list or watch secrets"
# custom:
#   id: iac.k8s.rbac-lists-secrets
#   severity: medium
#   description: "Role can list or watch secrets. Listing returns every secret value in scope."
#   resolution: "Avoid list and watch on secrets."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
package bellu.iac.k8s.rbac_lists_secrets
import rego.v1

deny contains res if {
	input.kind in {"Role", "ClusterRole"}
	some i, r in input.rules
	some x_resources in r.resources
	x_resources in {"secrets", "*"}
	some x_verbs in r.verbs
	x_verbs in {"list", "watch", "*"}

	res := {"msg": "Role can list or watch secrets", "path": ["rules", i]}
}
