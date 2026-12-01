# METADATA
# title: "Role can create persistent volumes"
# custom:
#   id: iac.k8s.rbac-creates-persistent-volumes
#   severity: medium
#   description: "Role can create persistent volumes. A hostPath volume can expose node files."
#   resolution: "Limit volume creation to administrators."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
package bellu.iac.k8s.rbac_creates_persistent_volumes
import rego.v1

deny contains res if {
	input.kind in {"Role", "ClusterRole"}
	some i, r in input.rules
	some x_resources in r.resources
	x_resources in {"persistentvolumes"}
	some x_verbs in r.verbs
	x_verbs in {"create", "*"}

	res := {"msg": "Role can create persistent volumes", "path": ["rules", i]}
}
