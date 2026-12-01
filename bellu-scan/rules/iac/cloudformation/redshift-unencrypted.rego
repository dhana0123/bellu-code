# METADATA
# title: "Redshift cluster is not encrypted"
# custom:
#   id: iac.cfn.redshift-unencrypted
#   severity: high
#   description: "Redshift cluster is not encrypted. Unencrypted storage exposes warehouse data."
#   resolution: "Set Encrypted to true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
package bellu.iac.cfn.redshift_unencrypted
import rego.v1

deny contains res if {
	input.type == "AWS::Redshift::Cluster"
	vals := [v |
		c1 := input.attributes["Encrypted"]
		v := c1
		v != null
	]
	not input.unknown_keys["Encrypted"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Redshift cluster is not encrypted"])}
}

deny contains res if {
	input.type == "AWS::Redshift::Cluster"
	vals := [v |
		c1 := input.attributes["Encrypted"]
		v := c1
		v != null
	]
	not input.unknown_keys["Encrypted"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "Redshift cluster is not encrypted"])}
}
