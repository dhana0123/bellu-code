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
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "SOC2:CC6.6"]
package bellu.iac.k8s.service_node_port
import rego.v1

deny contains res if {
	input.kind in {"Service"}
	input.spec.type == "NodePort"
	res := {"msg": "Service opens a node port", "path": ["spec", "type"]}
}
