# METADATA
# title: "Container adds capabilities beyond NET_BIND_SERVICE"
# custom:
#   id: iac.k8s.container-adds-extra-capabilities
#   severity: medium
#   description: "Container adds capabilities beyond NET_BIND_SERVICE. Each added capability widens the attack surface."
#   resolution: "Add only NET_BIND_SERVICE, or nothing."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
package bellu.iac.k8s.container_adds_extra_capabilities
import rego.v1

deny contains res if {
	some i, ps in input.pod_specs
	some kind in ["containers", "initContainers"]
	some j, c in object.get(ps.spec, kind, [])
	sc := object.get(c, "securityContext", {})
	some a in object.get(object.get(sc, "capabilities", {}), "add", [])
	upper(a) != "NET_BIND_SERVICE"
	res := {
		"msg": sprintf("container %s: Container adds capabilities beyond NET_BIND_SERVICE", [c.name]),
		"path": ["pod_specs", i, "spec", kind, j],
	}
}
