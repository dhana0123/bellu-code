# METADATA
# title: "S3 public access block does not set block_public_policy"
# custom:
#   id: iac.aws.s3-block-public-policy-off
#   severity: high
#   description: "S3 public access block does not set block_public_policy. Without this setting public ACLs or policies can expose the bucket."
#   resolution: "Set block_public_policy = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["CIS:AWS-2.1.5", "NIST-800-53:AC-4", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "SOC2:CC6.6"]
package bellu.iac.aws.s3_block_public_policy_off
import rego.v1

deny contains res if {
	input.type == "aws_s3_bucket_public_access_block"
	vals := [v |
		c1 := input.attributes["block_public_policy"]
		v := c1
		v != null
	]
	not input.unknown_keys["block_public_policy"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "S3 public access block does not set block_public_policy"])}
}

deny contains res if {
	input.type == "aws_s3_bucket_public_access_block"
	vals := [v |
		c1 := input.attributes["block_public_policy"]
		v := c1
		v != null
	]
	not input.unknown_keys["block_public_policy"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "S3 public access block does not set block_public_policy"])}
}
