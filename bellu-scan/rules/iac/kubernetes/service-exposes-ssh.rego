# METADATA
# title: "Service exposes port 22"
# custom:
#   id: iac.k8s.service-exposes-ssh
#   severity: medium
#   description: "Service exposes port 22. An SSH daemon in a pod adds a login path."
#   resolution: "Remove the SSH port."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
package bellu.iac.k8s.service_exposes_ssh
import rego.v1

deny contains res if {
	input.kind in {"Service"}
	some p in input.spec.ports
	p.port == 22
	res := {"msg": "Service exposes port 22", "path": ["spec", "ports"]}
}
