# METADATA
# title: "Compose service uses the host network"
# custom:
#   id: iac.compose.host-network
#   severity: medium
#   description: "A service sets `network_mode: host`. It shares the network stack of the host, so it can reach host-only services and is not isolated by the compose network."
#   resolution: "Use a compose network and publish only the ports that are needed."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [docker-compose]
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "SOC2:CC6.6"]
package bellu.iac.compose.host_network
import rego.v1

deny contains res if {
	some name, svc in input.services
	svc.network_mode == "host"
	res := {
		"msg": sprintf("service %s uses the host network", [name]),
		"path": ["services", name, "network_mode"],
	}
}
