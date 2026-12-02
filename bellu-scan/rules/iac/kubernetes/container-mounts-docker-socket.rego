# METADATA
# title: "Container mounts the Docker socket"
# custom:
#   id: iac.k8s.container-mounts-docker-socket
#   severity: high
#   description: "Container mounts the Docker socket. Access to the socket is root access on the host."
#   resolution: "Do not mount the socket."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
#   compliance: ["NIST-800-53:AC-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.k8s.container_mounts_docker_socket
import rego.v1

deny contains res if {
	some i, ps in input.pod_specs
	some kind in ["containers", "initContainers"]
	some j, c in object.get(ps.spec, kind, [])
	sc := object.get(c, "securityContext", {})
	some m in object.get(c, "volumeMounts", [])
	contains(m.mountPath, "docker.sock")
	res := {
		"msg": sprintf("container %s: Container mounts the Docker socket", [c.name]),
		"path": ["pod_specs", i, "spec", kind, j],
	}
}
