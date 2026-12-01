# METADATA
# title: "Managed disk allows access from all networks"
# custom:
#   id: iac.azure.disk-public-access
#   severity: medium
#   description: "Managed disk allows access from all networks. The disk can be exported over the internet."
#   resolution: "Set network_access_policy = DenyAll or AllowPrivate."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.azure.disk_public_access
import rego.v1

deny contains res if {
	input.type == "azurerm_managed_disk"
	vals := [v |
		c1 := input.attributes["network_access_policy"]
		v := c1
		v != null
	]
	some v in vals
	v in {"AllowAll"}
	res := {"msg": sprintf("%s: %s", [input.address, "Managed disk allows access from all networks"])}
}
