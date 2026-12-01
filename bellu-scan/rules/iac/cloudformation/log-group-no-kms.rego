# METADATA
# title: "CloudWatch log group is not encrypted with KMS"
# custom:
#   id: iac.cfn.log-group-no-kms
#   severity: low
#   description: "CloudWatch log group is not encrypted with KMS. Log data is stored without a customer managed key."
#   resolution: "Set KmsKeyId."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
package bellu.iac.cfn.log_group_no_kms
import rego.v1

deny contains res if {
	input.type == "AWS::Logs::LogGroup"
	vals := [v |
		c1 := input.attributes["KmsKeyId"]
		v := c1
		v != null
	]
	not input.unknown_keys["KmsKeyId"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "CloudWatch log group is not encrypted with KMS"])}
}
