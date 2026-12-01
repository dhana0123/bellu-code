# METADATA
# title: "Security group ingress rule allows any IPv4 address"
# custom:
#   id: iac.cfn.sg-ingress-rule-open-ipv4
#   severity: high
#   description: "Security group ingress rule allows any IPv4 address. Open ingress exposes the attached resources to the whole internet."
#   resolution: "Restrict CidrIp to known ranges."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
package bellu.iac.cfn.sg_ingress_rule_open_ipv4
import rego.v1

deny contains res if {
	input.type == "AWS::EC2::SecurityGroupIngress"
	vals := [v |
		c1 := input.attributes["CidrIp"]
		v := c1
		v != null
	]
	some v in vals
	v in {"0.0.0.0/0"}
	res := {"msg": sprintf("%s: %s", [input.address, "Security group ingress rule allows any IPv4 address"])}
}
