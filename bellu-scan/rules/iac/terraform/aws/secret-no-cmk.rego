# METADATA
# title: "Secret does not use a customer managed key"
# custom:
#   id: iac.aws.secret-no-cmk
#   severity: low
#   description: "Secret does not use a customer managed key. The secret uses the default service key."
#   resolution: "Set kms_key_id."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.aws.secret_no_cmk
import rego.v1

deny contains res if {
	input.type == "aws_secretsmanager_secret"
	vals := [v |
		c1 := input.attributes["kms_key_id"]
		v := c1
		v != null
	]
	not input.unknown_keys["kms_key_id"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Secret does not use a customer managed key"])}
}
