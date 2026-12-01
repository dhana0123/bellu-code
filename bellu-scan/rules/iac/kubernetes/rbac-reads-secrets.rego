# METADATA
# title: "Role can read secrets"
# custom:
#   id: iac.k8s.rbac-reads-secrets
#   severity: medium
#   description: "Role can read secrets. Secrets hold credentials."
#   resolution: "Limit access to named secrets."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
package bellu.iac.k8s.rbac_reads_secrets
import rego.v1

deny contains res if {
	input.kind in {"Role", "ClusterRole"}
	some i, r in input.rules
	some x_resources in r.resources
	x_resources in {"secrets", "*"}
	some x_verbs in r.verbs
	x_verbs in {"get", "*"}

	res := {"msg": "Role can read secrets", "path": ["rules", i]}
}
