# METADATA
# title: "VPC ingress rule allows any IPv6 address"
# custom:
#   id: iac.aws.vpc-sg-ingress-rule-open-ipv6
#   severity: high
#   description: "VPC ingress rule allows any IPv6 address. Open ingress exposes the attached resources to the whole internet."
#   resolution: "Restrict cidr_ipv6."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.aws.vpc_sg_ingress_rule_open_ipv6
import rego.v1

deny contains res if {
	input.type == "aws_vpc_security_group_ingress_rule"
	vals := [v |
		c1 := input.attributes["cidr_ipv6"]
		v := c1
		v != null
	]
	some v in vals
	v in {"::/0"}
	res := {"msg": sprintf("%s: %s", [input.address, "VPC ingress rule allows any IPv6 address"])}
}
