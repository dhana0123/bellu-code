# METADATA
# title: "AMI snapshot is not encrypted"
# custom:
#   id: iac.aws.ami-ebs-unencrypted
#   severity: high
#   description: "AMI snapshot is not encrypted. Instances launched from the image expose data at rest."
#   resolution: "Set encrypted = true on ebs_block_device."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:SC-12", "NIST-800-53:SC-28", "PCI-DSS:3.5", "SOC2:CC6.1"]
package bellu.iac.aws.ami_ebs_unencrypted
import rego.v1

deny contains res if {
	input.type == "aws_ami"
	vals := [v |
		c1 := input.attributes["ebs_block_device"]
		is_array(c1)
		some e2 in c1
		c3 := e2["encrypted"]
		v := c3
		v != null
	]
	not input.unknown_keys["ebs_block_device"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "AMI snapshot is not encrypted"])}
}
