# METADATA
# title: "DynamoDB table does not use server-side encryption with KMS"
# custom:
#   id: iac.cfn.dynamodb-no-cmk
#   severity: low
#   description: "DynamoDB table does not use server-side encryption with KMS. The default AWS owned key gives no key policy control."
#   resolution: "Set SSESpecification.SSEEnabled to true with a KMS key."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
#   compliance: ["NIST-800-53:SC-12", "NIST-800-53:SC-28", "PCI-DSS:3.5", "SOC2:CC6.1"]
package bellu.iac.cfn.dynamodb_no_cmk
import rego.v1

deny contains res if {
	input.type == "AWS::DynamoDB::Table"
	vals := [v |
		c1 := input.attributes["SSESpecification"]
		c2 := c1["SSEEnabled"]
		v := c2
		v != null
	]
	not input.unknown_keys["SSESpecification"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "DynamoDB table does not use server-side encryption with KMS"])}
}

deny contains res if {
	input.type == "AWS::DynamoDB::Table"
	vals := [v |
		c1 := input.attributes["SSESpecification"]
		c2 := c1["SSEEnabled"]
		v := c2
		v != null
	]
	not input.unknown_keys["SSESpecification"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "DynamoDB table does not use server-side encryption with KMS"])}
}
