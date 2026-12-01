# METADATA
# title: "Security group rule allows ingress from any address"
# custom:
#   id: iac.aws.sg-rule-ingress-open
#   severity: high
#   description: "Security group rule allows ingress from any address. Open ingress exposes the attached resources to the whole internet."
#   resolution: "Restrict cidr_blocks to known ranges."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.aws.sg_rule_ingress_open
import rego.v1

deny contains res if {
	input.type == "aws_security_group_rule"
	input.attributes["type"] in {"ingress"}
	vals := [v |
		c1 := input.attributes["cidr_blocks"]
		is_array(c1)
		some e2 in c1
		v := e2
		v != null
	]
	some v in vals
	v in {"0.0.0.0/0"}
	res := {"msg": sprintf("%s: %s", [input.address, "Security group rule allows ingress from any address"])}
}
