# METADATA
# title: "Redis allows TLS older than 1.2"
# custom:
#   id: iac.azure.redis-old-tls
#   severity: medium
#   description: "Redis allows TLS older than 1.2. Old protocol versions have known weaknesses."
#   resolution: "Set minimum_tls_version = 1.2."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:SC-13", "NIST-800-53:SC-8", "PCI-DSS:4.2", "SOC2:CC6.7"]
package bellu.iac.azure.redis_old_tls
import rego.v1

deny contains res if {
	input.type == "azurerm_redis_cache"
	vals := [v |
		c1 := input.attributes["minimum_tls_version"]
		v := c1
		v != null
	]
	some v in vals
	is_string(v)
	not v in {"1.2"}
	res := {"msg": sprintf("%s: %s", [input.address, "Redis allows TLS older than 1.2"])}
}
