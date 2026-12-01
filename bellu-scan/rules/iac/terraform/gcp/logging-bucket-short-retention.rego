# METADATA
# title: "Log bucket keeps logs under a year"
# custom:
#   id: iac.gcp.logging-bucket-short-retention
#   severity: low
#   description: "Log bucket keeps logs under a year. Short retention limits investigations."
#   resolution: "Set retention_days to 365 or more."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.gcp.logging_bucket_short_retention
import rego.v1

deny contains res if {
	input.type == "google_logging_project_bucket_config"
	vals := [v |
		c1 := input.attributes["retention_days"]
		v := c1
		v != null
	]
	some v in vals
	is_number(v)
	v < 365
	res := {"msg": sprintf("%s: %s", [input.address, "Log bucket keeps logs under a year"])}
}
