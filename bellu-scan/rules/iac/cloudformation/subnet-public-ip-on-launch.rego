# METADATA
# title: "Subnet assigns public IP addresses on launch"
# custom:
#   id: iac.cfn.subnet-public-ip-on-launch
#   severity: medium
#   description: "Subnet assigns public IP addresses on launch. Instances launched here are reachable from the internet by default."
#   resolution: "Set MapPublicIpOnLaunch to false."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
package bellu.iac.cfn.subnet_public_ip_on_launch
import rego.v1

deny contains res if {
	input.type == "AWS::EC2::Subnet"
	vals := [v |
		c1 := input.attributes["MapPublicIpOnLaunch"]
		v := c1
		v != null
	]
	some v in vals
	v in {true}
	res := {"msg": sprintf("%s: %s", [input.address, "Subnet assigns public IP addresses on launch"])}
}
