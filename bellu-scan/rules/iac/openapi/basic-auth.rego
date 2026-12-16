# METADATA
# title: "OpenAPI uses HTTP basic authentication"
# custom:
#   id: iac.openapi.basic-auth
#   severity: medium
#   description: "A security scheme uses HTTP Basic. The client sends the user name and password with every request, and the password is only encoded, not protected."
#   resolution: "Use a token scheme (`bearer`, OAuth 2.0 or OpenID Connect) with short-lived tokens."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [openapi]
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:IA-2", "NIST-800-53:IA-5", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "PCI-DSS:8.3", "SOC2:CC6.1", "SOC2:CC6.6"]
package bellu.iac.openapi.basic_auth
import rego.v1

schemes contains {"path": ["components", "securitySchemes", n], "s": s} if {
	some n, s in input.components.securitySchemes
	is_object(s)
}

schemes contains {"path": ["securityDefinitions", n], "s": s} if {
	some n, s in input.securityDefinitions
	is_object(s)
}

deny contains res if {
	some x in schemes
	basic(x.s)
	res := {
		"msg": "the API uses basic authentication",
		"path": x.path,
	}
}

basic(s) if {
	s.type == "http"
	is_string(s.scheme)
	lower(s.scheme) == "basic"
}

basic(s) if s.type == "basic"
