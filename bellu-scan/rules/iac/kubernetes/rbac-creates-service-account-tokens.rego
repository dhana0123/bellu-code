# METADATA
# title: "Role can mint service account tokens"
# custom:
#   id: iac.k8s.rbac-creates-service-account-tokens
#   severity: medium
#   description: "Role can mint service account tokens. Tokens let the subject act as that account."
#   resolution: "Remove serviceaccounts/token."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
package bellu.iac.k8s.rbac_creates_service_account_tokens
import rego.v1

deny contains res if {
	input.kind in {"Role", "ClusterRole"}
	some i, r in input.rules
	some x_resources in r.resources
	x_resources in {"serviceaccounts/token"}
	some x_verbs in r.verbs
	x_verbs in {"create", "*"}

	res := {"msg": "Role can mint service account tokens", "path": ["rules", i]}
}
