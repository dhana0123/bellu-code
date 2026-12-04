# METADATA
# title: "S3 bucket has no default encryption"
# custom:
#   id: iac.aws.s3-no-default-encryption
#   severity: high
#   description: "S3 bucket has no default encryption. Objects written without an encryption header are stored unencrypted."
#   resolution: "Add a server_side_encryption_configuration block."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["CIS:AWS-2.1.1"]
package bellu.iac.aws.s3_no_default_encryption
import rego.v1

deny contains res if {
	input.type == "aws_s3_bucket"
	vals := [v |
		c1 := input.attributes["server_side_encryption_configuration"]
		is_array(c1)
		some e2 in c1
		v := e2
		v != null
	]
	not input.unknown_keys["server_side_encryption_configuration"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "S3 bucket has no default encryption"])}
}
