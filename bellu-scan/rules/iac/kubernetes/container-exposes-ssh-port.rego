# METADATA
# title: "Container exposes port 22"
# custom:
#   id: iac.k8s.container-exposes-ssh-port
#   severity: medium
#   description: "Container exposes port 22. An SSH daemon in a container adds a login path."
#   resolution: "Remove the SSH port."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "SOC2:CC6.6"]
package bellu.iac.k8s.container_exposes_ssh_port
import rego.v1

deny contains res if {
	some i, ps in input.pod_specs
	some kind in ["containers", "initContainers"]
	some j, c in object.get(ps.spec, kind, [])
	sc := object.get(c, "securityContext", {})
	some p in object.get(c, "ports", [])
	p.containerPort == 22
	res := {
		"msg": sprintf("container %s: Container exposes port 22", [c.name]),
		"path": ["pod_specs", i, "spec", kind, j],
	}
}
