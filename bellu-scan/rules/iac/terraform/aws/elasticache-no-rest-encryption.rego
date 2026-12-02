# METADATA
# title: "ElastiCache group has no encryption at rest"
# custom:
#   id: iac.aws.elasticache-no-rest-encryption
#   severity: high
#   description: "ElastiCache group has no encryption at rest. Unencrypted storage exposes data at rest."
#   resolution: "Set at_rest_encryption_enabled = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:SC-12", "NIST-800-53:SC-28", "PCI-DSS:3.5", "SOC2:CC6.1"]
package bellu.iac.aws.elasticache_no_rest_encryption
import rego.v1

deny contains res if {
	input.type == "aws_elasticache_replication_group"
	vals := [v |
		c1 := input.attributes["at_rest_encryption_enabled"]
		v := c1
		v != null
	]
	not input.unknown_keys["at_rest_encryption_enabled"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "ElastiCache group has no encryption at rest"])}
}

deny contains res if {
	input.type == "aws_elasticache_replication_group"
	vals := [v |
		c1 := input.attributes["at_rest_encryption_enabled"]
		v := c1
		v != null
	]
	not input.unknown_keys["at_rest_encryption_enabled"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "ElastiCache group has no encryption at rest"])}
}
