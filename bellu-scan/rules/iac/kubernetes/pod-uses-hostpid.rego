# METADATA
# title: "Pod shares the host PID namespace"
# custom:
#   id: iac.k8s.pod-uses-hostpid
#   severity: high
#   description: "Pod shares the host PID namespace. The pod can see or reach host or neighbor processes."
#   resolution: "Remove hostPID."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
package bellu.iac.k8s.pod_uses_hostpid
import rego.v1

deny contains res if {
	some i, ps in input.pod_specs
	spec := ps.spec
	spec.hostPID == true
	res := {"msg": "Pod shares the host PID namespace", "path": ["pod_specs", i, "spec"]}
}
