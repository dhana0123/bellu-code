# METADATA
# title: "Storage account is reachable from the public network"
# custom:
#   id: iac.azure.storage-public-network
#   severity: medium
#   description: "Storage account is reachable from the public network. The account accepts traffic from the internet."
#   resolution: "Set public_network_access_enabled = false."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.azure.storage_public_network
import rego.v1

deny contains res if {
	input.type == "azurerm_storage_account"
	vals := [v |
		c1 := input.attributes["public_network_access_enabled"]
		v := c1
		v != null
	]
	some v in vals
	v in {true}
	res := {"msg": sprintf("%s: %s", [input.address, "Storage account is reachable from the public network"])}
}
