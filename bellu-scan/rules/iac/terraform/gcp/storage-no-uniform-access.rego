# METADATA
# title: "Bucket does not use uniform access control"
# custom:
#   id: iac.gcp.storage-no-uniform-access
#   severity: medium
#   description: "Bucket does not use uniform access control. Object ACLs make access harder to review."
#   resolution: "Set uniform_bucket_level_access = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.gcp.storage_no_uniform_access
import rego.v1

deny contains res if {
	input.type == "google_storage_bucket"
	vals := [v |
		c1 := input.attributes["uniform_bucket_level_access"]
		v := c1
		v != null
	]
	not input.unknown_keys["uniform_bucket_level_access"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Bucket does not use uniform access control"])}
}

deny contains res if {
	input.type == "google_storage_bucket"
	vals := [v |
		c1 := input.attributes["uniform_bucket_level_access"]
		v := c1
		v != null
	]
	not input.unknown_keys["uniform_bucket_level_access"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "Bucket does not use uniform access control"])}
}
