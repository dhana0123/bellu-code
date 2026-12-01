# METADATA
# title: "S3 bucket has a public ACL"
# custom:
#   id: iac.aws.s3-public-acl
#   severity: high
#   description: "S3 bucket has a public ACL. A public ACL exposes bucket objects to the internet."
#   resolution: "Use the private ACL and grant access through policies."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.aws.s3_public_acl
import rego.v1

deny contains res if {
	input.type == "aws_s3_bucket"
	vals := [v |
		c1 := input.attributes["acl"]
		v := c1
		v != null
	]
	some v in vals
	v in {"public-read", "public-read-write", "authenticated-read"}
	res := {"msg": sprintf("%s: %s", [input.address, "S3 bucket has a public ACL"])}
}
