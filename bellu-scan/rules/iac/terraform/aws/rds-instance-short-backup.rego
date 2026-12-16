# METADATA
# title: "RDS backup retention is shorter than seven days"
# custom:
#   id: iac.aws.rds-instance-short-backup
#   severity: medium
#   description: "RDS backup retention is shorter than seven days. Short retention limits point-in-time recovery."
#   resolution: "Set backup_retention_period to 7 or more."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:CP-10", "NIST-800-53:CP-9", "SOC2:A1.2"]
package bellu.iac.aws.rds_instance_short_backup
import rego.v1

deny contains res if {
	input.type == "aws_db_instance"
	vals := [v |
		c1 := input.attributes["backup_retention_period"]
		v := c1
		v != null
	]
	some v in vals
	is_number(v)
	v < 7
	res := {"msg": sprintf("%s: %s", [input.address, "RDS backup retention is shorter than seven days"])}
}
