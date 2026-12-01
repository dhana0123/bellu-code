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
