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
