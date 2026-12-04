# METADATA
# title: "S3 public access block does not set RestrictPublicBuckets"
# custom:
#   id: iac.cfn.s3-restrict-public-buckets-off
#   severity: high
#   description: "S3 public access block does not set RestrictPublicBuckets. Without this setting public ACLs or policies can expose the bucket."
#   resolution: "Set PublicAccessBlockConfiguration.RestrictPublicBuckets to true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
#   compliance: ["CIS:AWS-2.1.5", "NIST-800-53:AC-4", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "SOC2:CC6.6"]
package bellu.iac.cfn.s3_restrict_public_buckets_off
import rego.v1

deny contains res if {
	input.type == "AWS::S3::Bucket"
	vals := [v |
		c1 := input.attributes["PublicAccessBlockConfiguration"]
		c2 := c1["RestrictPublicBuckets"]
		v := c2
		v != null
	]
	not input.unknown_keys["PublicAccessBlockConfiguration"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "S3 public access block does not set RestrictPublicBuckets"])}
}

deny contains res if {
	input.type == "AWS::S3::Bucket"
	vals := [v |
		c1 := input.attributes["PublicAccessBlockConfiguration"]
		c2 := c1["RestrictPublicBuckets"]
		v := c2
		v != null
	]
	not input.unknown_keys["PublicAccessBlockConfiguration"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "S3 public access block does not set RestrictPublicBuckets"])}
}
