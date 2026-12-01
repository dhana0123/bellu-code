# METADATA
# title: "SQS queue policy allows a wildcard principal"
# custom:
#   id: iac.aws.sqs-policy-wildcard-principal
#   severity: high
#   description: "SQS queue policy allows a wildcard principal. A wildcard principal lets any AWS account, or anyone, use the resource."
#   resolution: "Name the accounts or roles that need access."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.aws.sqs_policy_wildcard_principal
import rego.v1

deny contains res if {
	input.type == "aws_sqs_queue_policy"
	vals := [v |
		c1 := input.attributes["policy"]
		v := c1
		v != null
	]
	some v in vals
	is_string(v)
	regex.match(`"Principal"\s*:\s*(\{\s*"AWS"\s*:\s*)?"\*"`, v)
	res := {"msg": sprintf("%s: %s", [input.address, "SQS queue policy allows a wildcard principal"])}
}
