# METADATA
# title: "Kinesis stream is not encrypted"
# custom:
#   id: iac.cfn.kinesis-stream-unencrypted
#   severity: medium
#   description: "Kinesis stream is not encrypted. Records are stored without server-side encryption."
#   resolution: "Add StreamEncryption with EncryptionType KMS."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
#   compliance: ["NIST-800-53:SC-12", "NIST-800-53:SC-28", "PCI-DSS:3.5", "SOC2:CC6.1"]
package bellu.iac.cfn.kinesis_stream_unencrypted
import rego.v1

deny contains res if {
	input.type == "AWS::Kinesis::Stream"
	vals := [v |
		c1 := input.attributes["StreamEncryption"]
		v := c1
		v != null
	]
	not input.unknown_keys["StreamEncryption"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Kinesis stream is not encrypted"])}
}
