# METADATA
# title: "CloudTrail logs do not use a customer managed key"
# custom:
#   id: iac.aws.cloudtrail-no-cmk
#   severity: medium
#   description: "CloudTrail logs do not use a customer managed key. Logs use a service key."
#   resolution: "Set kms_key_id."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["CIS:AWS-3.7", "NIST-800-53:SC-12", "NIST-800-53:SC-28", "PCI-DSS:3.5", "SOC2:CC6.1"]
package bellu.iac.aws.cloudtrail_no_cmk
import rego.v1

deny contains res if {
	input.type == "aws_cloudtrail"
	vals := [v |
		c1 := input.attributes["kms_key_id"]
		v := c1
		v != null
	]
	not input.unknown_keys["kms_key_id"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "CloudTrail logs do not use a customer managed key"])}
}
