# METADATA
# title: "IAM policy allows every action"
# custom:
#   id: iac.cfn.iam-policy-allows-all-actions
#   severity: high
#   description: "IAM policy allows every action. A policy that allows every action grants full control of the account."
#   resolution: "Grant only the actions the principal needs."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
package bellu.iac.cfn.iam_policy_allows_all_actions
import rego.v1

deny contains res if {
	input.type in {"AWS::IAM::Policy", "AWS::IAM::ManagedPolicy"}
	not input.unknown_keys["PolicyDocument"]
	some st in input.attributes.PolicyDocument.Statement
	st.Effect == "Allow"
	st.Action in {"*", ["*"]}
	res := {"msg": sprintf("%s: %s", [input.address, "IAM policy allows every action"])}
}
