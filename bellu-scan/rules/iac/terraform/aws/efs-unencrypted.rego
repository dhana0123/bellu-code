# METADATA
# title: "EFS file system is not encrypted"
# custom:
#   id: iac.aws.efs-unencrypted
#   severity: high
#   description: "EFS file system is not encrypted. Unencrypted storage exposes data at rest."
#   resolution: "Set encrypted = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["CIS:AWS-2.4.1", "NIST-800-53:SC-12", "NIST-800-53:SC-28", "PCI-DSS:3.5", "SOC2:CC6.1"]
package bellu.iac.aws.efs_unencrypted
import rego.v1

deny contains res if {
	input.type == "aws_efs_file_system"
	vals := [v |
		c1 := input.attributes["encrypted"]
		v := c1
		v != null
	]
	not input.unknown_keys["encrypted"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "EFS file system is not encrypted"])}
}

deny contains res if {
	input.type == "aws_efs_file_system"
	vals := [v |
		c1 := input.attributes["encrypted"]
		v := c1
		v != null
	]
	not input.unknown_keys["encrypted"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "EFS file system is not encrypted"])}
}
