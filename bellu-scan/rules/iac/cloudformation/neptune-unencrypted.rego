# METADATA
# title: "Neptune cluster is not encrypted"
# custom:
#   id: iac.cfn.neptune-unencrypted
#   severity: high
#   description: "Neptune cluster is not encrypted. Unencrypted storage exposes data in snapshots and backups."
#   resolution: "Set StorageEncrypted to true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
package bellu.iac.cfn.neptune_unencrypted
import rego.v1

deny contains res if {
	input.type == "AWS::Neptune::DBCluster"
	vals := [v |
		c1 := input.attributes["StorageEncrypted"]
		v := c1
		v != null
	]
	not input.unknown_keys["StorageEncrypted"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Neptune cluster is not encrypted"])}
}

deny contains res if {
	input.type == "AWS::Neptune::DBCluster"
	vals := [v |
		c1 := input.attributes["StorageEncrypted"]
		v := c1
		v != null
	]
	not input.unknown_keys["StorageEncrypted"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "Neptune cluster is not encrypted"])}
}
