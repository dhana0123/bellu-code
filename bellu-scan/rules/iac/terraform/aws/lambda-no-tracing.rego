# METADATA
# title: "Lambda tracing is off"
# custom:
#   id: iac.aws.lambda-no-tracing
#   severity: low
#   description: "Lambda tracing is off. Requests cannot be traced end to end."
#   resolution: "Set tracing_config.mode = Active."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AU-12", "NIST-800-53:AU-2", "PCI-DSS:10.2", "SOC2:CC7.2"]
package bellu.iac.aws.lambda_no_tracing
import rego.v1

deny contains res if {
	input.type == "aws_lambda_function"
	vals := [v |
		c1 := input.attributes["tracing_config"]
		is_array(c1)
		some e2 in c1
		c3 := e2["mode"]
		v := c3
		v != null
	]
	not input.unknown_keys["tracing_config"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Lambda tracing is off"])}
}

deny contains res if {
	input.type == "aws_lambda_function"
	vals := [v |
		c1 := input.attributes["tracing_config"]
		is_array(c1)
		some e2 in c1
		c3 := e2["mode"]
		v := c3
		v != null
	]
	some v in vals
	is_string(v)
	not v in {"Active"}
	res := {"msg": sprintf("%s: %s", [input.address, "Lambda tracing is off"])}
}
