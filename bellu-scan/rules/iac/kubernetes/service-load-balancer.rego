# METADATA
# title: "Service is a public load balancer"
# custom:
#   id: iac.k8s.service-load-balancer
#   severity: low
#   description: "Service is a public load balancer. The service is reachable from outside the cluster."
#   resolution: "Use ClusterIP and an Ingress."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "SOC2:CC6.6"]
package bellu.iac.k8s.service_load_balancer
import rego.v1

deny contains res if {
	input.kind in {"Service"}
	input.spec.type == "LoadBalancer"
	res := {"msg": "Service is a public load balancer", "path": ["spec", "type"]}
}
