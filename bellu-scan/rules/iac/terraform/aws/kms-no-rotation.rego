# METADATA
# title: "KMS key rotation is off"
# custom:
#   id: iac.aws.kms-no-rotation
#   severity: medium
#   description: "KMS key rotation is off. Long-lived key material raises the impact of a leak."
#   resolution: "Set enable_key_rotation = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["CIS:AWS-3.8", "NIST-800-53:IA-2", "NIST-800-53:IA-5", "PCI-DSS:8.3", "SOC2:CC6.1"]
package bellu.iac.aws.kms_no_rotation
import rego.v1

deny contains res if {
	input.type == "aws_kms_key"
	vals := [v |
		c1 := input.attributes["enable_key_rotation"]
		v := c1
		v != null
	]
	not input.unknown_keys["enable_key_rotation"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "KMS key rotation is off"])}
}

deny contains res if {
	input.type == "aws_kms_key"
	vals := [v |
		c1 := input.attributes["enable_key_rotation"]
		v := c1
		v != null
	]
	not input.unknown_keys["enable_key_rotation"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "KMS key rotation is off"])}
}
