# METADATA
# title: "Role can change admission webhooks"
# custom:
#   id: iac.k8s.rbac-edits-webhook-configs
#   severity: high
#   description: "Role can change admission webhooks. Webhooks can read or alter every API request."
#   resolution: "Limit webhook changes to administrators."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
#   compliance: ["CIS:K8S-5.1.12", "NIST-800-53:AC-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.k8s.rbac_edits_webhook_configs
import rego.v1

deny contains res if {
	input.kind in {"Role", "ClusterRole"}
	some i, r in input.rules
	some x_resources in r.resources
	x_resources in {"mutatingwebhookconfigurations", "validatingwebhookconfigurations"}
	some x_verbs in r.verbs
	x_verbs in {"create", "update", "patch", "*"}

	res := {"msg": "Role can change admission webhooks", "path": ["rules", i]}
}
