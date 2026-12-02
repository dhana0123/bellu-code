# METADATA
# title: "S3 bucket has no access logging"
# custom:
#   id: iac.cfn.s3-no-access-logging
#   severity: low
#   description: "S3 bucket has no access logging. Without access logs, requests to the bucket cannot be audited."
#   resolution: "Add a LoggingConfiguration with a destination bucket."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
#   compliance: ["CIS:AWS-3.6", "NIST-800-53:AU-12", "NIST-800-53:AU-2", "PCI-DSS:10.2", "SOC2:CC7.2"]
package bellu.iac.cfn.s3_no_access_logging
import rego.v1

deny contains res if {
	input.type == "AWS::S3::Bucket"
	vals := [v |
		c1 := input.attributes["LoggingConfiguration"]
		v := c1
		v != null
	]
	not input.unknown_keys["LoggingConfiguration"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "S3 bucket has no access logging"])}
}
