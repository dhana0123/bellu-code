# METADATA
# title: "Pod adds the root group"
# custom:
#   id: iac.k8s.pod-supplemental-group-root
#   severity: medium
#   description: "Pod adds the root group. The process gets root group access to files."
#   resolution: "Remove group 0."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
package bellu.iac.k8s.pod_supplemental_group_root
import rego.v1

deny contains res if {
	some i, ps in input.pod_specs
	spec := ps.spec
	0 in spec.securityContext.supplementalGroups
	res := {"msg": "Pod adds the root group", "path": ["pod_specs", i, "spec"]}
}
