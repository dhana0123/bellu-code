# METADATA
# title: "IAM policy allows actions on every resource"
# custom:
#   id: iac.cfn.iam-policy-allows-all-resources
#   severity: medium
#   description: "IAM policy allows actions on every resource. A statement with Resource * applies its actions to all resources of the account."
#   resolution: "List the resource ARNs the actions need."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
package bellu.iac.cfn.iam_policy_allows_all_resources
import rego.v1

deny contains res if {
	input.type in {"AWS::IAM::Policy", "AWS::IAM::ManagedPolicy"}
	not input.unknown_keys["PolicyDocument"]
	some st in input.attributes.PolicyDocument.Statement
	st.Effect == "Allow"
	st.Resource in {"*", ["*"]}
	not st.Action in {"logs:CreateLogStream", "logs:PutLogEvents"}
	res := {"msg": sprintf("%s: %s", [input.address, "IAM policy allows actions on every resource"])}
}
