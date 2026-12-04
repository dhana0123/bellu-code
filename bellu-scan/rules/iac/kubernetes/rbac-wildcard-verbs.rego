# METADATA
# title: "Role grants all verbs"
# custom:
#   id: iac.k8s.rbac-wildcard-verbs
#   severity: high
#   description: "Role grants all verbs. The subject can do anything to the listed resources."
#   resolution: "List the verbs needed."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
#   compliance: ["CIS:K8S-5.1.3", "NIST-800-53:AC-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.k8s.rbac_wildcard_verbs
import rego.v1

deny contains res if {
	input.kind in {"Role", "ClusterRole"}
	some i, r in input.rules
	"*" in r.verbs
	res := {"msg": "Role grants all verbs", "path": ["rules", i]}
}
