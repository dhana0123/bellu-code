# METADATA
# title: "Security group has no description"
# custom:
#   id: iac.aws.sg-no-description
#   severity: low
#   description: "Security group has no description. A description records why the group exists."
#   resolution: "Set description."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.aws.sg_no_description
import rego.v1

deny contains res if {
	input.type == "aws_security_group"
	vals := [v |
		c1 := input.attributes["description"]
		v := c1
		v != null
	]
	not input.unknown_keys["description"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Security group has no description"])}
}
