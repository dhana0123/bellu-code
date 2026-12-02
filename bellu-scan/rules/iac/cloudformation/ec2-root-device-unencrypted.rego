# METADATA
# title: "EC2 instance block device is not encrypted"
# custom:
#   id: iac.cfn.ec2-root-device-unencrypted
#   severity: high
#   description: "EC2 instance block device is not encrypted. Unencrypted block devices expose data on snapshots."
#   resolution: "Set Ebs.Encrypted to true on each block device mapping."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
#   compliance: ["NIST-800-53:SC-12", "NIST-800-53:SC-28", "PCI-DSS:3.5", "SOC2:CC6.1"]
package bellu.iac.cfn.ec2_root_device_unencrypted
import rego.v1

deny contains res if {
	input.type == "AWS::EC2::Instance"
	vals := [v |
		c1 := input.attributes["BlockDeviceMappings"]
		is_array(c1)
		some e2 in c1
		c3 := e2["Ebs"]
		c4 := c3["Encrypted"]
		v := c4
		v != null
	]
	not input.unknown_keys["BlockDeviceMappings"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "EC2 instance block device is not encrypted"])}
}
