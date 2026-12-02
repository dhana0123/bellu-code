# METADATA
# title: "S3 bucket has no default encryption"
# custom:
#   id: iac.cfn.s3-no-default-encryption
#   severity: high
#   description: "S3 bucket has no default encryption. Objects written without an encryption header are stored unencrypted."
#   resolution: "Add a BucketEncryption property."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
#   compliance: ["CIS:AWS-2.1.1"]
package bellu.iac.cfn.s3_no_default_encryption
import rego.v1

deny contains res if {
	input.type == "AWS::S3::Bucket"
	vals := [v |
		c1 := input.attributes["BucketEncryption"]
		v := c1
		v != null
	]
	not input.unknown_keys["BucketEncryption"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "S3 bucket has no default encryption"])}
}
