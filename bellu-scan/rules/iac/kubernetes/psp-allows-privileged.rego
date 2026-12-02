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
#   compliance: ["NIST-800-53:AC-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.k8s.psp_allows_privileged
import rego.v1

deny contains res if {
	input.kind in {"PodSecurityPolicy"}
	input.spec.privileged == true
	res := {"msg": "Pod security policy allows privileged containers", "path": ["spec", "privileged"]}
}
