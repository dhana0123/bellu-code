# METADATA
# title: "S3 bucket ACL resource grants public access"
# custom:
#   id: iac.aws.s3-acl-resource-public
#   severity: high
#   description: "S3 bucket ACL resource grants public access. A public canned ACL exposes bucket objects."
#   resolution: "Set the ACL to private."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "SOC2:CC6.6"]
package bellu.iac.aws.s3_acl_resource_public
import rego.v1

deny contains res if {
	input.type == "aws_s3_bucket_acl"
	vals := [v |
		c1 := input.attributes["acl"]
		v := c1
		v != null
	]
	some v in vals
	v in {"public-read", "public-read-write", "authenticated-read"}
	res := {"msg": sprintf("%s: %s", [input.address, "S3 bucket ACL resource grants public access"])}
}
