# METADATA
# title: "EBS volume does not use a customer managed key"
# custom:
#   id: iac.cfn.ebs-volume-no-cmk
#   severity: low
#   description: "EBS volume does not use a customer managed key. The default key gives no key policy control or audit trail."
#   resolution: "Set KmsKeyId to a customer managed key."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
#   compliance: ["NIST-800-53:SC-12", "NIST-800-53:SC-28", "PCI-DSS:3.5", "SOC2:CC6.1"]
package bellu.iac.cfn.ebs_volume_no_cmk
import rego.v1

deny contains res if {
	input.type == "AWS::EC2::Volume"
	vals := [v |
		c1 := input.attributes["KmsKeyId"]
		v := c1
		v != null
	]
	not input.unknown_keys["KmsKeyId"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "EBS volume does not use a customer managed key"])}
}
