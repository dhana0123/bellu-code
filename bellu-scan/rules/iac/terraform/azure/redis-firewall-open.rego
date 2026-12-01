# METADATA
# title: "Redis firewall rule allows all addresses"
# custom:
#   id: iac.azure.redis-firewall-open
#   severity: high
#   description: "Redis firewall rule allows all addresses. The server is reachable from the whole internet."
#   resolution: "Restrict the start and end addresses to known ranges."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.azure.redis_firewall_open
import rego.v1

deny contains res if {
	input.type == "azurerm_redis_firewall_rule"
	input.attributes["start_ip_address"] in {"0.0.0.0"}
	vals := [v |
		c1 := input.attributes["end_ip_address"]
		v := c1
		v != null
	]
	some v in vals
	v in {"255.255.255.255"}
	res := {"msg": sprintf("%s: %s", [input.address, "Redis firewall rule allows all addresses"])}
}
