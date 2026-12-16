# METADATA
# title: "Knative container allows privilege escalation"
# custom:
#   id: iac.knative.privilege-escalation
#   severity: medium
#   description: "A container sets `allowPrivilegeEscalation` to true. A process can gain more privileges than its parent, for example through a setuid binary."
#   resolution: "Set `allowPrivilegeEscalation` to false."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [knative]
#   compliance: ["NIST-800-53:AC-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.knative.privilege_escalation
import rego.v1

deny contains res if {
	some c in input.knative_containers
	c.container.securityContext.allowPrivilegeEscalation == true
	res := {
		"msg": "a container allows privilege escalation",
		"path": array.concat(c.at, ["securityContext", "allowPrivilegeEscalation"]),
	}
}
