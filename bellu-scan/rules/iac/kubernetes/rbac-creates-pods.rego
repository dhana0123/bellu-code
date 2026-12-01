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
