# METADATA
# title: "DocumentDB cluster is not encrypted"
# custom:
#   id: iac.aws.docdb-unencrypted
#   severity: high
#   description: "DocumentDB cluster is not encrypted. Unencrypted storage exposes data at rest."
#   resolution: "Set storage_encrypted = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:SC-12", "NIST-800-53:SC-28", "PCI-DSS:3.5", "SOC2:CC6.1"]
package bellu.iac.aws.docdb_unencrypted
import rego.v1

deny contains res if {
	input.type == "aws_docdb_cluster"
	vals := [v |
		c1 := input.attributes["storage_encrypted"]
		v := c1
		v != null
	]
	not input.unknown_keys["storage_encrypted"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "DocumentDB cluster is not encrypted"])}
}

deny contains res if {
	input.type == "aws_docdb_cluster"
	vals := [v |
		c1 := input.attributes["storage_encrypted"]
		v := c1
		v != null
	]
	not input.unknown_keys["storage_encrypted"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "DocumentDB cluster is not encrypted"])}
}
