# METADATA
# title: "Role grants access to all API groups"
# custom:
#   id: iac.k8s.rbac-wildcard-api-groups
#   severity: medium
#   description: "Role grants access to all API groups. The role also covers future API groups."
#   resolution: "List the groups needed."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
#   compliance: ["CIS:K8S-5.1.3", "NIST-800-53:AC-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.k8s.rbac_wildcard_api_groups
import rego.v1

deny contains res if {
	input.kind in {"Role", "ClusterRole"}
	some i, r in input.rules
	"*" in r.apiGroups
	res := {"msg": "Role grants access to all API groups", "path": ["rules", i]}
}
