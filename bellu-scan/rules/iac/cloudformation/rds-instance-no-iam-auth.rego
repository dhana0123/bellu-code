# METADATA
# title: "RDS instance does not use IAM database authentication"
# custom:
#   id: iac.cfn.rds-instance-no-iam-auth
#   severity: low
#   description: "RDS instance does not use IAM database authentication. Password-only authentication is harder to rotate and audit."
#   resolution: "Set EnableIAMDatabaseAuthentication to true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
#   compliance: ["NIST-800-53:IA-2", "NIST-800-53:IA-5", "PCI-DSS:8.3", "SOC2:CC6.1"]
package bellu.iac.cfn.rds_instance_no_iam_auth
import rego.v1

deny contains res if {
	input.type == "AWS::RDS::DBInstance"
	vals := [v |
		c1 := input.attributes["EnableIAMDatabaseAuthentication"]
		v := c1
		v != null
	]
	not input.unknown_keys["EnableIAMDatabaseAuthentication"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "RDS instance does not use IAM database authentication"])}
}

deny contains res if {
	input.type == "AWS::RDS::DBInstance"
	vals := [v |
		c1 := input.attributes["EnableIAMDatabaseAuthentication"]
		v := c1
		v != null
	]
	not input.unknown_keys["EnableIAMDatabaseAuthentication"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "RDS instance does not use IAM database authentication"])}
}
