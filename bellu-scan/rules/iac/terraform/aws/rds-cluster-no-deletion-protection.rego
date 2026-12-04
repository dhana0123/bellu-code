# METADATA
# title: "RDS cluster has no deletion protection"
# custom:
#   id: iac.aws.rds-cluster-no-deletion-protection
#   severity: medium
#   description: "RDS cluster has no deletion protection. The cluster can be deleted by one API call."
#   resolution: "Set deletion_protection = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:CP-10", "NIST-800-53:CP-9", "SOC2:A1.2"]
package bellu.iac.aws.rds_cluster_no_deletion_protection
import rego.v1

deny contains res if {
	input.type == "aws_rds_cluster"
	vals := [v |
		c1 := input.attributes["deletion_protection"]
		v := c1
		v != null
	]
	not input.unknown_keys["deletion_protection"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "RDS cluster has no deletion protection"])}
}

deny contains res if {
	input.type == "aws_rds_cluster"
	vals := [v |
		c1 := input.attributes["deletion_protection"]
		v := c1
		v != null
	]
	not input.unknown_keys["deletion_protection"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "RDS cluster has no deletion protection"])}
}
