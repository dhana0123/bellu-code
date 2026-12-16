# METADATA
# title: "Knative container runs privileged"
# custom:
#   id: iac.knative.privileged
#   severity: high
#   description: "A container sets `securityContext.privileged` to true. It gets every device and capability of the node."
#   resolution: "Remove `privileged`, or set it to false."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [knative]
#   compliance: ["NIST-800-53:AC-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.knative.privileged
import rego.v1

deny contains res if {
	some c in input.knative_containers
	c.container.securityContext.privileged == true
	res := {
		"msg": "a container runs privileged",
		"path": array.concat(c.at, ["securityContext", "privileged"]),
	}
}
