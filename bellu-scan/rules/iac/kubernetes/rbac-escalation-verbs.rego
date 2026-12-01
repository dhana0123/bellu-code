# METADATA
# title: "Role can escalate, bind or impersonate"
# custom:
#   id: iac.k8s.rbac-escalation-verbs
#   severity: high
#   description: "Role can escalate, bind or impersonate. These verbs bypass RBAC limits."
#   resolution: "Remove escalate, bind and impersonate."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
package bellu.iac.k8s.rbac_escalation_verbs
import rego.v1

deny contains res if {
	input.kind in {"Role", "ClusterRole"}
	some i, r in input.rules
	some x_verbs in r.verbs
	x_verbs in {"escalate", "bind", "impersonate"}

	res := {"msg": "Role can escalate, bind or impersonate", "path": ["rules", i]}
}
