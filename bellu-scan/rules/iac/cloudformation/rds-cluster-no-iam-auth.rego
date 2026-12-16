# METADATA
# title: "RDS cluster does not use IAM database authentication"
# custom:
#   id: iac.cfn.rds-cluster-no-iam-auth
#   severity: low
#   description: "RDS cluster does not use IAM database authentication. Password-only authentication is harder to rotate and audit."
#   resolution: "Set EnableIAMDatabaseAuthentication to true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
#   compliance: ["NIST-800-53:IA-2", "NIST-800-53:IA-5", "PCI-DSS:8.3", "SOC2:CC6.1"]
package bellu.iac.cfn.rds_cluster_no_iam_auth
import rego.v1

deny contains res if {
	input.type == "AWS::RDS::DBCluster"
	vals := [v |
		c1 := input.attributes["EnableIAMDatabaseAuthentication"]
		v := c1
		v != null
	]
	not input.unknown_keys["EnableIAMDatabaseAuthentication"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "RDS cluster does not use IAM database authentication"])}
}

deny contains res if {
	input.type == "AWS::RDS::DBCluster"
	vals := [v |
		c1 := input.attributes["EnableIAMDatabaseAuthentication"]
		v := c1
		v != null
	]
	not input.unknown_keys["EnableIAMDatabaseAuthentication"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "RDS cluster does not use IAM database authentication"])}
}
