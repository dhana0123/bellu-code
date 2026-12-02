# METADATA
# title: "ElastiCache group has no auth token"
# custom:
#   id: iac.aws.elasticache-no-auth-token
#   severity: medium
#   description: "ElastiCache group has no auth token. Clients can connect without a password."
#   resolution: "Set auth_token."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:IA-2", "NIST-800-53:IA-5", "NIST-800-53:SC-13", "NIST-800-53:SC-8", "PCI-DSS:4.2", "PCI-DSS:8.3", "SOC2:CC6.1", "SOC2:CC6.7"]
package bellu.iac.aws.elasticache_no_auth_token
import rego.v1

deny contains res if {
	input.type == "aws_elasticache_replication_group"
	vals := [v |
		c1 := input.attributes["auth_token"]
		v := c1
		v != null
	]
	not input.unknown_keys["auth_token"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "ElastiCache group has no auth token"])}
}
