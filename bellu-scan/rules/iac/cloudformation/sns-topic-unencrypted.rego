# METADATA
# title: "SNS topic is not encrypted with KMS"
# custom:
#   id: iac.cfn.sns-topic-unencrypted
#   severity: medium
#   description: "SNS topic is not encrypted with KMS. Messages are stored without a customer managed key."
#   resolution: "Set KmsMasterKeyId."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
package bellu.iac.cfn.sns_topic_unencrypted
import rego.v1

deny contains res if {
	input.type == "AWS::SNS::Topic"
	vals := [v |
		c1 := input.attributes["KmsMasterKeyId"]
		v := c1
		v != null
	]
	not input.unknown_keys["KmsMasterKeyId"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "SNS topic is not encrypted with KMS"])}
}
