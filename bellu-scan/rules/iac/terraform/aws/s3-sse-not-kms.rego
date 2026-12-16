# METADATA
# title: "S3 bucket encryption does not use a KMS key"
# custom:
#   id: iac.aws.s3-sse-not-kms
#   severity: low
#   description: "S3 bucket encryption does not use a KMS key. SSE-S3 keys give no per-key access control or audit trail."
#   resolution: "Use sse_algorithm aws:kms with a customer managed key."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:SC-12", "NIST-800-53:SC-28", "PCI-DSS:3.5", "SOC2:CC6.1"]
package bellu.iac.aws.s3_sse_not_kms
import rego.v1

deny contains res if {
	input.type == "aws_s3_bucket_server_side_encryption_configuration"
	vals := [v |
		c1 := input.attributes["rule"]
		is_array(c1)
		some e2 in c1
		c3 := e2["apply_server_side_encryption_by_default"]
		is_array(c3)
		some e4 in c3
		c5 := e4["sse_algorithm"]
		v := c5
		v != null
	]
	some v in vals
	is_string(v)
	not v in {"aws:kms", "aws:kms:dsse"}
	res := {"msg": sprintf("%s: %s", [input.address, "S3 bucket encryption does not use a KMS key"])}
}
