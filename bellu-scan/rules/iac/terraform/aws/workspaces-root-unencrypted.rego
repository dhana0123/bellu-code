# METADATA
# title: "WorkSpace root volume is not encrypted"
# custom:
#   id: iac.aws.workspaces-root-unencrypted
#   severity: high
#   description: "WorkSpace root volume is not encrypted. Unencrypted volumes expose data at rest."
#   resolution: "Set root_volume_encryption_enabled = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.aws.workspaces_root_unencrypted
import rego.v1

deny contains res if {
	input.type == "aws_workspaces_workspace"
	vals := [v |
		c1 := input.attributes["root_volume_encryption_enabled"]
		v := c1
		v != null
	]
	not input.unknown_keys["root_volume_encryption_enabled"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "WorkSpace root volume is not encrypted"])}
}

deny contains res if {
	input.type == "aws_workspaces_workspace"
	vals := [v |
		c1 := input.attributes["root_volume_encryption_enabled"]
		v := c1
		v != null
	]
	not input.unknown_keys["root_volume_encryption_enabled"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "WorkSpace root volume is not encrypted"])}
}
