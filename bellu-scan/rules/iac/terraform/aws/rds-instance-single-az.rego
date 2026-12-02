# METADATA
# title: "RDS instance is not multi-AZ"
# custom:
#   id: iac.aws.rds-instance-single-az
#   severity: low
#   description: "RDS instance is not multi-AZ. A zone outage takes the database down."
#   resolution: "Set multi_az = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:CP-10", "NIST-800-53:CP-9", "SOC2:A1.2"]
package bellu.iac.aws.rds_instance_single_az
import rego.v1

deny contains res if {
	input.type == "aws_db_instance"
	vals := [v |
		c1 := input.attributes["multi_az"]
		v := c1
		v != null
	]
	not input.unknown_keys["multi_az"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "RDS instance is not multi-AZ"])}
}

deny contains res if {
	input.type == "aws_db_instance"
	vals := [v |
		c1 := input.attributes["multi_az"]
		v := c1
		v != null
	]
	not input.unknown_keys["multi_az"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "RDS instance is not multi-AZ"])}
}
