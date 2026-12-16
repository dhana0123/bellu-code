# METADATA
# title: "DynamoDB table has no point-in-time recovery"
# custom:
#   id: iac.aws.dynamodb-no-pitr
#   severity: medium
#   description: "DynamoDB table has no point-in-time recovery. Accidental writes cannot be rolled back."
#   resolution: "Enable point_in_time_recovery."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:CP-10", "NIST-800-53:CP-9", "SOC2:A1.2"]
package bellu.iac.aws.dynamodb_no_pitr
import rego.v1

deny contains res if {
	input.type == "aws_dynamodb_table"
	vals := [v |
		c1 := input.attributes["point_in_time_recovery"]
		is_array(c1)
		some e2 in c1
		c3 := e2["enabled"]
		v := c3
		v != null
	]
	not input.unknown_keys["point_in_time_recovery"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "DynamoDB table has no point-in-time recovery"])}
}

deny contains res if {
	input.type == "aws_dynamodb_table"
	vals := [v |
		c1 := input.attributes["point_in_time_recovery"]
		is_array(c1)
		some e2 in c1
		c3 := e2["enabled"]
		v := c3
		v != null
	]
	not input.unknown_keys["point_in_time_recovery"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "DynamoDB table has no point-in-time recovery"])}
}
