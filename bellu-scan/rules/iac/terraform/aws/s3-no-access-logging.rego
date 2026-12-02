# METADATA
# title: "S3 bucket has no access logging"
# custom:
#   id: iac.aws.s3-no-access-logging
#   severity: low
#   description: "S3 bucket has no access logging. Without access logs, requests to the bucket cannot be audited."
#   resolution: "Add a logging block that names a target bucket."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["CIS:AWS-3.6", "NIST-800-53:AU-12", "NIST-800-53:AU-2", "PCI-DSS:10.2", "SOC2:CC7.2"]
package bellu.iac.aws.s3_no_access_logging
import rego.v1

deny contains res if {
	input.type == "aws_s3_bucket"
	vals := [v |
		c1 := input.attributes["logging"]
		is_array(c1)
		some e2 in c1
		v := e2
		v != null
	]
	not input.unknown_keys["logging"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "S3 bucket has no access logging"])}
}
