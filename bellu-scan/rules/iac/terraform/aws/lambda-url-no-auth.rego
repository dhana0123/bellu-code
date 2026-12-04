# METADATA
# title: "Lambda function URL has no authorization"
# custom:
#   id: iac.aws.lambda-url-no-auth
#   severity: high
#   description: "Lambda function URL has no authorization. Anyone on the internet can invoke the function."
#   resolution: "Set authorization_type = AWS_IAM."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:IA-2", "NIST-800-53:IA-5", "PCI-DSS:8.3", "SOC2:CC6.1"]
package bellu.iac.aws.lambda_url_no_auth
import rego.v1

deny contains res if {
	input.type == "aws_lambda_function_url"
	vals := [v |
		c1 := input.attributes["authorization_type"]
		v := c1
		v != null
	]
	some v in vals
	v in {"NONE"}
	res := {"msg": sprintf("%s: %s", [input.address, "Lambda function URL has no authorization"])}
}
