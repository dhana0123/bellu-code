# METADATA
# title: "Load balancer has no source ranges"
# custom:
#   id: iac.k8s.service-no-source-ranges
#   severity: medium
#   description: "Load balancer has no source ranges. Any address can connect."
#   resolution: "Set loadBalancerSourceRanges."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "SOC2:CC6.6"]
package bellu.iac.k8s.service_no_source_ranges
import rego.v1

deny contains res if {
	input.kind in {"Service"}
	input.spec.type == "LoadBalancer"
	count(object.get(input.spec, "loadBalancerSourceRanges", [])) == 0
	res := {"msg": "Load balancer has no source ranges", "path": ["spec"]}
}
