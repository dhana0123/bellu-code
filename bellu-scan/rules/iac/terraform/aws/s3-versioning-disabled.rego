# METADATA
# title: "S3 bucket versioning is not enabled"
# custom:
#   id: iac.aws.s3-versioning-disabled
#   severity: low
#   description: "S3 bucket versioning is not enabled. Without versioning, overwritten or deleted objects cannot be recovered."
#   resolution: "Add a versioning block with enabled = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:CM-6", "NIST-800-53:CM-7", "NIST-800-53:CP-10", "NIST-800-53:CP-9", "PCI-DSS:2.2", "SOC2:A1.2", "SOC2:CC7.1"]
package bellu.iac.aws.s3_versioning_disabled
import rego.v1

deny contains res if {
	input.type == "aws_s3_bucket"
	vals := [v |
		c1 := input.attributes["versioning"]
		is_array(c1)
		some e2 in c1
		c3 := e2["enabled"]
		v := c3
		v != null
	]
	not input.unknown_keys["versioning"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "S3 bucket versioning is not enabled"])}
}

deny contains res if {
	input.type == "aws_s3_bucket"
	vals := [v |
		c1 := input.attributes["versioning"]
		is_array(c1)
		some e2 in c1
		c3 := e2["enabled"]
		v := c3
		v != null
	]
	not input.unknown_keys["versioning"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "S3 bucket versioning is not enabled"])}
}
