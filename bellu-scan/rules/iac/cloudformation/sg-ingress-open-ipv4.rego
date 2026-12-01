# METADATA
# title: "Security group allows ingress from any IPv4 address"
# custom:
#   id: iac.cfn.sg-ingress-open-ipv4
#   severity: high
#   description: "Security group allows ingress from any IPv4 address. Open ingress exposes the attached resources to the whole internet."
#   resolution: "Restrict CidrIp to known ranges."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
package bellu.iac.cfn.sg_ingress_open_ipv4
import rego.v1

deny contains res if {
	input.type == "AWS::EC2::SecurityGroup"
	vals := [v |
		c1 := input.attributes["SecurityGroupIngress"]
		is_array(c1)
		some e2 in c1
		c3 := e2["CidrIp"]
		v := c3
		v != null
	]
	some v in vals
	v in {"0.0.0.0/0"}
	res := {"msg": sprintf("%s: %s", [input.address, "Security group allows ingress from any IPv4 address"])}
}
