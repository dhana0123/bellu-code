# METADATA
# title: "WorkSpace user volume is not encrypted"
# custom:
#   id: iac.aws.workspaces-user-unencrypted
#   severity: high
#   description: "WorkSpace user volume is not encrypted. Unencrypted volumes expose data at rest."
#   resolution: "Set user_volume_encryption_enabled = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.aws.workspaces_user_unencrypted
import rego.v1

deny contains res if {
	input.type == "aws_workspaces_workspace"
	vals := [v |
		c1 := input.attributes["user_volume_encryption_enabled"]
		v := c1
		v != null
	]
	not input.unknown_keys["user_volume_encryption_enabled"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "WorkSpace user volume is not encrypted"])}
}

deny contains res if {
	input.type == "aws_workspaces_workspace"
	vals := [v |
		c1 := input.attributes["user_volume_encryption_enabled"]
		v := c1
		v != null
	]
	not input.unknown_keys["user_volume_encryption_enabled"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "WorkSpace user volume is not encrypted"])}
}
