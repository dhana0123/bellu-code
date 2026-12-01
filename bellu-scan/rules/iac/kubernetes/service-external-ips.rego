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
package bellu.iac.k8s.service_external_ips
import rego.v1

deny contains res if {
	input.kind in {"Service"}
	count(object.get(input.spec, "externalIPs", [])) > 0
	res := {"msg": "Service sets external IPs", "path": ["spec", "externalIPs"]}
}
