# METADATA
# title: "Secret is not immutable"
# custom:
#   id: iac.k8s.secret-not-immutable
#   severity: info
#   description: "Secret is not immutable. A mutable Secret can be changed after rollout."
#   resolution: "Set immutable: true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
#   compliance: ["NIST-800-53:IA-2", "NIST-800-53:IA-5", "PCI-DSS:8.3", "SOC2:CC6.1"]
package bellu.iac.k8s.secret_not_immutable
import rego.v1

deny contains res if {
	input.kind in {"Secret"}
	object.get(input, "immutable", false) != true
	res := {"msg": "Secret is not immutable", "path": []}
}
