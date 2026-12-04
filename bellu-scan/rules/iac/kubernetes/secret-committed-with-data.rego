# METADATA
# title: "Secret manifest holds data"
# custom:
#   id: iac.k8s.secret-committed-with-data
#   severity: medium
#   description: "Secret manifest holds data. Secret values in source control are exposed to everyone with access."
#   resolution: "Use an external secret store."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
#   compliance: ["NIST-800-53:IA-2", "NIST-800-53:IA-5", "NIST-800-53:SC-12", "NIST-800-53:SC-28", "PCI-DSS:3.5", "PCI-DSS:8.3", "SOC2:CC6.1"]
package bellu.iac.k8s.secret_committed_with_data
import rego.v1

deny contains res if {
	input.kind in {"Secret"}
	count(object.get(input, "data", {})) > 0
	res := {"msg": "Secret manifest holds data", "path": ["data"]}
}
