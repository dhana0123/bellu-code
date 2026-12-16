# METADATA
# title: "SNS topic is not encrypted"
# custom:
#   id: iac.aws.sns-topic-unencrypted
#   severity: medium
#   description: "SNS topic is not encrypted. Messages are stored unencrypted."
#   resolution: "Set kms_master_key_id."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:SC-12", "NIST-800-53:SC-28", "PCI-DSS:3.5", "SOC2:CC6.1"]
package bellu.iac.aws.sns_topic_unencrypted
import rego.v1

deny contains res if {
	input.type == "aws_sns_topic"
	vals := [v |
		c1 := input.attributes["kms_master_key_id"]
		v := c1
		v != null
	]
	not input.unknown_keys["kms_master_key_id"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "SNS topic is not encrypted"])}
}
