# METADATA
# title: "IAM group policy allows all actions"
# custom:
#   id: iac.aws.iam-group-policy-allow-all-actions
#   severity: high
#   description: "IAM group policy allows all actions. A policy that allows every action grants full control of the account."
#   resolution: "Grant only the actions the principal needs."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.aws.iam_group_policy_allow_all_actions
import rego.v1

deny contains res if {
	input.type == "aws_iam_group_policy"
	vals := [v |
		c1 := input.attributes["policy"]
		v := c1
		v != null
	]
	some v in vals
	is_string(v)
	regex.match(`"Effect"\s*:\s*"Allow"[^}]*"Action"\s*:\s*"\*"`, v)
	res := {"msg": sprintf("%s: %s", [input.address, "IAM group policy allows all actions"])}
}
