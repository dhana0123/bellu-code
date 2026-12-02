# METADATA
# title: "Launch template volume is not encrypted"
# custom:
#   id: iac.aws.launch-template-volume-unencrypted
#   severity: high
#   description: "Launch template volume is not encrypted. Unencrypted volumes expose data at rest."
#   resolution: "Set ebs.encrypted = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:SC-12", "NIST-800-53:SC-28", "PCI-DSS:3.5", "SOC2:CC6.1"]
package bellu.iac.aws.launch_template_volume_unencrypted
import rego.v1

deny contains res if {
	input.type == "aws_launch_template"
	vals := [v |
		c1 := input.attributes["block_device_mappings"]
		is_array(c1)
		some e2 in c1
		c3 := e2["ebs"]
		is_array(c3)
		some e4 in c3
		c5 := e4["encrypted"]
		v := c5
		v != null
	]
	not input.unknown_keys["block_device_mappings"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "Launch template volume is not encrypted"])}
}
