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
#   compliance: ["NIST-800-53:AU-12", "NIST-800-53:AU-2", "NIST-800-53:SC-12", "NIST-800-53:SC-28", "PCI-DSS:10.2", "PCI-DSS:3.5", "SOC2:CC6.1", "SOC2:CC7.2"]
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
