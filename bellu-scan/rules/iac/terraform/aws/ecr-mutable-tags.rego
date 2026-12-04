# METADATA
# title: "ECR image tags are mutable"
# custom:
#   id: iac.aws.ecr-mutable-tags
#   severity: medium
#   description: "ECR image tags are mutable. A tag can be moved to different content."
#   resolution: "Set image_tag_mutability = IMMUTABLE."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.aws.ecr_mutable_tags
import rego.v1

deny contains res if {
	input.type == "aws_ecr_repository"
	vals := [v |
		c1 := input.attributes["image_tag_mutability"]
		v := c1
		v != null
	]
	not input.unknown_keys["image_tag_mutability"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "ECR image tags are mutable"])}
}

deny contains res if {
	input.type == "aws_ecr_repository"
	vals := [v |
		c1 := input.attributes["image_tag_mutability"]
		v := c1
		v != null
	]
	some v in vals
	is_string(v)
	not v in {"IMMUTABLE"}
	res := {"msg": sprintf("%s: %s", [input.address, "ECR image tags are mutable"])}
}
