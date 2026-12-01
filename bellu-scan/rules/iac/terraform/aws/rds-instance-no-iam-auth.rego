# METADATA
# title: "RDS instance does not use IAM authentication"
# custom:
#   id: iac.aws.rds-instance-no-iam-auth
#   severity: low
#   description: "RDS instance does not use IAM authentication. Password-only access is harder to audit and rotate."
#   resolution: "Set iam_database_authentication_enabled = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.aws.rds_instance_no_iam_auth
import rego.v1

deny contains res if {
	input.type == "aws_db_instance"
	vals := [v |
		c1 := input.attributes["iam_database_authentication_enabled"]
		v := c1
		v != null
	]
	not input.unknown_keys["iam_database_authentication_enabled"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "RDS instance does not use IAM authentication"])}
}

deny contains res if {
	input.type == "aws_db_instance"
	vals := [v |
		c1 := input.attributes["iam_database_authentication_enabled"]
		v := c1
		v != null
	]
	not input.unknown_keys["iam_database_authentication_enabled"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "RDS instance does not use IAM authentication"])}
}
