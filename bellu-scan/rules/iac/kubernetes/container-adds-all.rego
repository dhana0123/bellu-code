# METADATA
# title: "Container adds the ALL capability"
# custom:
#   id: iac.k8s.container-adds-all
#   severity: high
#   description: "Container adds the ALL capability. The capability widens what a process in the container can do on the host."
#   resolution: "Remove ALL from securityContext.capabilities.add."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
package bellu.iac.k8s.container_adds_all
import rego.v1

deny contains res if {
	some i, ps in input.pod_specs
	some kind in ["containers", "initContainers"]
	some j, c in object.get(ps.spec, kind, [])
	sc := object.get(c, "securityContext", {})
	some a in object.get(object.get(sc, "capabilities", {}), "add", [])
	upper(a) == "ALL"
	res := {
		"msg": sprintf("container %s: Container adds the ALL capability", [c.name]),
		"path": ["pod_specs", i, "spec", kind, j],
	}
}
