# METADATA
# title: "Service sets external IPs"
# custom:
#   id: iac.k8s.service-external-ips
#   severity: medium
#   description: "Service sets external IPs. External IPs allow traffic hijacking."
#   resolution: "Remove externalIPs."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "SOC2:CC6.6"]
package bellu.iac.k8s.service_external_ips
import rego.v1

deny contains res if {
	input.kind in {"Service"}
	count(object.get(input.spec, "externalIPs", [])) > 0
	res := {"msg": "Service sets external IPs", "path": ["spec", "externalIPs"]}
}
