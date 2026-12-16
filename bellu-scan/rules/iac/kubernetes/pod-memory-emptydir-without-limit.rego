# METADATA
# title: "Pod uses a memory-backed emptyDir without a size limit"
# custom:
#   id: iac.k8s.pod-memory-emptydir-without-limit
#   severity: low
#   description: "Pod uses a memory-backed emptyDir without a size limit. The volume can use all node memory."
#   resolution: "Set sizeLimit."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
#   compliance: ["NIST-800-53:SC-6", "SOC2:A1.1"]
package bellu.iac.k8s.pod_memory_emptydir_without_limit
import rego.v1

deny contains res if {
	some i, ps in input.pod_specs
	spec := ps.spec
	some v in object.get(spec, "volumes", [])
	v.emptyDir.medium == "Memory"
	not v.emptyDir.sizeLimit
	res := {"msg": "Pod uses a memory-backed emptyDir without a size limit", "path": ["pod_specs", i, "spec"]}
}
