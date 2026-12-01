# METADATA
# title: "SageMaker notebook grants root access"
# custom:
#   id: iac.cfn.sagemaker-notebook-root-access
#   severity: medium
#   description: "SageMaker notebook grants root access. Users can change the notebook host."
#   resolution: "Set RootAccess to Disabled."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
package bellu.iac.cfn.sagemaker_notebook_root_access
import rego.v1

deny contains res if {
	input.type == "AWS::SageMaker::NotebookInstance"
	vals := [v |
		c1 := input.attributes["RootAccess"]
		v := c1
		v != null
	]
	some v in vals
	v in {"Enabled"}
	res := {"msg": sprintf("%s: %s", [input.address, "SageMaker notebook grants root access"])}
}
