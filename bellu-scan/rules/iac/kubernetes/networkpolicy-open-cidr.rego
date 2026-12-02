# METADATA
# title: "Network policy allows any IPv4 address"
# custom:
#   id: iac.k8s.networkpolicy-open-cidr
#   severity: high
#   description: "Network policy allows any IPv4 address. Anyone on the internet can reach the pods."
#   resolution: "Restrict the CIDR."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:CM-6", "NIST-800-53:CM-7", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "PCI-DSS:2.2", "SOC2:CC6.6", "SOC2:CC7.1"]
package bellu.iac.k8s.networkpolicy_open_cidr
import rego.v1

deny contains res if {
	input.kind in {"NetworkPolicy"}
	some rule in input.spec.ingress
	some f in rule.from
	f.ipBlock.cidr == "0.0.0.0/0"
	res := {"msg": "Network policy allows any IPv4 address", "path": ["spec", "ingress"]}
}
