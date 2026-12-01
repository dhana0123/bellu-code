# METADATA
# title: "ECR repository allows mutable tags"
# custom:
#   id: iac.cfn.ecr-mutable-tags
#   severity: medium
#   description: "ECR repository allows mutable tags. A tag can be moved to different content."
#   resolution: "Set ImageTagMutability to IMMUTABLE."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
package bellu.iac.cfn.ecr_mutable_tags
import rego.v1

deny contains res if {
	input.type == "AWS::ECR::Repository"
	vals := [v |
		c1 := input.attributes["ImageTagMutability"]
		v := c1
		v != null
	]
	some v in vals
	is_string(v)
	not v in {"IMMUTABLE"}
	res := {"msg": sprintf("%s: %s", [input.address, "ECR repository allows mutable tags"])}
}
