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
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "SOC2:CC6.6"]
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
