# METADATA
# title: "Subnet assigns public IPs on launch"
# custom:
#   id: iac.aws.subnet-auto-public-ip
#   severity: medium
#   description: "Subnet assigns public IPs on launch. Every instance in the subnet gets an internet-facing address."
#   resolution: "Set map_public_ip_on_launch = false."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.aws.subnet_auto_public_ip
import rego.v1

deny contains res if {
	input.type == "aws_subnet"
	vals := [v |
		c1 := input.attributes["map_public_ip_on_launch"]
		v := c1
		v != null
	]
	some v in vals
	v in {true}
	res := {"msg": sprintf("%s: %s", [input.address, "Subnet assigns public IPs on launch"])}
}
