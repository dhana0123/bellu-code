# METADATA
# title: "ElastiCache group has no in-transit encryption"
# custom:
#   id: iac.aws.elasticache-no-transit-encryption
#   severity: high
#   description: "ElastiCache group has no in-transit encryption. Cache traffic can be read on the network."
#   resolution: "Set transit_encryption_enabled = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:SC-13", "NIST-800-53:SC-8", "PCI-DSS:4.2", "SOC2:CC6.7"]
package bellu.iac.aws.elasticache_no_transit_encryption
import rego.v1

deny contains res if {
	input.type == "aws_elasticache_replication_group"
	vals := [v |
		c1 := input.attributes["transit_encryption_enabled"]
		v := c1
		v != null
	]
	not input.unknown_keys["transit_encryption_enabled"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "ElastiCache group has no in-transit encryption"])}
}

deny contains res if {
	input.type == "aws_elasticache_replication_group"
	vals := [v |
		c1 := input.attributes["transit_encryption_enabled"]
		v := c1
		v != null
	]
	not input.unknown_keys["transit_encryption_enabled"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "ElastiCache group has no in-transit encryption"])}
}
