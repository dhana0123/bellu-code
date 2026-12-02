# METADATA
# title: "IAM policy is attached directly to a user"
# custom:
#   id: iac.aws.iam-user-inline-policy
#   severity: low
#   description: "IAM policy is attached directly to a user. User-level policies are hard to review."
#   resolution: "Attach policies to groups or roles."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AC-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.aws.iam_user_inline_policy
import rego.v1

deny contains res if {
	input.type == "aws_iam_user_policy"
	res := {"msg": sprintf("%s: %s", [input.address, "IAM policy is attached directly to a user"])}
}
