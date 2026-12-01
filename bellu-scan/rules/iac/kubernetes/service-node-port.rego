# METADATA
# title: "Service opens a node port"
# custom:
#   id: iac.k8s.service-node-port
#   severity: low
#   description: "Service opens a node port. The port is reachable on every node."
#   resolution: "Use ClusterIP and an Ingress."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
package bellu.iac.k8s.service_node_port
import rego.v1

deny contains res if {
	input.kind in {"Service"}
	input.spec.type == "NodePort"
	res := {"msg": "Service opens a node port", "path": ["spec", "type"]}
}
