# METADATA
# title: "Kinesis stream is not encrypted with KMS"
# custom:
#   id: iac.aws.kinesis-stream-unencrypted
#   severity: medium
#   description: "Kinesis stream is not encrypted with KMS. Records are stored without a key you control."
#   resolution: "Set encryption_type = KMS."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:SC-12", "NIST-800-53:SC-28", "PCI-DSS:3.5", "SOC2:CC6.1"]
package bellu.iac.aws.kinesis_stream_unencrypted
import rego.v1

deny contains res if {
	input.type == "aws_kinesis_stream"
	vals := [v |
		c1 := input.attributes["encryption_type"]
		v := c1
		v != null
	]
	not input.unknown_keys["encryption_type"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Kinesis stream is not encrypted with KMS"])}
}

deny contains res if {
	input.type == "aws_kinesis_stream"
	vals := [v |
		c1 := input.attributes["encryption_type"]
		v := c1
		v != null
	]
	some v in vals
	is_string(v)
	not v in {"KMS"}
	res := {"msg": sprintf("%s: %s", [input.address, "Kinesis stream is not encrypted with KMS"])}
}
