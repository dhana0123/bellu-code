# METADATA
# title: "API Gateway method has no authorization"
# custom:
#   id: iac.aws.apigw-method-no-auth
#   severity: medium
#   description: "API Gateway method has no authorization. Anyone can call the method."
#   resolution: "Set authorization to AWS_IAM, COGNITO_USER_POOLS or CUSTOM."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:IA-2", "NIST-800-53:IA-5", "PCI-DSS:8.3", "SOC2:CC6.1"]
package bellu.iac.aws.apigw_method_no_auth
import rego.v1

deny contains res if {
	input.type == "aws_api_gateway_method"
	input.attributes["http_method"] in {"GET", "POST", "PUT", "DELETE", "PATCH", "ANY"}
	vals := [v |
		c1 := input.attributes["authorization"]
		v := c1
		v != null
	]
	some v in vals
	v in {"NONE"}
	res := {"msg": sprintf("%s: %s", [input.address, "API Gateway method has no authorization"])}
}
