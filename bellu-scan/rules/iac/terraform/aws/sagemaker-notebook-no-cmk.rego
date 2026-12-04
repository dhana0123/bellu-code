# METADATA
# title: "SageMaker notebook volume has no customer managed key"
# custom:
#   id: iac.aws.sagemaker-notebook-no-cmk
#   severity: medium
#   description: "SageMaker notebook volume has no customer managed key. The volume uses a service key."
#   resolution: "Set kms_key_id."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:SC-12", "NIST-800-53:SC-28", "PCI-DSS:3.5", "SOC2:CC6.1"]
package bellu.iac.aws.sagemaker_notebook_no_cmk
import rego.v1

deny contains res if {
	input.type == "aws_sagemaker_notebook_instance"
	vals := [v |
		c1 := input.attributes["kms_key_id"]
		v := c1
		v != null
	]
	not input.unknown_keys["kms_key_id"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "SageMaker notebook volume has no customer managed key"])}
}
