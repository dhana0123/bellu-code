# METADATA
# title: "Ingress has no TLS"
# custom:
#   id: iac.k8s.ingress-no-tls
#   severity: medium
#   description: "Ingress has no TLS. Traffic is not encrypted."
#   resolution: "Add spec.tls."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:SC-13", "NIST-800-53:SC-7", "NIST-800-53:SC-8", "PCI-DSS:1.3", "PCI-DSS:1.4", "PCI-DSS:4.2", "SOC2:CC6.6", "SOC2:CC6.7"]
package bellu.iac.k8s.ingress_no_tls
import rego.v1

deny contains res if {
	input.kind in {"Ingress"}
	count(object.get(input.spec, "tls", [])) == 0
	res := {"msg": "Ingress has no TLS", "path": ["spec"]}
}
