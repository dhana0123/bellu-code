# METADATA
# title: "Pub/Sub subscription IAM member grants access to everyone"
# custom:
#   id: iac.gcp.pubsub-subscription-iam-member-public
#   severity: high
#   description: "Pub/Sub subscription IAM member grants access to everyone. allUsers and allAuthenticatedUsers include anyone on the internet."
#   resolution: "Name a specific identity."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AC-3", "NIST-800-53:AC-4", "NIST-800-53:AC-6", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3", "SOC2:CC6.6"]
package bellu.iac.gcp.pubsub_subscription_iam_member_public
import rego.v1

deny contains res if {
	input.type == "google_pubsub_subscription_iam_member"
	vals := [v |
		c1 := input.attributes["member"]
		v := c1
		v != null
	]
	some v in vals
	v in {"allUsers", "allAuthenticatedUsers"}
	res := {"msg": sprintf("%s: %s", [input.address, "Pub/Sub subscription IAM member grants access to everyone"])}
}
