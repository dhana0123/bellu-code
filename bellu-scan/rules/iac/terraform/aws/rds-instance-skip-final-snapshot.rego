# METADATA
# title: "RDS instance skips the final snapshot"
# custom:
#   id: iac.aws.rds-instance-skip-final-snapshot
#   severity: medium
#   description: "RDS instance skips the final snapshot. Deleting the instance destroys its data."
#   resolution: "Set skip_final_snapshot = false."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:CP-10", "NIST-800-53:CP-9", "SOC2:A1.2"]
package bellu.iac.aws.rds_instance_skip_final_snapshot
import rego.v1

deny contains res if {
	input.type == "aws_db_instance"
	vals := [v |
		c1 := input.attributes["skip_final_snapshot"]
		v := c1
		v != null
	]
	some v in vals
	v in {true}
	res := {"msg": sprintf("%s: %s", [input.address, "RDS instance skips the final snapshot"])}
}
