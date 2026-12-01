# METADATA
# title: "Pod security policy allows privileged containers"
# custom:
#   id: iac.k8s.psp-allows-privileged
#   severity: high
#   description: "Pod security policy allows privileged containers. Privileged containers have host-level access."
#   resolution: "Set privileged to false."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
package bellu.iac.k8s.psp_allows_privileged
import rego.v1

deny contains res if {
	input.kind in {"PodSecurityPolicy"}
	input.spec.privileged == true
	res := {"msg": "Pod security policy allows privileged containers", "path": ["spec", "privileged"]}
}
