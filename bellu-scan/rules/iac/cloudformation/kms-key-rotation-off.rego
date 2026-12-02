# METADATA
# title: "KMS key rotation is not enabled"
# custom:
#   id: iac.cfn.kms-key-rotation-off
#   severity: medium
#   description: "KMS key rotation is not enabled. A long-lived key increases exposure after a compromise."
#   resolution: "Set EnableKeyRotation to true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
#   compliance: ["CIS:AWS-3.8", "NIST-800-53:CP-10", "NIST-800-53:CP-9", "NIST-800-53:IA-2", "NIST-800-53:IA-5", "PCI-DSS:8.3", "SOC2:A1.2", "SOC2:CC6.1"]
package bellu.iac.cfn.kms_key_rotation_off
import rego.v1

deny contains res if {
	input.type == "AWS::KMS::Key"
	vals := [v |
		c1 := input.attributes["EnableKeyRotation"]
		v := c1
		v != null
	]
	not input.unknown_keys["EnableKeyRotation"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "KMS key rotation is not enabled"])}
}

deny contains res if {
	input.type == "AWS::KMS::Key"
	vals := [v |
		c1 := input.attributes["EnableKeyRotation"]
		v := c1
		v != null
	]
	not input.unknown_keys["EnableKeyRotation"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "KMS key rotation is not enabled"])}
}
