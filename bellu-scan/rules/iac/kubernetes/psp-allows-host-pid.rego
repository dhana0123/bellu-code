# METADATA
# title: "Pod security policy allows the host PID namespace"
# custom:
#   id: iac.k8s.psp-allows-host-pid
#   severity: high
#   description: "Pod security policy allows the host PID namespace. Pods can see host processes."
#   resolution: "Set hostPID to false."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
package bellu.iac.k8s.psp_allows_host_pid
import rego.v1

deny contains res if {
	input.kind in {"PodSecurityPolicy"}
	input.spec.hostPID == true
	res := {"msg": "Pod security policy allows the host PID namespace", "path": ["spec", "hostPID"]}
}
