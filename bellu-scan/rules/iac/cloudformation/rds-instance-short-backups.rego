# METADATA
# title: "RDS instance keeps backups for fewer than 7 days"
# custom:
#   id: iac.cfn.rds-instance-short-backups
#   severity: medium
#   description: "RDS instance keeps backups for fewer than 7 days. Short retention limits point-in-time recovery."
#   resolution: "Set BackupRetentionPeriod to 7 or more."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
#   compliance: ["NIST-800-53:CP-10", "NIST-800-53:CP-9", "SOC2:A1.2"]
package bellu.iac.cfn.rds_instance_short_backups
import rego.v1

deny contains res if {
	input.type == "AWS::RDS::DBInstance"
	vals := [v |
		c1 := input.attributes["BackupRetentionPeriod"]
		v := c1
		v != null
	]
	some v in vals
	is_number(v)
	v < 7
	res := {"msg": sprintf("%s: %s", [input.address, "RDS instance keeps backups for fewer than 7 days"])}
}
