# METADATA
# title: "CloudTrail logs are not encrypted with a KMS key"
# custom:
#   id: iac.cfn.cloudtrail-no-kms
#   severity: medium
#   description: "CloudTrail logs are not encrypted with a KMS key. Log files are encrypted with S3-managed keys only."
#   resolution: "Set KMSKeyId."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
#   compliance: ["CIS:AWS-3.7", "NIST-800-53:SC-12", "NIST-800-53:SC-28", "PCI-DSS:3.5", "SOC2:CC6.1"]
package bellu.iac.cfn.cloudtrail_no_kms
import rego.v1

deny contains res if {
	input.type == "AWS::CloudTrail::Trail"
	vals := [v |
		c1 := input.attributes["KMSKeyId"]
		v := c1
		v != null
	]
	not input.unknown_keys["KMSKeyId"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "CloudTrail logs are not encrypted with a KMS key"])}
}
