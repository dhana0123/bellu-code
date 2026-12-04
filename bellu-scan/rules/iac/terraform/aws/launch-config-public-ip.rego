# METADATA
# title: "Launch configuration assigns public IPs"
# custom:
#   id: iac.aws.launch-config-public-ip
#   severity: medium
#   description: "Launch configuration assigns public IPs. Instances become reachable from the internet."
#   resolution: "Set associate_public_ip_address = false."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "SOC2:CC6.6"]
package bellu.iac.aws.launch_config_public_ip
import rego.v1

deny contains res if {
	input.type == "aws_launch_configuration"
	vals := [v |
		c1 := input.attributes["associate_public_ip_address"]
		v := c1
		v != null
	]
	some v in vals
	v in {true}
	res := {"msg": sprintf("%s: %s", [input.address, "Launch configuration assigns public IPs"])}
}
