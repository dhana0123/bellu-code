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
package bellu.iac.k8s.networkpolicy_allows_all_ingress
import rego.v1

deny contains res if {
	input.kind in {"NetworkPolicy"}
	some rule in input.spec.ingress
	count(rule) == 0
	res := {"msg": "Network policy allows all ingress", "path": ["spec", "ingress"]}
}
