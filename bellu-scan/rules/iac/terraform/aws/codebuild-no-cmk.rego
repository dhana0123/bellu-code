# METADATA
# title: "CodeBuild project has no customer managed key"
# custom:
#   id: iac.aws.codebuild-no-cmk
#   severity: low
#   description: "CodeBuild project has no customer managed key. Artifacts use a service key."
#   resolution: "Set encryption_key."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:SC-12", "NIST-800-53:SC-28", "PCI-DSS:3.5", "SOC2:CC6.1"]
package bellu.iac.aws.codebuild_no_cmk
import rego.v1

deny contains res if {
	input.type == "aws_codebuild_project"
	vals := [v |
		c1 := input.attributes["encryption_key"]
		v := c1
		v != null
	]
	not input.unknown_keys["encryption_key"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "CodeBuild project has no customer managed key"])}
}
