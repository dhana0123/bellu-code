# METADATA
# title: "S3 bucket encryption does not use a KMS key"
# custom:
#   id: iac.cfn.s3-encryption-not-kms
#   severity: low
#   description: "S3 bucket encryption does not use a KMS key. SSE-S3 keys give no per-key access control or audit trail."
#   resolution: "Use SSEAlgorithm aws:kms with a customer managed key."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
#   compliance: ["NIST-800-53:SC-12", "NIST-800-53:SC-28", "PCI-DSS:3.5", "SOC2:CC6.1"]
package bellu.iac.cfn.s3_encryption_not_kms
import rego.v1

deny contains res if {
	input.type == "AWS::S3::Bucket"
	vals := [v |
		c1 := input.attributes["BucketEncryption"]
		c2 := c1["ServerSideEncryptionConfiguration"]
		is_array(c2)
		some e3 in c2
		c4 := e3["ServerSideEncryptionByDefault"]
		c5 := c4["SSEAlgorithm"]
		v := c5
		v != null
	]
	some v in vals
	is_string(v)
	not v in {"aws:kms", "aws:kms:dsse"}
	res := {"msg": sprintf("%s: %s", [input.address, "S3 bucket encryption does not use a KMS key"])}
}
