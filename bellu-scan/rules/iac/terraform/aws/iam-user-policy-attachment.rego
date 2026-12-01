# METADATA
# title: "Managed policy is attached directly to a user"
# custom:
#   id: iac.aws.iam-user-policy-attachment
#   severity: low
#   description: "Managed policy is attached directly to a user. User-level policies are hard to review."
#   resolution: "Attach policies to groups or roles."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.aws.iam_user_policy_attachment
import rego.v1

deny contains res if {
	input.type == "aws_iam_user_policy_attachment"
	res := {"msg": sprintf("%s: %s", [input.address, "Managed policy is attached directly to a user"])}
}
