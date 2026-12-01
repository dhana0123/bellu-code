# METADATA
# title: "Event Grid is reachable from the public network"
# custom:
#   id: iac.azure.eventgrid-public-network
#   severity: low
#   description: "Event Grid is reachable from the public network. The endpoint accepts traffic from the internet."
#   resolution: "Set public_network_access_enabled = false."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.azure.eventgrid_public_network
import rego.v1

deny contains res if {
	input.type in {"azurerm_eventgrid_topic", "azurerm_eventgrid_domain"}
	vals := [v |
		c1 := input.attributes["public_network_access_enabled"]
		v := c1
		v != null
	]
	not input.unknown_keys["public_network_access_enabled"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Event Grid is reachable from the public network"])}
}

deny contains res if {
	input.type in {"azurerm_eventgrid_topic", "azurerm_eventgrid_domain"}
	vals := [v |
		c1 := input.attributes["public_network_access_enabled"]
		v := c1
		v != null
	]
	not input.unknown_keys["public_network_access_enabled"]
	some v in vals
	not v in {false, "false", "FALSE", "False"}
	res := {"msg": sprintf("%s: %s", [input.address, "Event Grid is reachable from the public network"])}
}
