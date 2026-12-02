# METADATA
# title: "SQS queue is not encrypted"
# custom:
#   id: iac.cfn.sqs-queue-unencrypted
#   severity: medium
#   description: "SQS queue is not encrypted. Messages are stored without server-side encryption."
#   resolution: "Set SqsManagedSseEnabled or KmsMasterKeyId."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
#   compliance: ["NIST-800-53:SC-12", "NIST-800-53:SC-28", "PCI-DSS:3.5", "SOC2:CC6.1"]
package bellu.iac.cfn.sqs_queue_unencrypted
import rego.v1

deny contains res if {
	input.type == "AWS::SQS::Queue"
	not input.unknown_keys["KmsMasterKeyId"]
	not input.unknown_keys["SqsManagedSseEnabled"]
	not input.attributes.KmsMasterKeyId
	input.attributes.SqsManagedSseEnabled != true
	res := {"msg": sprintf("%s: SQS queue is not encrypted", [input.address])}
}
