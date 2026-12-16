# METADATA
# title: "Container sets no requests memory"
# custom:
#   id: iac.k8s.container-no-memory-request
#   severity: low
#   description: "Container sets no requests memory. Without it one container can starve others or be scheduled badly."
#   resolution: "Set resources.requests.memory."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
package bellu.iac.k8s.container_no_memory_request
import rego.v1

deny contains res if {
	some i, ps in input.pod_specs
	some kind in ["containers", "initContainers"]
	some j, c in object.get(ps.spec, kind, [])
	sc := object.get(c, "securityContext", {})
	object.get(object.get(object.get(c, "resources", {}), "requests", {}), "memory", null) == null
	res := {
		"msg": sprintf("container %s: Container sets no requests memory", [c.name]),
		"path": ["pod_specs", i, "spec", kind, j],
	}
}
