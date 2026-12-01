# METADATA
# title: "Redis allows the non-TLS port (provider 3 attribute)"
# custom:
#   id: iac.azure.redis-non-ssl-port-legacy
#   severity: high
#   description: "Redis allows the non-TLS port (provider 3 attribute). Traffic can be read on the network."
#   resolution: "Set enable_non_ssl_port = false."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.azure.redis_non_ssl_port_legacy
import rego.v1

deny contains res if {
	input.type == "azurerm_redis_cache"
	vals := [v |
		c1 := input.attributes["enable_non_ssl_port"]
		v := c1
		v != null
	]
	some v in vals
	v in {true}
	res := {"msg": sprintf("%s: %s", [input.address, "Redis allows the non-TLS port (provider 3 attribute)"])}
}
