# METADATA
# title: "S3 public access block does not set BlockPublicAcls"
# custom:
#   id: iac.cfn.s3-block-public-acls-off
#   severity: high
#   description: "S3 public access block does not set BlockPublicAcls. Without this setting public ACLs or policies can expose the bucket."
#   resolution: "Set PublicAccessBlockConfiguration.BlockPublicAcls to true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
#   compliance: ["CIS:AWS-2.1.5", "NIST-800-53:AC-3", "NIST-800-53:AC-4", "NIST-800-53:AC-6", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3", "SOC2:CC6.6"]
package bellu.iac.cfn.s3_block_public_acls_off
import rego.v1

deny contains res if {
	input.type == "AWS::S3::Bucket"
	vals := [v |
		c1 := input.attributes["PublicAccessBlockConfiguration"]
		c2 := c1["BlockPublicAcls"]
		v := c2
		v != null
	]
	not input.unknown_keys["PublicAccessBlockConfiguration"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "S3 public access block does not set BlockPublicAcls"])}
}

deny contains res if {
	input.type == "AWS::S3::Bucket"
	vals := [v |
		c1 := input.attributes["PublicAccessBlockConfiguration"]
		c2 := c1["BlockPublicAcls"]
		v := c2
		v != null
	]
	not input.unknown_keys["PublicAccessBlockConfiguration"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "S3 public access block does not set BlockPublicAcls"])}
}
