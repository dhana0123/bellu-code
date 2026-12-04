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
#   compliance: ["NIST-800-53:AC-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3"]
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
