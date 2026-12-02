# METADATA
# title: "Secret holds a long-lived service account token"
# custom:
#   id: iac.k8s.secret-service-account-token
#   severity: medium
#   description: "Secret holds a long-lived service account token. Long-lived tokens never expire."
#   resolution: "Use the TokenRequest API."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
#   compliance: ["NIST-800-53:AC-6", "NIST-800-53:CM-7", "NIST-800-53:IA-2", "NIST-800-53:IA-5", "PCI-DSS:2.2", "PCI-DSS:7.2", "PCI-DSS:8.3", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.k8s.secret_service_account_token
import rego.v1

deny contains res if {
	input.kind in {"Secret"}
	input.type == "kubernetes.io/service-account-token"
	res := {"msg": "Secret holds a long-lived service account token", "path": ["type"]}
}
