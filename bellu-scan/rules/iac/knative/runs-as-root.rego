# METADATA
# title: "Knative container runs as root"
# custom:
#   id: iac.knative.runs-as-root
#   severity: medium
#   description: "A container sets `runAsUser: 0` or `runAsNonRoot: false`. A flaw in the service then gives root inside the container, which makes an escape easier."
#   resolution: "Set `runAsNonRoot: true` and a non-zero `runAsUser`."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [knative]
#   compliance: ["NIST-800-53:AC-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.knative.runs_as_root
import rego.v1

deny contains res if {
	some c in input.knative_containers
	c.container.securityContext.runAsUser == 0
	res := {
		"msg": "a container runs as user 0",
		"path": array.concat(c.at, ["securityContext", "runAsUser"]),
	}
}

deny contains res if {
	some c in input.knative_containers
	c.container.securityContext.runAsNonRoot == false
	res := {
		"msg": "a container allows running as root",
		"path": array.concat(c.at, ["securityContext", "runAsNonRoot"]),
	}
}
