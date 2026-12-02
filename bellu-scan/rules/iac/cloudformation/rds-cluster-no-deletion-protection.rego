# METADATA
# title: "RDS cluster has no deletion protection"
# custom:
#   id: iac.cfn.rds-cluster-no-deletion-protection
#   severity: low
#   description: "RDS cluster has no deletion protection. The cluster can be deleted by one API call."
#   resolution: "Set DeletionProtection to true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
#   compliance: ["NIST-800-53:CP-10", "NIST-800-53:CP-9", "SOC2:A1.2"]
package bellu.iac.cfn.rds_cluster_no_deletion_protection
import rego.v1

deny contains res if {
	input.type == "AWS::RDS::DBCluster"
	vals := [v |
		c1 := input.attributes["DeletionProtection"]
		v := c1
		v != null
	]
	not input.unknown_keys["DeletionProtection"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "RDS cluster has no deletion protection"])}
}

deny contains res if {
	input.type == "AWS::RDS::DBCluster"
	vals := [v |
		c1 := input.attributes["DeletionProtection"]
		v := c1
		v != null
	]
	not input.unknown_keys["DeletionProtection"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "RDS cluster has no deletion protection"])}
}
