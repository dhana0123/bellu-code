# METADATA
# title: "Container runs with a UID below 10000"
# custom:
#   id: iac.k8s.container-low-uid
#   severity: low
#   description: "Container runs with a UID below 10000. Low UIDs often match host system users."
#   resolution: "Use a UID of 10000 or more."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
package bellu.iac.k8s.container_low_uid
import rego.v1

deny contains res if {
	some i, ps in input.pod_specs
	some kind in ["containers", "initContainers"]
	some j, c in object.get(ps.spec, kind, [])
	sc := object.get(c, "securityContext", {})
	is_number(sc.runAsUser)
	sc.runAsUser > 0
	sc.runAsUser < 10000
	res := {
		"msg": sprintf("container %s: Container runs with a UID below 10000", [c.name]),
		"path": ["pod_specs", i, "spec", kind, j],
	}
}
