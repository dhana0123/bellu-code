# METADATA
# title: "Compose service mounts the Docker socket"
# custom:
#   id: iac.compose.docker-socket-mount
#   severity: high
#   description: "A service mounts the Docker socket. Anything that can write to the socket controls the host, so a flaw in the service gives root on the host."
#   resolution: "Remove the socket mount, or put a restricted socket proxy in front of the Docker API."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [docker-compose]
#   compliance: ["NIST-800-53:AC-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.compose.docker_socket_mount
import rego.v1

deny contains res if {
	some name, svc in input.services
	some i, v in object.get(svc, "volumes", [])
	socket_mount(v)
	res := {
		"msg": sprintf("service %s mounts the Docker socket", [name]),
		"path": ["services", name, "volumes", i],
	}
}

socket_mount(v) if {
	is_string(v)
	regex.match(`(^|:)/(var/)?run/docker\.sock(:|$)`, v)
}

socket_mount(v) if {
	is_object(v)
	src := object.get(v, "source", "")
	is_string(src)
	regex.match(`^/(var/)?run/docker\.sock$`, src)
}
