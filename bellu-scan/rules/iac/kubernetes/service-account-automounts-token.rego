# METADATA
# title: "Service account mounts its token by default"
# custom:
#   id: iac.k8s.service-account-automounts-token
#   severity: medium
#   description: "Service account mounts its token by default. Every pod using the account gets an API credential."
#   resolution: "Set automountServiceAccountToken to false."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
#   compliance: ["CIS:K8S-5.1.6", "NIST-800-53:AC-6", "NIST-800-53:CM-7", "NIST-800-53:IA-2", "NIST-800-53:IA-5", "PCI-DSS:2.2", "PCI-DSS:7.2", "PCI-DSS:8.3", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.k8s.service_account_automounts_token
import rego.v1

deny contains res if {
	input.kind in {"ServiceAccount"}
	object.get(input, "automountServiceAccountToken", true) != false
	res := {"msg": "Service account mounts its token by default", "path": []}
}
