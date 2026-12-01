# METADATA
# title: "Pod uses fsGroup 0"
# custom:
#   id: iac.k8s.pod-fsgroup-root
#   severity: medium
#   description: "Pod uses fsGroup 0. Volumes become group-owned by root."
#   resolution: "Use a non-zero fsGroup."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
package bellu.iac.k8s.pod_fsgroup_root
import rego.v1

deny contains res if {
	some i, ps in input.pod_specs
	spec := ps.spec
	spec.securityContext.fsGroup == 0
	res := {"msg": "Pod uses fsGroup 0", "path": ["pod_specs", i, "spec"]}
}
