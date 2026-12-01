# METADATA
# title: "Container registry admin user is enabled"
# custom:
#   id: iac.azure.acr-admin-enabled
#   severity: medium
#   description: "Container registry admin user is enabled. A shared admin credential cannot be traced to a person."
#   resolution: "Set admin_enabled = false."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.azure.acr_admin_enabled
import rego.v1

deny contains res if {
	input.type == "azurerm_container_registry"
	vals := [v |
		c1 := input.attributes["admin_enabled"]
		v := c1
		v != null
	]
	some v in vals
	v in {true}
	res := {"msg": sprintf("%s: %s", [input.address, "Container registry admin user is enabled"])}
}
