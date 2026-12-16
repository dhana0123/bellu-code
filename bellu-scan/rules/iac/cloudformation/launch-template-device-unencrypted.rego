# METADATA
# title: "Launch template block device is not encrypted"
# custom:
#   id: iac.cfn.launch-template-device-unencrypted
#   severity: high
#   description: "Launch template block device is not encrypted. Unencrypted block devices expose data on snapshots."
#   resolution: "Set Ebs.Encrypted to true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
#   compliance: ["NIST-800-53:SC-12", "NIST-800-53:SC-28", "PCI-DSS:3.5", "SOC2:CC6.1"]
package bellu.iac.cfn.launch_template_device_unencrypted
import rego.v1

deny contains res if {
	input.type == "AWS::EC2::LaunchTemplate"
	vals := [v |
		c1 := input.attributes["LaunchTemplateData"]
		c2 := c1["BlockDeviceMappings"]
		is_array(c2)
		some e3 in c2
		c4 := e3["Ebs"]
		c5 := c4["Encrypted"]
		v := c5
		v != null
	]
	not input.unknown_keys["LaunchTemplateData"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "Launch template block device is not encrypted"])}
}
