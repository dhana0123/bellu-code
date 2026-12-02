# METADATA
# title: "SageMaker notebook grants root access"
# custom:
#   id: iac.aws.sagemaker-notebook-root
#   severity: medium
#   description: "SageMaker notebook grants root access. Users can change the notebook host."
#   resolution: "Set root_access = Disabled."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AC-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.aws.sagemaker_notebook_root
import rego.v1

deny contains res if {
	input.type == "aws_sagemaker_notebook_instance"
	vals := [v |
		c1 := input.attributes["root_access"]
		v := c1
		v != null
	]
	some v in vals
	v in {"Enabled"}
	res := {"msg": sprintf("%s: %s", [input.address, "SageMaker notebook grants root access"])}
}
