# METADATA
# title: "RDS cluster storage is not encrypted"
# custom:
#   id: iac.cfn.rds-cluster-unencrypted
#   severity: high
#   description: "RDS cluster storage is not encrypted. Unencrypted storage exposes data in snapshots and backups."
#   resolution: "Set StorageEncrypted to true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
#   compliance: ["NIST-800-53:SC-12", "NIST-800-53:SC-28", "PCI-DSS:3.5", "SOC2:CC6.1"]
package bellu.iac.cfn.rds_cluster_unencrypted
import rego.v1

deny contains res if {
	input.type == "AWS::RDS::DBCluster"
	vals := [v |
		c1 := input.attributes["StorageEncrypted"]
		v := c1
		v != null
	]
	not input.unknown_keys["StorageEncrypted"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "RDS cluster storage is not encrypted"])}
}

deny contains res if {
	input.type == "AWS::RDS::DBCluster"
	vals := [v |
		c1 := input.attributes["StorageEncrypted"]
		v := c1
		v != null
	]
	not input.unknown_keys["StorageEncrypted"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "RDS cluster storage is not encrypted"])}
}
