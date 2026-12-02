# METADATA
# title: "DynamoDB table has no point-in-time recovery"
# custom:
#   id: iac.cfn.dynamodb-no-pitr
#   severity: low
#   description: "DynamoDB table has no point-in-time recovery. Accidental writes and deletes cannot be rolled back."
#   resolution: "Enable PointInTimeRecoverySpecification."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
#   compliance: ["NIST-800-53:CP-10", "NIST-800-53:CP-9", "SOC2:A1.2"]
package bellu.iac.cfn.dynamodb_no_pitr
import rego.v1

deny contains res if {
	input.type == "AWS::DynamoDB::Table"
	vals := [v |
		c1 := input.attributes["PointInTimeRecoverySpecification"]
		c2 := c1["PointInTimeRecoveryEnabled"]
		v := c2
		v != null
	]
	not input.unknown_keys["PointInTimeRecoverySpecification"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "DynamoDB table has no point-in-time recovery"])}
}

deny contains res if {
	input.type == "AWS::DynamoDB::Table"
	vals := [v |
		c1 := input.attributes["PointInTimeRecoverySpecification"]
		c2 := c1["PointInTimeRecoveryEnabled"]
		v := c2
		v != null
	]
	not input.unknown_keys["PointInTimeRecoverySpecification"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "DynamoDB table has no point-in-time recovery"])}
}
