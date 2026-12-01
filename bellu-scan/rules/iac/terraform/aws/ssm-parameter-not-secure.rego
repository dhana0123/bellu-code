# METADATA
# title: "SSM parameter is stored as plain String"
# custom:
#   id: iac.aws.ssm-parameter-not-secure
#   severity: low
#   description: "SSM parameter is stored as plain String. Plain parameters are readable by anyone with read access."
#   resolution: "Use type SecureString for sensitive values."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.aws.ssm_parameter_not_secure
import rego.v1

deny contains res if {
	input.type == "aws_ssm_parameter"
	vals := [v |
		c1 := input.attributes["type"]
		v := c1
		v != null
	]
	some v in vals
	v in {"String", "StringList"}
	res := {"msg": sprintf("%s: %s", [input.address, "SSM parameter is stored as plain String"])}
}
