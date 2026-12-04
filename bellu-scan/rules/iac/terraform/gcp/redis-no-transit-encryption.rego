# METADATA
# title: "Memorystore has no in-transit encryption"
# custom:
#   id: iac.gcp.redis-no-transit-encryption
#   severity: medium
#   description: "Memorystore has no in-transit encryption. Traffic can be read on the network."
#   resolution: "Set transit_encryption_mode = SERVER_AUTHENTICATION."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:SC-13", "NIST-800-53:SC-8", "PCI-DSS:4.2", "SOC2:CC6.7"]
package bellu.iac.gcp.redis_no_transit_encryption
import rego.v1

deny contains res if {
	input.type == "google_redis_instance"
	vals := [v |
		c1 := input.attributes["transit_encryption_mode"]
		v := c1
		v != null
	]
	not input.unknown_keys["transit_encryption_mode"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Memorystore has no in-transit encryption"])}
}

deny contains res if {
	input.type == "google_redis_instance"
	vals := [v |
		c1 := input.attributes["transit_encryption_mode"]
		v := c1
		v != null
	]
	some v in vals
	is_string(v)
	not v in {"SERVER_AUTHENTICATION"}
	res := {"msg": sprintf("%s: %s", [input.address, "Memorystore has no in-transit encryption"])}
}
