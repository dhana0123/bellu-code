# METADATA
# title: "RDS instance exports no logs"
# custom:
#   id: iac.aws.rds-instance-no-log-exports
#   severity: low
#   description: "RDS instance exports no logs. Database logs are not available for audit."
#   resolution: "Set enabled_cloudwatch_logs_exports."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.aws.rds_instance_no_log_exports
import rego.v1

deny contains res if {
	input.type == "aws_db_instance"
	vals := [v |
		c1 := input.attributes["enabled_cloudwatch_logs_exports"]
		v := c1
		v != null
	]
	not input.unknown_keys["enabled_cloudwatch_logs_exports"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "RDS instance exports no logs"])}
}
