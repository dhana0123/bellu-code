# METADATA
# title: "SQS queue is not encrypted"
# custom:
#   id: iac.aws.sqs-queue-unencrypted
#   severity: medium
#   description: "SQS queue is not encrypted. Messages are stored unencrypted."
#   resolution: "Set sqs_managed_sse_enabled = true or kms_master_key_id."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:SC-12", "NIST-800-53:SC-28", "PCI-DSS:3.5", "SOC2:CC6.1"]
package bellu.iac.aws.sqs_queue_unencrypted
import rego.v1

deny contains res if {
	input.type == "aws_sqs_queue"
	not input.unknown_keys.kms_master_key_id
	not input.unknown_keys.sqs_managed_sse_enabled
	not input.attributes.kms_master_key_id
	not input.attributes.sqs_managed_sse_enabled == true
	res := {"msg": sprintf("%s: SQS queue is not encrypted", [input.address])}
}
