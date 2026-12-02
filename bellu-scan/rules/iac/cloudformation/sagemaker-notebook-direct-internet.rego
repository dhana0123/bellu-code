# METADATA
# title: "SageMaker notebook has direct internet access"
# custom:
#   id: iac.cfn.sagemaker-notebook-direct-internet
#   severity: medium
#   description: "SageMaker notebook has direct internet access. Internet access bypasses VPC controls."
#   resolution: "Set DirectInternetAccess to Disabled."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "SOC2:CC6.6"]
package bellu.iac.cfn.sagemaker_notebook_direct_internet
import rego.v1

deny contains res if {
	input.type == "AWS::SageMaker::NotebookInstance"
	vals := [v |
		c1 := input.attributes["DirectInternetAccess"]
		v := c1
		v != null
	]
	some v in vals
	v in {"Enabled"}
	res := {"msg": sprintf("%s: %s", [input.address, "SageMaker notebook has direct internet access"])}
}
