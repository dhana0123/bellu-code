# METADATA
# title: "DynamoDB server-side encryption is disabled"
# custom:
#   id: iac.aws.dynamodb-sse-disabled
#   severity: medium
#   description: "DynamoDB server-side encryption is disabled. The table does not use a customer managed key."
#   resolution: "Set server_side_encryption.enabled = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:CM-6", "NIST-800-53:CM-7", "NIST-800-53:SC-12", "NIST-800-53:SC-28", "PCI-DSS:2.2", "PCI-DSS:3.5", "SOC2:CC6.1", "SOC2:CC7.1"]
package bellu.iac.aws.dynamodb_sse_disabled
import rego.v1

deny contains res if {
	input.type == "aws_dynamodb_table"
	vals := [v |
		c1 := input.attributes["server_side_encryption"]
		is_array(c1)
		some e2 in c1
		c3 := e2["enabled"]
		v := c3
		v != null
	]
	some v in vals
	v in {false}
	res := {"msg": sprintf("%s: %s", [input.address, "DynamoDB server-side encryption is disabled"])}
}
