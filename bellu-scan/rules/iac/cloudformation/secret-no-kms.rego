# METADATA
# title: "Secrets Manager secret does not use a customer managed key"
# custom:
#   id: iac.cfn.secret-no-kms
#   severity: low
#   description: "Secrets Manager secret does not use a customer managed key. The default key gives no key policy control."
#   resolution: "Set KmsKeyId."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
package bellu.iac.cfn.secret_no_kms
import rego.v1

deny contains res if {
	input.type == "AWS::SecretsManager::Secret"
	vals := [v |
		c1 := input.attributes["KmsKeyId"]
		v := c1
		v != null
	]
	not input.unknown_keys["KmsKeyId"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Secrets Manager secret does not use a customer managed key"])}
}
