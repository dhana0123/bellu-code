# METADATA
# title: "SNS subscription uses plain HTTP"
# custom:
#   id: iac.aws.sns-subscription-http
#   severity: medium
#   description: "SNS subscription uses plain HTTP. Messages travel unencrypted."
#   resolution: "Use the https protocol."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:SC-13", "NIST-800-53:SC-8", "PCI-DSS:4.2", "SOC2:CC6.7"]
package bellu.iac.aws.sns_subscription_http
import rego.v1

deny contains res if {
	input.type == "aws_sns_topic_subscription"
	vals := [v |
		c1 := input.attributes["protocol"]
		v := c1
		v != null
	]
	some v in vals
	v in {"http"}
	res := {"msg": sprintf("%s: %s", [input.address, "SNS subscription uses plain HTTP"])}
}
