# METADATA
# title: "Role can use the node proxy"
# custom:
#   id: iac.k8s.rbac-nodes-proxy
#   severity: high
#   description: "Role can use the node proxy. The node proxy reaches the kubelet API."
#   resolution: "Remove nodes/proxy."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
package bellu.iac.k8s.rbac_nodes_proxy
import rego.v1

deny contains res if {
	input.kind in {"Role", "ClusterRole"}
	some i, r in input.rules
	some x_resources in r.resources
	x_resources in {"nodes/proxy"}

	res := {"msg": "Role can use the node proxy", "path": ["rules", i]}
}
