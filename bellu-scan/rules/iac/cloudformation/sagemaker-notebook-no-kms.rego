# METADATA
# title: "SageMaker notebook volume is not encrypted with KMS"
# custom:
#   id: iac.cfn.sagemaker-notebook-no-kms
#   severity: low
#   description: "SageMaker notebook volume is not encrypted with KMS. The attached volume uses the default key."
#   resolution: "Set KmsKeyId."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
#   compliance: ["NIST-800-53:SC-12", "NIST-800-53:SC-28", "PCI-DSS:3.5", "SOC2:CC6.1"]
package bellu.iac.cfn.sagemaker_notebook_no_kms
import rego.v1

deny contains res if {
	input.type == "AWS::SageMaker::NotebookInstance"
	vals := [v |
		c1 := input.attributes["KmsKeyId"]
		v := c1
		v != null
	]
	not input.unknown_keys["KmsKeyId"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "SageMaker notebook volume is not encrypted with KMS"])}
}
