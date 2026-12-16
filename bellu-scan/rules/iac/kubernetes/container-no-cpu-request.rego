# METADATA
# title: "Container sets no requests cpu"
# custom:
#   id: iac.k8s.container-no-cpu-request
#   severity: low
#   description: "Container sets no requests cpu. Without it one container can starve others or be scheduled badly."
#   resolution: "Set resources.requests.cpu."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
package bellu.iac.k8s.container_no_cpu_request
import rego.v1

deny contains res if {
	some i, ps in input.pod_specs
	some kind in ["containers", "initContainers"]
	some j, c in object.get(ps.spec, kind, [])
	sc := object.get(c, "securityContext", {})
	object.get(object.get(object.get(c, "resources", {}), "requests", {}), "cpu", null) == null
	res := {
		"msg": sprintf("container %s: Container sets no requests cpu", [c.name]),
		"path": ["pod_specs", i, "spec", kind, j],
	}
}
