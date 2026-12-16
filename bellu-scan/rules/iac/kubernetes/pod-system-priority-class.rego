# METADATA
# title: "Pod uses a system priority class"
# custom:
#   id: iac.k8s.pod-system-priority-class
#   severity: medium
#   description: "Pod uses a system priority class. It can evict regular workloads."
#   resolution: "Use a custom priority class."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
package bellu.iac.k8s.pod_system_priority_class
import rego.v1

deny contains res if {
	some i, ps in input.pod_specs
	spec := ps.spec
	startswith(object.get(spec, "priorityClassName", ""), "system-")
	res := {"msg": "Pod uses a system priority class", "path": ["pod_specs", i, "spec"]}
}
