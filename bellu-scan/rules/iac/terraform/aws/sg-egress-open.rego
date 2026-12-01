# METADATA
# title: "Security group allows egress to any address"
# custom:
#   id: iac.aws.sg-egress-open
#   severity: medium
#   description: "Security group allows egress to any address. Unrestricted egress makes data exfiltration easier."
#   resolution: "Restrict egress to the destinations the workload needs."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.aws.sg_egress_open
import rego.v1

deny contains res if {
	input.type == "aws_security_group"
	vals := [v |
		c1 := input.attributes["egress"]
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
	res := {"msg": sprintf("%s: %s", [input.address, "Security group allows egress to any address"])}
}
