# METADATA
# title: "Container has no securityContext"
# custom:
#   id: iac.k8s.container-no-security-context
#   severity: low
#   description: "Container has no securityContext. No hardening is applied."
#   resolution: "Add a securityContext."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
package bellu.iac.k8s.container_no_security_context
import rego.v1

deny contains res if {
	some i, ps in input.pod_specs
	some kind in ["containers", "initContainers"]
	some j, c in object.get(ps.spec, kind, [])
	sc := object.get(c, "securityContext", {})
	not c.securityContext
	res := {
		"msg": sprintf("container %s: Container has no securityContext", [c.name]),
		"path": ["pod_specs", i, "spec", kind, j],
	}
}
