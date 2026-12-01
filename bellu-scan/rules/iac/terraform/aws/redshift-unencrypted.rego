# METADATA
# title: "Redshift cluster is not encrypted"
# custom:
#   id: iac.aws.redshift-unencrypted
#   severity: high
#   description: "Redshift cluster is not encrypted. Unencrypted storage exposes data at rest."
#   resolution: "Set encrypted = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.aws.redshift_unencrypted
import rego.v1

deny contains res if {
	input.type == "aws_redshift_cluster"
	vals := [v |
		c1 := input.attributes["encrypted"]
		v := c1
		v != null
	]
	not input.unknown_keys["encrypted"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Redshift cluster is not encrypted"])}
}

deny contains res if {
	input.type == "aws_redshift_cluster"
	vals := [v |
		c1 := input.attributes["encrypted"]
		v := c1
		v != null
	]
	not input.unknown_keys["encrypted"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "Redshift cluster is not encrypted"])}
}
