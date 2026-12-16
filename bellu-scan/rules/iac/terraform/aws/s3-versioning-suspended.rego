# METADATA
# title: "S3 bucket versioning is suspended or disabled"
# custom:
#   id: iac.aws.s3-versioning-suspended
#   severity: low
#   description: "S3 bucket versioning is suspended or disabled. Suspended versioning stops protecting new object versions."
#   resolution: "Set the versioning status to Enabled."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:CP-10", "NIST-800-53:CP-9", "SOC2:A1.2"]
package bellu.iac.aws.s3_versioning_suspended
import rego.v1

deny contains res if {
	input.type == "aws_s3_bucket_versioning"
	vals := [v |
		c1 := input.attributes["versioning_configuration"]
		is_array(c1)
		some e2 in c1
		c3 := e2["status"]
		v := c3
		v != null
	]
	some v in vals
	is_string(v)
	not v in {"Enabled"}
	res := {"msg": sprintf("%s: %s", [input.address, "S3 bucket versioning is suspended or disabled"])}
}
