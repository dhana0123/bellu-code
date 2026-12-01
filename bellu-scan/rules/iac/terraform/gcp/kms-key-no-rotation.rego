# METADATA
# title: "KMS key has no rotation period"
# custom:
#   id: iac.gcp.kms-key-no-rotation
#   severity: medium
#   description: "KMS key has no rotation period. Long-lived key material raises the impact of a leak."
#   resolution: "Set rotation_period."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.gcp.kms_key_no_rotation
import rego.v1

deny contains res if {
	input.type == "google_kms_crypto_key"
	vals := [v |
		c1 := input.attributes["rotation_period"]
		v := c1
		v != null
	]
	not input.unknown_keys["rotation_period"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "KMS key has no rotation period"])}
}
