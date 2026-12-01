# METADATA
# title: "S3 public access block does not set BlockPublicPolicy"
# custom:
#   id: iac.cfn.s3-block-public-policy-off
#   severity: high
#   description: "S3 public access block does not set BlockPublicPolicy. Without this setting public ACLs or policies can expose the bucket."
#   resolution: "Set PublicAccessBlockConfiguration.BlockPublicPolicy to true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
package bellu.iac.cfn.s3_block_public_policy_off
import rego.v1

deny contains res if {
	input.type == "AWS::S3::Bucket"
	vals := [v |
		c1 := input.attributes["PublicAccessBlockConfiguration"]
		c2 := c1["BlockPublicPolicy"]
		v := c2
		v != null
	]
	not input.unknown_keys["PublicAccessBlockConfiguration"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "S3 public access block does not set BlockPublicPolicy"])}
}

deny contains res if {
	input.type == "AWS::S3::Bucket"
	vals := [v |
		c1 := input.attributes["PublicAccessBlockConfiguration"]
		c2 := c1["BlockPublicPolicy"]
		v := c2
		v != null
	]
	not input.unknown_keys["PublicAccessBlockConfiguration"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "S3 public access block does not set BlockPublicPolicy"])}
}
