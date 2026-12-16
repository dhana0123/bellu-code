# METADATA
# title: "Legacy DB security group is used"
# custom:
#   id: iac.aws.db-security-group-used
#   severity: low
#   description: "Legacy DB security group is used. DB security groups belong to EC2-Classic and are retired."
#   resolution: "Use VPC security groups."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.aws.db_security_group_used
import rego.v1

deny contains res if {
	input.type == "aws_db_security_group"
	res := {"msg": sprintf("%s: %s", [input.address, "Legacy DB security group is used"])}
}
