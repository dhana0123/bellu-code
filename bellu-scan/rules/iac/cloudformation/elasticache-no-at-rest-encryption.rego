# METADATA
# title: "ElastiCache replication group is not encrypted at rest"
# custom:
#   id: iac.cfn.elasticache-no-at-rest-encryption
#   severity: high
#   description: "ElastiCache replication group is not encrypted at rest. Unencrypted cache data is exposed on disk and in backups."
#   resolution: "Set AtRestEncryptionEnabled to true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
package bellu.iac.cfn.elasticache_no_at_rest_encryption
import rego.v1

deny contains res if {
	input.type == "AWS::ElastiCache::ReplicationGroup"
	vals := [v |
		c1 := input.attributes["AtRestEncryptionEnabled"]
		v := c1
		v != null
	]
	not input.unknown_keys["AtRestEncryptionEnabled"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "ElastiCache replication group is not encrypted at rest"])}
}

deny contains res if {
	input.type == "AWS::ElastiCache::ReplicationGroup"
	vals := [v |
		c1 := input.attributes["AtRestEncryptionEnabled"]
		v := c1
		v != null
	]
	not input.unknown_keys["AtRestEncryptionEnabled"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "ElastiCache replication group is not encrypted at rest"])}
}
