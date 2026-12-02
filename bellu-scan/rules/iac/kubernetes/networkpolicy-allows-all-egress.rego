# METADATA
# title: "Network policy allows all egress"
# custom:
#   id: iac.k8s.networkpolicy-allows-all-egress
#   severity: low
#   description: "Network policy allows all egress. The selected pods can reach any destination."
#   resolution: "List the allowed destinations."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
#   compliance: ["CIS:K8S-5.3.2", "NIST-800-53:AC-4", "NIST-800-53:CM-6", "NIST-800-53:CM-7", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "PCI-DSS:2.2", "SOC2:CC6.6", "SOC2:CC7.1"]
package bellu.iac.k8s.networkpolicy_allows_all_egress
import rego.v1

deny contains res if {
	input.kind in {"NetworkPolicy"}
	some rule in input.spec.egress
	count(rule) == 0
	res := {"msg": "Network policy allows all egress", "path": ["spec", "egress"]}
}
