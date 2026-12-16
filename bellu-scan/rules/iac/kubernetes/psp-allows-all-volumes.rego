# METADATA
# title: "Pod security policy allows every volume type"
# custom:
#   id: iac.k8s.psp-allows-all-volumes
#   severity: medium
#   description: "Pod security policy allows every volume type. Pods can mount host paths."
#   resolution: "List the allowed volume types."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
package bellu.iac.k8s.psp_allows_all_volumes
import rego.v1

deny contains res if {
	input.kind in {"PodSecurityPolicy"}
	"*" in input.spec.volumes
	res := {"msg": "Pod security policy allows every volume type", "path": ["spec", "volumes"]}
}
