# METADATA
# title: "VPC ingress rule allows any IPv4 address"
# custom:
#   id: iac.aws.vpc-sg-ingress-rule-open-ipv4
#   severity: high
#   description: "VPC ingress rule allows any IPv4 address. Open ingress exposes the attached resources to the whole internet."
#   resolution: "Restrict cidr_ipv4."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["CIS:AWS-5.2", "NIST-800-53:AC-4", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "SOC2:CC6.6"]
package bellu.iac.aws.vpc_sg_ingress_rule_open_ipv4
import rego.v1

deny contains res if {
	input.type == "aws_vpc_security_group_ingress_rule"
	vals := [v |
		c1 := input.attributes["cidr_ipv4"]
		v := c1
		v != null
	]
	some v in vals
	v in {"0.0.0.0/0"}
	res := {"msg": sprintf("%s: %s", [input.address, "VPC ingress rule allows any IPv4 address"])}
}
