# METADATA
# title: "Pod runs as UID 0"
# custom:
#   id: iac.k8s.pod-runs-as-uid-zero
#   severity: high
#   description: "Pod runs as UID 0. A container breakout gives root on the host."
#   resolution: "Set securityContext.runAsUser to a non-zero UID."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
package bellu.iac.k8s.pod_runs_as_uid_zero
import rego.v1

deny contains res if {
	some i, ps in input.pod_specs
	spec := ps.spec
	spec.securityContext.runAsUser == 0
	res := {"msg": "Pod runs as UID 0", "path": ["pod_specs", i, "spec"]}
}
