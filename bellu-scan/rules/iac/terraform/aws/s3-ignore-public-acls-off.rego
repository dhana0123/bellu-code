# METADATA
# title: "S3 public access block does not set ignore_public_acls"
# custom:
#   id: iac.aws.s3-ignore-public-acls-off
#   severity: high
#   description: "S3 public access block does not set ignore_public_acls. Without this setting public ACLs or policies can expose the bucket."
#   resolution: "Set ignore_public_acls = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.aws.s3_ignore_public_acls_off
import rego.v1

deny contains res if {
	input.type == "aws_s3_bucket_public_access_block"
	vals := [v |
		c1 := input.attributes["ignore_public_acls"]
		v := c1
		v != null
	]
	not input.unknown_keys["ignore_public_acls"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "S3 public access block does not set ignore_public_acls"])}
}

deny contains res if {
	input.type == "aws_s3_bucket_public_access_block"
	vals := [v |
		c1 := input.attributes["ignore_public_acls"]
		v := c1
		v != null
	]
	not input.unknown_keys["ignore_public_acls"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "S3 public access block does not set ignore_public_acls"])}
}
