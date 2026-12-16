# METADATA
# title: "API Gateway stage has no X-Ray tracing"
# custom:
#   id: iac.cfn.apigw-stage-no-tracing
#   severity: info
#   description: "API Gateway stage has no X-Ray tracing. Without tracing, request paths are hard to investigate."
#   resolution: "Set TracingEnabled to true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
#   compliance: ["NIST-800-53:AU-12", "NIST-800-53:AU-2", "PCI-DSS:10.2", "SOC2:CC7.2"]
package bellu.iac.cfn.apigw_stage_no_tracing
import rego.v1

deny contains res if {
	input.type == "AWS::ApiGateway::Stage"
	vals := [v |
		c1 := input.attributes["TracingEnabled"]
		v := c1
		v != null
	]
	not input.unknown_keys["TracingEnabled"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "API Gateway stage has no X-Ray tracing"])}
}

deny contains res if {
	input.type == "AWS::ApiGateway::Stage"
	vals := [v |
		c1 := input.attributes["TracingEnabled"]
		v := c1
		v != null
	]
	not input.unknown_keys["TracingEnabled"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "API Gateway stage has no X-Ray tracing"])}
}
