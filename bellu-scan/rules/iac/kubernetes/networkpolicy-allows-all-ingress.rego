# METADATA
# title: "Network policy allows all ingress"
# custom:
#   id: iac.k8s.networkpolicy-allows-all-ingress
#   severity: medium
#   description: "Network policy allows all ingress. Every source can reach the selected pods."
#   resolution: "List the allowed sources."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
#   compliance: ["CIS:K8S-5.3.2", "NIST-800-53:AC-4", "NIST-800-53:CM-6", "NIST-800-53:CM-7", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "PCI-DSS:2.2", "SOC2:CC6.6", "SOC2:CC7.1"]
package bellu.iac.k8s.networkpolicy_allows_all_ingress
import rego.v1

deny contains res if {
	input.kind in {"NetworkPolicy"}
	some rule in input.spec.ingress
	count(rule) == 0
	res := {"msg": "Network policy allows all ingress", "path": ["spec", "ingress"]}
}
