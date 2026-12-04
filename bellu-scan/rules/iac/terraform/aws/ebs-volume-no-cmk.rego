# METADATA
# title: "EBS volume does not use a customer managed key"
# custom:
#   id: iac.aws.ebs-volume-no-cmk
#   severity: low
#   description: "EBS volume does not use a customer managed key. A customer managed key gives control over key access and rotation."
#   resolution: "Set kms_key_id."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:SC-12", "NIST-800-53:SC-28", "PCI-DSS:3.5", "SOC2:CC6.1"]
package bellu.iac.aws.ebs_volume_no_cmk
import rego.v1

deny contains res if {
	input.type == "aws_ebs_volume"
	vals := [v |
		c1 := input.attributes["kms_key_id"]
		v := c1
		v != null
	]
	not input.unknown_keys["kms_key_id"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "EBS volume does not use a customer managed key"])}
}
