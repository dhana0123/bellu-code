# METADATA
# title: "Launch template allows IMDSv1"
# custom:
#   id: iac.aws.launch-template-imdsv1-allowed
#   severity: high
#   description: "Launch template allows IMDSv1. IMDSv1 is exposed to server-side request forgery."
#   resolution: "Set metadata_options.http_tokens = required."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:CM-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "SOC2:CC7.1"]
package bellu.iac.aws.launch_template_imdsv1_allowed
import rego.v1

deny contains res if {
	input.type == "aws_launch_template"
	vals := [v |
		c1 := input.attributes["metadata_options"]
		is_array(c1)
		some e2 in c1
		c3 := e2["http_tokens"]
		v := c3
		v != null
	]
	not input.unknown_keys["metadata_options"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Launch template allows IMDSv1"])}
}

deny contains res if {
	input.type == "aws_launch_template"
	vals := [v |
		c1 := input.attributes["metadata_options"]
		is_array(c1)
		some e2 in c1
		c3 := e2["http_tokens"]
		v := c3
		v != null
	]
	some v in vals
	is_string(v)
	not v in {"required"}
	res := {"msg": sprintf("%s: %s", [input.address, "Launch template allows IMDSv1"])}
}
