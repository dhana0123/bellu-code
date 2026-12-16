# METADATA
# title: "API Gateway method has no authorization"
# custom:
#   id: iac.cfn.apigw-method-no-auth
#   severity: high
#   description: "API Gateway method has no authorization. Anyone can call the method."
#   resolution: "Set AuthorizationType to IAM, COGNITO_USER_POOLS or CUSTOM."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
#   compliance: ["NIST-800-53:IA-2", "NIST-800-53:IA-5", "PCI-DSS:8.3", "SOC2:CC6.1"]
package bellu.iac.cfn.apigw_method_no_auth
import rego.v1

deny contains res if {
	input.type == "AWS::ApiGateway::Method"
	input.attributes["HttpMethod"] in {"GET", "POST", "PUT", "DELETE", "PATCH", "ANY"}
	vals := [v |
		c1 := input.attributes["AuthorizationType"]
		v := c1
		v != null
	]
	some v in vals
	v in {"NONE"}
	res := {"msg": sprintf("%s: %s", [input.address, "API Gateway method has no authorization"])}
}
