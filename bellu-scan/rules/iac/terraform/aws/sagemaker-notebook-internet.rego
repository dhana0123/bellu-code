# METADATA
# title: "SageMaker notebook has direct internet access"
# custom:
#   id: iac.aws.sagemaker-notebook-internet
#   severity: high
#   description: "SageMaker notebook has direct internet access. Notebook traffic bypasses VPC controls."
#   resolution: "Set direct_internet_access = Disabled."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "SOC2:CC6.6"]
package bellu.iac.aws.sagemaker_notebook_internet
import rego.v1

deny contains res if {
	input.type == "aws_sagemaker_notebook_instance"
	vals := [v |
		c1 := input.attributes["direct_internet_access"]
		v := c1
		v != null
	]
	some v in vals
	v in {"Enabled"}
	res := {"msg": sprintf("%s: %s", [input.address, "SageMaker notebook has direct internet access"])}
}
