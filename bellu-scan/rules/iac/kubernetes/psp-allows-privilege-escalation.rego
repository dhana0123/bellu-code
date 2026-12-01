# METADATA
# title: "Pod security policy allows privilege escalation"
# custom:
#   id: iac.k8s.psp-allows-privilege-escalation
#   severity: medium
#   description: "Pod security policy allows privilege escalation. Processes can gain more privileges."
#   resolution: "Set allowPrivilegeEscalation to false."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
package bellu.iac.k8s.psp_allows_privilege_escalation
import rego.v1

deny contains res if {
	input.kind in {"PodSecurityPolicy"}
	object.get(input.spec, "allowPrivilegeEscalation", true) != false
	res := {"msg": "Pod security policy allows privilege escalation", "path": ["spec"]}
}
