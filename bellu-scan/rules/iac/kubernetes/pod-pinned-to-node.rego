# METADATA
# title: "Pod is pinned with nodeName"
# custom:
#   id: iac.k8s.pod-pinned-to-node
#   severity: low
#   description: "Pod is pinned with nodeName. Scheduling checks are skipped."
#   resolution: "Use nodeSelector or affinity."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
package bellu.iac.k8s.pod_pinned_to_node
import rego.v1

deny contains res if {
	some i, ps in input.pod_specs
	spec := ps.spec
	spec.nodeName
	res := {"msg": "Pod is pinned with nodeName", "path": ["pod_specs", i, "spec"]}
}
