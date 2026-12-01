# METADATA
# title: "RDS automatic minor upgrades are off"
# custom:
#   id: iac.aws.rds-instance-no-minor-upgrades
#   severity: low
#   description: "RDS automatic minor upgrades are off. Security patches are not applied."
#   resolution: "Set auto_minor_version_upgrade = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.aws.rds_instance_no_minor_upgrades
import rego.v1

deny contains res if {
	input.type == "aws_db_instance"
	vals := [v |
		c1 := input.attributes["auto_minor_version_upgrade"]
		v := c1
		v != null
	]
	some v in vals
	v in {false}
	res := {"msg": sprintf("%s: %s", [input.address, "RDS automatic minor upgrades are off"])}
}
