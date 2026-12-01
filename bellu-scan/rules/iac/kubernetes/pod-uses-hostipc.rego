# METADATA
# title: "Pod shares the host IPC namespace"
# custom:
#   id: iac.k8s.pod-uses-hostipc
#   severity: high
#   description: "Pod shares the host IPC namespace. The pod can see or reach host or neighbor processes."
#   resolution: "Remove hostIPC."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
package bellu.iac.k8s.pod_uses_hostipc
import rego.v1

deny contains res if {
	some i, ps in input.pod_specs
	spec := ps.spec
	spec.hostIPC == true
	res := {"msg": "Pod shares the host IPC namespace", "path": ["pod_specs", i, "spec"]}
}
