# METADATA
# title: "Default object ACL grants access to everyone"
# custom:
#   id: iac.gcp.storage-default-object-acl-public
#   severity: high
#   description: "Default object ACL grants access to everyone. New objects become public."
#   resolution: "Name specific entities."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "SOC2:CC6.6"]
package bellu.iac.gcp.storage_default_object_acl_public
import rego.v1

deny contains res if {
	input.type == "google_storage_default_object_access_control"
	vals := [v |
		c1 := input.attributes["entity"]
		v := c1
		v != null
	]
	some v in vals
	v in {"allUsers", "allAuthenticatedUsers"}
	res := {"msg": sprintf("%s: %s", [input.address, "Default object ACL grants access to everyone"])}
}
