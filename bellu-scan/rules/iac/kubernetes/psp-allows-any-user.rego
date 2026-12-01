# METADATA
# title: "Pod security policy allows any user"
# custom:
#   id: iac.k8s.psp-allows-any-user
#   severity: high
#   description: "Pod security policy allows any user. Containers can run as root."
#   resolution: "Use MustRunAsNonRoot."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
package bellu.iac.k8s.psp_allows_any_user
import rego.v1

deny contains res if {
	input.kind in {"PodSecurityPolicy"}
	input.spec.runAsUser.rule == "RunAsAny"
	res := {"msg": "Pod security policy allows any user", "path": ["spec", "runAsUser"]}
}
