# METADATA
# title: "MSK cluster does not use a customer managed key"
# custom:
#   id: iac.aws.msk-no-cmk
#   severity: low
#   description: "MSK cluster does not use a customer managed key. Data at rest uses a service key."
#   resolution: "Set encryption_at_rest_kms_key_arn."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:SC-12", "NIST-800-53:SC-28", "PCI-DSS:3.5", "SOC2:CC6.1"]
package bellu.iac.aws.msk_no_cmk
import rego.v1

deny contains res if {
	input.type == "aws_msk_cluster"
	vals := [v |
		c1 := input.attributes["encryption_info"]
		is_array(c1)
		some e2 in c1
		c3 := e2["encryption_at_rest_kms_key_arn"]
		v := c3
		v != null
	]
	not input.unknown_keys["encryption_info"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "MSK cluster does not use a customer managed key"])}
}
