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
#   compliance: ["NIST-800-53:SC-13", "NIST-800-53:SC-8", "PCI-DSS:4.2", "SOC2:CC6.7"]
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
