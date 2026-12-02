# METADATA
# title: "Container sets no limits cpu"
# custom:
#   id: iac.k8s.container-no-cpu-limit
#   severity: low
#   description: "Container sets no limits cpu. Without it one container can starve others or be scheduled badly."
#   resolution: "Set resources.limits.cpu."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
#   compliance: ["NIST-800-53:SC-6", "SOC2:A1.1"]
package bellu.iac.k8s.container_no_cpu_limit
import rego.v1

deny contains res if {
	some i, ps in input.pod_specs
	some kind in ["containers", "initContainers"]
	some j, c in object.get(ps.spec, kind, [])
	sc := object.get(c, "securityContext", {})
	object.get(object.get(object.get(c, "resources", {}), "limits", {}), "cpu", null) == null
	res := {
		"msg": sprintf("container %s: Container sets no limits cpu", [c.name]),
		"path": ["pod_specs", i, "spec", kind, j],
	}
}
