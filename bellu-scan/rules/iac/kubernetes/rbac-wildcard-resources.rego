# METADATA
# title: "Role grants access to all resources"
# custom:
#   id: iac.k8s.rbac-wildcard-resources
#   severity: high
#   description: "Role grants access to all resources. The subject can reach every resource type."
#   resolution: "List the resources needed."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
package bellu.iac.k8s.rbac_wildcard_resources
import rego.v1

deny contains res if {
	input.kind in {"Role", "ClusterRole"}
	some i, r in input.rules
	"*" in r.resources
	res := {"msg": "Role grants access to all resources", "path": ["rules", i]}
}
