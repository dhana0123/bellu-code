# METADATA
# title: "S3 bucket policy allows a wildcard principal"
# custom:
#   id: iac.cfn.s3-policy-wildcard-principal
#   severity: high
#   description: "S3 bucket policy allows a wildcard principal. A wildcard principal lets any AWS account, or anyone, use the bucket."
#   resolution: "Name the accounts or roles that need access."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
package bellu.iac.cfn.s3_policy_wildcard_principal
import rego.v1

deny contains res if {
	input.type == "AWS::S3::BucketPolicy"
	not input.unknown_keys["PolicyDocument"]
	some st in input.attributes.PolicyDocument.Statement
	st.Effect == "Allow"
	st.Principal in {"*", {"AWS": "*"}}
	res := {"msg": sprintf("%s: %s", [input.address, "S3 bucket policy allows a wildcard principal"])}
}
