# METADATA
# title: "Lambda function has no active tracing"
# custom:
#   id: iac.cfn.lambda-no-tracing
#   severity: info
#   description: "Lambda function has no active tracing. Without tracing, request paths are hard to investigate."
#   resolution: "Set TracingConfig.Mode to Active."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
#   compliance: ["NIST-800-53:AU-12", "NIST-800-53:AU-2", "PCI-DSS:10.2", "SOC2:CC7.2"]
package bellu.iac.cfn.lambda_no_tracing
import rego.v1

deny contains res if {
	input.type == "AWS::Lambda::Function"
	vals := [v |
		c1 := input.attributes["TracingConfig"]
		c2 := c1["Mode"]
		v := c2
		v != null
	]
	not input.unknown_keys["TracingConfig"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Lambda function has no active tracing"])}
}

deny contains res if {
	input.type == "AWS::Lambda::Function"
	vals := [v |
		c1 := input.attributes["TracingConfig"]
		c2 := c1["Mode"]
		v := c2
		v != null
	]
	some v in vals
	is_string(v)
	not v in {"Active"}
	res := {"msg": sprintf("%s: %s", [input.address, "Lambda function has no active tracing"])}
}
