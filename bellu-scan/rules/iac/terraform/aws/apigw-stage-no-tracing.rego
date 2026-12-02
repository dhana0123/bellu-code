# METADATA
# title: "API Gateway stage has tracing off"
# custom:
#   id: iac.aws.apigw-stage-no-tracing
#   severity: low
#   description: "API Gateway stage has tracing off. Requests cannot be traced."
#   resolution: "Set xray_tracing_enabled = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AU-12", "NIST-800-53:AU-2", "PCI-DSS:10.2", "SOC2:CC7.2"]
package bellu.iac.aws.apigw_stage_no_tracing
import rego.v1

deny contains res if {
	input.type == "aws_api_gateway_stage"
	vals := [v |
		c1 := input.attributes["xray_tracing_enabled"]
		v := c1
		v != null
	]
	not input.unknown_keys["xray_tracing_enabled"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "API Gateway stage has tracing off"])}
}

deny contains res if {
	input.type == "aws_api_gateway_stage"
	vals := [v |
		c1 := input.attributes["xray_tracing_enabled"]
		v := c1
		v != null
	]
	not input.unknown_keys["xray_tracing_enabled"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "API Gateway stage has tracing off"])}
}
