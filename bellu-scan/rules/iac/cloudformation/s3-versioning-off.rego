# METADATA
# title: "S3 bucket versioning is not enabled"
# custom:
#   id: iac.cfn.s3-versioning-off
#   severity: low
#   description: "S3 bucket versioning is not enabled. Without versioning, overwritten or deleted objects cannot be recovered."
#   resolution: "Set VersioningConfiguration.Status to Enabled."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
#   compliance: ["NIST-800-53:CP-10", "NIST-800-53:CP-9", "SOC2:A1.2"]
package bellu.iac.cfn.s3_versioning_off
import rego.v1

deny contains res if {
	input.type == "AWS::S3::Bucket"
	vals := [v |
		c1 := input.attributes["VersioningConfiguration"]
		c2 := c1["Status"]
		v := c2
		v != null
	]
	not input.unknown_keys["VersioningConfiguration"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "S3 bucket versioning is not enabled"])}
}

deny contains res if {
	input.type == "AWS::S3::Bucket"
	vals := [v |
		c1 := input.attributes["VersioningConfiguration"]
		c2 := c1["Status"]
		v := c2
		v != null
	]
	some v in vals
	is_string(v)
	not v in {"Enabled"}
	res := {"msg": sprintf("%s: %s", [input.address, "S3 bucket versioning is not enabled"])}
}
