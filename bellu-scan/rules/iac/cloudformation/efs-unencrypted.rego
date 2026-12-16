# METADATA
# title: "EFS file system is not encrypted"
# custom:
#   id: iac.cfn.efs-unencrypted
#   severity: high
#   description: "EFS file system is not encrypted. Unencrypted file systems expose data at rest."
#   resolution: "Set Encrypted to true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
#   compliance: ["CIS:AWS-2.4.1", "NIST-800-53:SC-12", "NIST-800-53:SC-28", "PCI-DSS:3.5", "SOC2:CC6.1"]
package bellu.iac.cfn.efs_unencrypted
import rego.v1

deny contains res if {
	input.type == "AWS::EFS::FileSystem"
	vals := [v |
		c1 := input.attributes["Encrypted"]
		v := c1
		v != null
	]
	not input.unknown_keys["Encrypted"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "EFS file system is not encrypted"])}
}

deny contains res if {
	input.type == "AWS::EFS::FileSystem"
	vals := [v |
		c1 := input.attributes["Encrypted"]
		v := c1
		v != null
	]
	not input.unknown_keys["Encrypted"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "EFS file system is not encrypted"])}
}
