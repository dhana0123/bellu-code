# METADATA
# title: "EC2 root volume is not encrypted"
# custom:
#   id: iac.aws.ec2-root-volume-unencrypted
#   severity: high
#   description: "EC2 root volume is not encrypted. Unencrypted root volumes expose data at rest."
#   resolution: "Set root_block_device.encrypted = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:SC-12", "NIST-800-53:SC-28", "PCI-DSS:3.5", "SOC2:CC6.1"]
package bellu.iac.aws.ec2_root_volume_unencrypted
import rego.v1

deny contains res if {
	input.type == "aws_instance"
	vals := [v |
		c1 := input.attributes["root_block_device"]
		is_array(c1)
		some e2 in c1
		c3 := e2["encrypted"]
		v := c3
		v != null
	]
	not input.unknown_keys["root_block_device"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "EC2 root volume is not encrypted"])}
}

deny contains res if {
	input.type == "aws_instance"
	vals := [v |
		c1 := input.attributes["root_block_device"]
		is_array(c1)
		some e2 in c1
		c3 := e2["encrypted"]
		v := c3
		v != null
	]
	not input.unknown_keys["root_block_device"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "EC2 root volume is not encrypted"])}
}
