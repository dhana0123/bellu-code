# METADATA
# title: "Crossplane database is publicly accessible"
# custom:
#   id: iac.crossplane.rds-public
#   severity: high
#   description: "An AWS RDS managed resource sets `publiclyAccessible` to true. The database endpoint gets a public address."
#   resolution: "Set `publiclyAccessible` to false and reach the database from inside the VPC."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [crossplane]
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "SOC2:CC6.6"]
package bellu.iac.crossplane.rds_public
import rego.v1

deny contains res if {
	some r in input.crossplane_resources
	r.provider == "aws"
	r.service == "rds"
	r.kind in {"Instance", "DBInstance", "Cluster", "DBCluster"}
	r.for_provider.publiclyAccessible == true
	res := {
		"msg": sprintf("%s %s is publicly accessible", [r.kind, r.name]),
		"path": array.concat(r.at, ["publiclyAccessible"]),
	}
}
