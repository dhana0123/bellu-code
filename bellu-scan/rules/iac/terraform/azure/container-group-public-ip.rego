# METADATA
# title: "Container group has a public IP"
# custom:
#   id: iac.azure.container-group-public-ip
#   severity: medium
#   description: "Container group has a public IP. The containers are reachable from the internet."
#   resolution: "Set ip_address_type = Private."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.azure.container_group_public_ip
import rego.v1

deny contains res if {
	input.type == "azurerm_container_group"
	vals := [v |
		c1 := input.attributes["ip_address_type"]
		v := c1
		v != null
	]
	some v in vals
	v in {"Public"}
	res := {"msg": sprintf("%s: %s", [input.address, "Container group has a public IP"])}
}
