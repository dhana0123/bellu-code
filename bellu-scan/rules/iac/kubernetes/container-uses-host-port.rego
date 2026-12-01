# METADATA
# title: "Container binds a host port"
# custom:
#   id: iac.k8s.container-uses-host-port
#   severity: medium
#   description: "Container binds a host port. The pod is tied to one node and exposes a node port."
#   resolution: "Use a Service instead of hostPort."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
package bellu.iac.k8s.container_uses_host_port
import rego.v1

deny contains res if {
	some i, ps in input.pod_specs
	some kind in ["containers", "initContainers"]
	some j, c in object.get(ps.spec, kind, [])
	sc := object.get(c, "securityContext", {})
	some p in object.get(c, "ports", [])
	p.hostPort
	res := {
		"msg": sprintf("container %s: Container binds a host port", [c.name]),
		"path": ["pod_specs", i, "spec", kind, j],
	}
}
