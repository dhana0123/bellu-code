# METADATA
# title: "Redis authentication is disabled"
# custom:
#   id: iac.azure.redis-no-authentication
#   severity: high
#   description: "Redis authentication is disabled. Anyone who can connect can read data."
#   resolution: "Remove enable_authentication = false."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:IA-2", "NIST-800-53:IA-5", "PCI-DSS:8.3", "SOC2:CC6.1"]
package bellu.iac.azure.redis_no_authentication
import rego.v1

deny contains res if {
	input.type == "azurerm_redis_cache"
	vals := [v |
		c1 := input.attributes["redis_configuration"]
		is_array(c1)
		some e2 in c1
		c3 := e2["enable_authentication"]
		v := c3
		v != null
	]
	some v in vals
	v in {false}
	res := {"msg": sprintf("%s: %s", [input.address, "Redis authentication is disabled"])}
}
