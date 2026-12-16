# METADATA
# title: "Compose service runs privileged"
# custom:
#   id: iac.compose.privileged
#   severity: high
#   description: "A service sets `privileged: true`. The container gets every device and capability of the host and can escape to it."
#   resolution: "Remove `privileged` and add only the capabilities the service needs with `cap_add`."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [docker-compose]
#   compliance: ["NIST-800-53:AC-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.compose.privileged
import rego.v1

deny contains res if {
	some name, svc in input.services
	svc.privileged == true
	res := {
		"msg": sprintf("service %s runs privileged", [name]),
		"path": ["services", name, "privileged"],
	}
}
