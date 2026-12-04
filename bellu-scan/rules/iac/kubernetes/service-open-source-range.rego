# METADATA
# title: "Load balancer accepts traffic from any address"
# custom:
#   id: iac.k8s.service-open-source-range
#   severity: high
#   description: "Load balancer accepts traffic from any address. Anyone on the internet can connect."
#   resolution: "Restrict loadBalancerSourceRanges."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "SOC2:CC6.6"]
package bellu.iac.k8s.service_open_source_range
import rego.v1

deny contains res if {
	input.kind in {"Service"}
	"0.0.0.0/0" in input.spec.loadBalancerSourceRanges
	res := {"msg": "Load balancer accepts traffic from any address", "path": ["spec", "loadBalancerSourceRanges"]}
}
