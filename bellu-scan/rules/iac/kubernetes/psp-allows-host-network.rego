# METADATA
# title: "Pod security policy allows the host network"
# custom:
#   id: iac.k8s.psp-allows-host-network
#   severity: high
#   description: "Pod security policy allows the host network. Pods can reach node-local services."
#   resolution: "Set hostNetwork to false."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "SOC2:CC6.6"]
package bellu.iac.k8s.psp_allows_host_network
import rego.v1

deny contains res if {
	input.kind in {"PodSecurityPolicy"}
	input.spec.hostNetwork == true
	res := {"msg": "Pod security policy allows the host network", "path": ["spec", "hostNetwork"]}
}
