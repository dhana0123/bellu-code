# METADATA
# title: "Launch template allows IMDSv1"
# custom:
#   id: iac.cfn.launch-template-imds-v1-allowed
#   severity: medium
#   description: "Launch template allows IMDSv1. IMDSv1 requests can be forged through server-side request forgery."
#   resolution: "Set MetadataOptions.HttpTokens to required."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
#   compliance: ["NIST-800-53:CM-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "SOC2:CC7.1"]
package bellu.iac.cfn.launch_template_imds_v1_allowed
import rego.v1

deny contains res if {
	input.type == "AWS::EC2::LaunchTemplate"
	vals := [v |
		c1 := input.attributes["LaunchTemplateData"]
		c2 := c1["MetadataOptions"]
		c3 := c2["HttpTokens"]
		v := c3
		v != null
	]
	not input.unknown_keys["LaunchTemplateData"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Launch template allows IMDSv1"])}
}

deny contains res if {
	input.type == "AWS::EC2::LaunchTemplate"
	vals := [v |
		c1 := input.attributes["LaunchTemplateData"]
		c2 := c1["MetadataOptions"]
		c3 := c2["HttpTokens"]
		v := c3
		v != null
	]
	some v in vals
	is_string(v)
	not v in {"required"}
	res := {"msg": sprintf("%s: %s", [input.address, "Launch template allows IMDSv1"])}
}
