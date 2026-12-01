# METADATA
# title: "Bucket ACL grants access to everyone"
# custom:
#   id: iac.gcp.storage-bucket-acl-public
#   severity: high
#   description: "Bucket ACL grants access to everyone. Objects become public."
#   resolution: "Name specific entities."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.gcp.storage_bucket_acl_public
import rego.v1

deny contains res if {
	input.type == "google_storage_bucket_access_control"
	vals := [v |
		c1 := input.attributes["entity"]
		v := c1
		v != null
	]
	some v in vals
	v in {"allUsers", "allAuthenticatedUsers"}
	res := {"msg": sprintf("%s: %s", [input.address, "Bucket ACL grants access to everyone"])}
}
