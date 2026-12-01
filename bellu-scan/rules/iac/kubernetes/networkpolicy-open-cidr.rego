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
package bellu.iac.k8s.networkpolicy_open_cidr
import rego.v1

deny contains res if {
	input.kind in {"NetworkPolicy"}
	some rule in input.spec.ingress
	some f in rule.from
	f.ipBlock.cidr == "0.0.0.0/0"
	res := {"msg": "Network policy allows any IPv4 address", "path": ["spec", "ingress"]}
}
