# METADATA
# title: "Role can read secrets"
# custom:
#   id: iac.k8s.rbac-reads-secrets
#   severity: medium
#   description: "Role can read secrets. Secrets hold credentials."
#   resolution: "Limit access to named secrets."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
#   compliance: ["CIS:K8S-5.1.2", "NIST-800-53:AC-6", "NIST-800-53:CM-7", "NIST-800-53:IA-2", "NIST-800-53:IA-5", "PCI-DSS:2.2", "PCI-DSS:7.2", "PCI-DSS:8.3", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.k8s.rbac_reads_secrets
import rego.v1

deny contains res if {
	input.kind in {"Role", "ClusterRole"}
	some i, r in input.rules
	some x_resources in r.resources
	x_resources in {"secrets", "*"}
	some x_verbs in r.verbs
	x_verbs in {"get", "*"}

	res := {"msg": "Role can read secrets", "path": ["rules", i]}
}
