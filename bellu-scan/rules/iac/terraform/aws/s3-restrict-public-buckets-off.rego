# METADATA
# title: "S3 public access block does not set restrict_public_buckets"
# custom:
#   id: iac.aws.s3-restrict-public-buckets-off
#   severity: high
#   description: "S3 public access block does not set restrict_public_buckets. Without this setting public ACLs or policies can expose the bucket."
#   resolution: "Set restrict_public_buckets = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["CIS:AWS-2.1.5", "NIST-800-53:AC-4", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "SOC2:CC6.6"]
package bellu.iac.aws.s3_restrict_public_buckets_off
import rego.v1

deny contains res if {
	input.type == "aws_s3_bucket_public_access_block"
	vals := [v |
		c1 := input.attributes["restrict_public_buckets"]
		v := c1
		v != null
	]
	not input.unknown_keys["restrict_public_buckets"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "S3 public access block does not set restrict_public_buckets"])}
}

deny contains res if {
	input.type == "aws_s3_bucket_public_access_block"
	vals := [v |
		c1 := input.attributes["restrict_public_buckets"]
		v := c1
		v != null
	]
	not input.unknown_keys["restrict_public_buckets"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "S3 public access block does not set restrict_public_buckets"])}
}
