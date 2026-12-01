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
package bellu.iac.k8s.service_open_source_range
import rego.v1

deny contains res if {
	input.kind in {"Service"}
	"0.0.0.0/0" in input.spec.loadBalancerSourceRanges
	res := {"msg": "Load balancer accepts traffic from any address", "path": ["spec", "loadBalancerSourceRanges"]}
}
