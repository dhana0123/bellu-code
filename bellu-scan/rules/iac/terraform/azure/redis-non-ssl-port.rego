# METADATA
# title: "Redis allows the non-TLS port"
# custom:
#   id: iac.azure.redis-non-ssl-port
#   severity: high
#   description: "Redis allows the non-TLS port. Traffic can be read on the network."
#   resolution: "Set non_ssl_port_enabled = false."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.azure.redis_non_ssl_port
import rego.v1

deny contains res if {
	input.type == "azurerm_redis_cache"
	vals := [v |
		c1 := input.attributes["non_ssl_port_enabled"]
		v := c1
		v != null
	]
	some v in vals
	v in {true}
	res := {"msg": sprintf("%s: %s", [input.address, "Redis allows the non-TLS port"])}
}
