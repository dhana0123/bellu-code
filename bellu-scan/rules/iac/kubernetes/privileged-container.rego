# METADATA
# title: Privileged container
# custom:
#   id: iac.k8s.privileged-container
#   severity: high
#   description: A container runs in privileged mode and has full access to the host.
#   resolution: Set securityContext.privileged to false or remove it.
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
package bellu.iac.k8s.privileged_container

import rego.v1

deny contains res if {
	some i, ps in input.pod_specs
	some kind in ["containers", "initContainers"]
	some j, c in object.get(ps.spec, kind, [])
	c.securityContext.privileged == true
	res := {
		"msg": sprintf("container %s runs privileged", [c.name]),
		"path": ["pod_specs", i, "spec", kind, j, "securityContext", "privileged"],
	}
}
