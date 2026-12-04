# METADATA
# title: "Pod has a zero termination grace period"
# custom:
#   id: iac.k8s.pod-zero-grace-period
#   severity: low
#   description: "Pod has a zero termination grace period. Processes are killed without cleanup."
#   resolution: "Use a grace period above zero."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
package bellu.iac.k8s.pod_zero_grace_period
import rego.v1

deny contains res if {
	some i, ps in input.pod_specs
	spec := ps.spec
	spec.terminationGracePeriodSeconds == 0
	res := {"msg": "Pod has a zero termination grace period", "path": ["pod_specs", i, "spec"]}
}
