# METADATA
# title: "EC2 instance gets a public IP"
# custom:
#   id: iac.aws.ec2-public-ip
#   severity: medium
#   description: "EC2 instance gets a public IP. A public address makes the instance reachable from the internet."
#   resolution: "Set associate_public_ip_address = false."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.aws.ec2_public_ip
import rego.v1

deny contains res if {
	input.type == "aws_instance"
	vals := [v |
		c1 := input.attributes["associate_public_ip_address"]
		v := c1
		v != null
	]
	some v in vals
	v in {true}
	res := {"msg": sprintf("%s: %s", [input.address, "EC2 instance gets a public IP"])}
}
