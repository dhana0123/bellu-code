# METADATA
# title: "VOLUME exposes the Docker socket"
# custom:
#   id: iac.docker.docker-socket-volume
#   severity: high
#   description: "VOLUME exposes the Docker socket. Access to the socket is root access on the host."
#   resolution: "Do not mount the Docker socket into containers."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [dockerfile]
#   compliance: ["NIST-800-53:AC-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.docker.docker_socket_volume
import rego.v1

deny contains res if {
	some si, st in input.stages
	some ci, c in st.commands
	c.cmd == "VOLUME"
	some v in c.value
	contains(v, "docker.sock")
	res := {"msg": "VOLUME names the Docker socket", "path": ["stages", si, "commands", ci]}
}
