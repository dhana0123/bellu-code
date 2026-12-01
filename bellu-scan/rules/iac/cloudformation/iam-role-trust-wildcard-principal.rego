# METADATA
# title: "IAM role trust policy allows a wildcard principal"
# custom:
#   id: iac.cfn.iam-role-trust-wildcard-principal
#   severity: high
#   description: "IAM role trust policy allows a wildcard principal. A trust policy with Principal * lets any account assume the role."
#   resolution: "Name the accounts or services that may assume the role."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
package bellu.iac.cfn.iam_role_trust_wildcard_principal
import rego.v1

deny contains res if {
	input.type == "AWS::IAM::Role"
	not input.unknown_keys["AssumeRolePolicyDocument"]
	some st in input.attributes.AssumeRolePolicyDocument.Statement
	st.Effect == "Allow"
	st.Principal in {"*", {"AWS": "*"}}
	res := {"msg": sprintf("%s: %s", [input.address, "IAM role trust policy allows a wildcard principal"])}
}
