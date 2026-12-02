# METADATA
# title: "ElastiCache replication group has no in-transit encryption"
# custom:
#   id: iac.cfn.elasticache-no-transit-encryption
#   severity: high
#   description: "ElastiCache replication group has no in-transit encryption. Traffic to the cache can be read on the network."
#   resolution: "Set TransitEncryptionEnabled to true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
#   compliance: ["NIST-800-53:SC-13", "NIST-800-53:SC-8", "PCI-DSS:4.2", "SOC2:CC6.7"]
package bellu.iac.cfn.elasticache_no_transit_encryption
import rego.v1

deny contains res if {
	input.type == "AWS::ElastiCache::ReplicationGroup"
	vals := [v |
		c1 := input.attributes["TransitEncryptionEnabled"]
		v := c1
		v != null
	]
	not input.unknown_keys["TransitEncryptionEnabled"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "ElastiCache replication group has no in-transit encryption"])}
}

deny contains res if {
	input.type == "AWS::ElastiCache::ReplicationGroup"
	vals := [v |
		c1 := input.attributes["TransitEncryptionEnabled"]
		v := c1
		v != null
	]
	not input.unknown_keys["TransitEncryptionEnabled"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "ElastiCache replication group has no in-transit encryption"])}
}
