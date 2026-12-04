# METADATA
# title: "Container keeps stdin open"
# custom:
#   id: iac.k8s.container-stdin-open
#   severity: low
#   description: "Container keeps stdin open. An attached terminal can interact with the process."
#   resolution: "Remove stdin."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
package bellu.iac.k8s.container_stdin_open
import rego.v1

deny contains res if {
	some i, ps in input.pod_specs
	some kind in ["containers", "initContainers"]
	some j, c in object.get(ps.spec, kind, [])
	sc := object.get(c, "securityContext", {})
	c.stdin == true
	res := {
		"msg": sprintf("container %s: Container keeps stdin open", [c.name]),
		"path": ["pod_specs", i, "spec", kind, j],
	}
}
