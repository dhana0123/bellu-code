# METADATA
# title: "Container has no readiness probe"
# custom:
#   id: iac.k8s.container-no-readiness-probe
#   severity: low
#   description: "Container has no readiness probe. Traffic reaches pods that are not ready."
#   resolution: "Add a readinessProbe."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
package bellu.iac.k8s.container_no_readiness_probe
import rego.v1

deny contains res if {
	some i, ps in input.pod_specs
	some kind in ["containers"]
	some j, c in object.get(ps.spec, kind, [])
	sc := object.get(c, "securityContext", {})
	not c.readinessProbe
	res := {
		"msg": sprintf("container %s: Container has no readiness probe", [c.name]),
		"path": ["pod_specs", i, "spec", kind, j],
	}
}
