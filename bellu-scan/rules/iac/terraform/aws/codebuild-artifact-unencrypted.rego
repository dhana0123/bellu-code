# METADATA
# title: "CodeBuild artifacts are not encrypted"
# custom:
#   id: iac.aws.codebuild-artifact-unencrypted
#   severity: medium
#   description: "CodeBuild artifacts are not encrypted. Build outputs are stored unencrypted."
#   resolution: "Set artifacts.encryption_disabled = false."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:SC-12", "NIST-800-53:SC-28", "PCI-DSS:3.5", "SOC2:CC6.1"]
package bellu.iac.aws.codebuild_artifact_unencrypted
import rego.v1

deny contains res if {
	input.type == "aws_codebuild_project"
	vals := [v |
		c1 := input.attributes["artifacts"]
		is_array(c1)
		some e2 in c1
		c3 := e2["encryption_disabled"]
		v := c3
		v != null
	]
	some v in vals
	v in {true}
	res := {"msg": sprintf("%s: %s", [input.address, "CodeBuild artifacts are not encrypted"])}
}
