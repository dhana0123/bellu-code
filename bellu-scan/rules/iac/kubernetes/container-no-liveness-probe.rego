# METADATA
# title: "Container has no liveness probe"
# custom:
#   id: iac.k8s.container-no-liveness-probe
#   severity: low
#   description: "Container has no liveness probe. A hung process is not restarted."
#   resolution: "Add a livenessProbe."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
package bellu.iac.k8s.container_no_liveness_probe
import rego.v1

deny contains res if {
	some i, ps in input.pod_specs
	some kind in ["containers"]
	some j, c in object.get(ps.spec, kind, [])
	sc := object.get(c, "securityContext", {})
	not c.livenessProbe
	res := {
		"msg": sprintf("container %s: Container has no liveness probe", [c.name]),
		"path": ["pod_specs", i, "spec", kind, j],
	}
}
