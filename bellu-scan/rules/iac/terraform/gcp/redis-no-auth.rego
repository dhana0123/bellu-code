# METADATA
# title: "Memorystore has no authentication"
# custom:
#   id: iac.gcp.redis-no-auth
#   severity: medium
#   description: "Memorystore has no authentication. Anyone who can connect can read data."
#   resolution: "Set auth_enabled = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:IA-2", "NIST-800-53:IA-5", "PCI-DSS:8.3", "SOC2:CC6.1"]
package bellu.iac.gcp.redis_no_auth
import rego.v1

deny contains res if {
	input.type == "google_redis_instance"
	vals := [v |
		c1 := input.attributes["auth_enabled"]
		v := c1
		v != null
	]
	not input.unknown_keys["auth_enabled"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Memorystore has no authentication"])}
}

deny contains res if {
	input.type == "google_redis_instance"
	vals := [v |
		c1 := input.attributes["auth_enabled"]
		v := c1
		v != null
	]
	not input.unknown_keys["auth_enabled"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "Memorystore has no authentication"])}
}
