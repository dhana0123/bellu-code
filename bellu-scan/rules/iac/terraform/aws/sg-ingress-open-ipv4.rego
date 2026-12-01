# METADATA
# title: "Security group allows ingress from any IPv4 address"
# custom:
#   id: iac.aws.sg-ingress-open-ipv4
#   severity: high
#   description: "Security group allows ingress from any IPv4 address. Open ingress exposes the attached resources to the whole internet."
#   resolution: "Restrict cidr_blocks to known ranges."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.aws.sg_ingress_open_ipv4
import rego.v1

deny contains res if {
	input.type == "aws_security_group"
	vals := [v |
		c1 := input.attributes["ingress"]
		is_array(c1)
		some e2 in c1
		c3 := e2["cidr_blocks"]
		is_array(c3)
		some e4 in c3
		v := e4
		v != null
	]
	some v in vals
	v in {"0.0.0.0/0"}
	res := {"msg": sprintf("%s: %s", [input.address, "Security group allows ingress from any IPv4 address"])}
}
