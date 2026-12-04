# METADATA
# title: "RDS instance does not copy tags to snapshots"
# custom:
#   id: iac.aws.rds-instance-no-snapshot-tags
#   severity: low
#   description: "RDS instance does not copy tags to snapshots. Snapshots lose ownership and classification tags."
#   resolution: "Set copy_tags_to_snapshot = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.aws.rds_instance_no_snapshot_tags
import rego.v1

deny contains res if {
	input.type == "aws_db_instance"
	vals := [v |
		c1 := input.attributes["copy_tags_to_snapshot"]
		v := c1
		v != null
	]
	not input.unknown_keys["copy_tags_to_snapshot"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "RDS instance does not copy tags to snapshots"])}
}

deny contains res if {
	input.type == "aws_db_instance"
	vals := [v |
		c1 := input.attributes["copy_tags_to_snapshot"]
		v := c1
		v != null
	]
	not input.unknown_keys["copy_tags_to_snapshot"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "RDS instance does not copy tags to snapshots"])}
}
