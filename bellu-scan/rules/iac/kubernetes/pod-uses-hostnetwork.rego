# METADATA
# title: "Pod shares the host network"
# custom:
#   id: iac.k8s.pod-uses-hostnetwork
#   severity: high
#   description: "Pod shares the host network. The pod can see or reach host or neighbor processes."
#   resolution: "Remove hostNetwork."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
package bellu.iac.k8s.pod_uses_hostnetwork
import rego.v1

deny contains res if {
	some i, ps in input.pod_specs
	spec := ps.spec
	spec.hostNetwork == true
	res := {"msg": "Pod shares the host network", "path": ["pod_specs", i, "spec"]}
}
