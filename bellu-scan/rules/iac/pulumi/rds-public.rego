# METADATA
# title: "Pulumi RDS instance is publicly accessible"
# custom:
#   id: iac.pulumi.rds-public
#   severity: high
#   description: "An AWS RDS instance sets `publiclyAccessible` to true. The database endpoint gets a public address."
#   resolution: "Set `publiclyAccessible` to false and reach the database from inside the VPC."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [pulumi]
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "SOC2:CC6.6"]
package bellu.iac.pulumi.rds_public
import rego.v1

deny contains res if {
	some r in input.pulumi_resources
	r.provider == "aws"
	r.module == "rds"
	r.kind == "instance"
	r.properties.publiclyAccessible == true
	res := {
		"msg": sprintf("database %s is publicly accessible", [r.name]),
		"path": array.concat(r.at, ["properties", "publiclyAccessible"]),
	}
}
