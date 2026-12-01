# METADATA
# title: "Cloud Function allows plain HTTP"
# custom:
#   id: iac.gcp.function-http-not-secure
#   severity: medium
#   description: "Cloud Function allows plain HTTP. Calls can be made without TLS."
#   resolution: "Set https_trigger_security_level = SECURE_ALWAYS."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.gcp.function_http_not_secure
import rego.v1

deny contains res if {
	input.type == "google_cloudfunctions_function"
	vals := [v |
		c1 := input.attributes["https_trigger_security_level"]
		v := c1
		v != null
	]
	some v in vals
	v in {"SECURE_OPTIONAL"}
	res := {"msg": sprintf("%s: %s", [input.address, "Cloud Function allows plain HTTP"])}
}
