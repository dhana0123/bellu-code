# METADATA
# title: "Container mount propagates to the host"
# custom:
#   id: iac.k8s.container-bidirectional-mount-propagation
#   severity: high
#   description: "Container mount propagates to the host. Mounts made in the container appear on the host."
#   resolution: "Use HostToContainer or None."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
#   compliance: ["NIST-800-53:AC-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.k8s.container_bidirectional_mount_propagation
import rego.v1

deny contains res if {
	some i, ps in input.pod_specs
	some kind in ["containers", "initContainers"]
	some j, c in object.get(ps.spec, kind, [])
	sc := object.get(c, "securityContext", {})
	some m in object.get(c, "volumeMounts", [])
	m.mountPropagation == "Bidirectional"
	res := {
		"msg": sprintf("container %s: Container mount propagates to the host", [c.name]),
		"path": ["pod_specs", i, "spec", kind, j],
	}
}
