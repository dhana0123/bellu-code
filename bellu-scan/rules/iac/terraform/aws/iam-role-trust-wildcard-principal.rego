# METADATA
# title: "IAM role can be assumed by any principal"
# custom:
#   id: iac.aws.iam-role-trust-wildcard-principal
#   severity: high
#   description: "IAM role can be assumed by any principal. A wildcard principal lets any AWS account, or anyone, use the resource."
#   resolution: "Name the accounts or roles that need access."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.aws.iam_role_trust_wildcard_principal
import rego.v1

deny contains res if {
	input.type == "aws_iam_role"
	vals := [v |
		c1 := input.attributes["assume_role_policy"]
		v := c1
		v != null
	]
	some v in vals
	is_string(v)
	regex.match(`"Principal"\s*:\s*(\{\s*"AWS"\s*:\s*)?"\*"`, v)
	res := {"msg": sprintf("%s: %s", [input.address, "IAM role can be assumed by any principal"])}
}
