# METADATA
# title: "OpenAPI API key travels in the query string"
# custom:
#   id: iac.openapi.apikey-in-query
#   severity: medium
#   description: "An `apiKey` security scheme sends the key in the query string. URLs are kept in browser history, proxy logs and server logs, so the key leaks."
#   resolution: "Send the key in a header (`in: header`)."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [openapi]
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "SOC2:CC6.6"]
package bellu.iac.openapi.apikey_in_query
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
	x.s.type == "apiKey"
	x.s.in == "query"
	res := {
		"msg": "an API key is sent in the query string",
		"path": array.concat(x.path, ["in"]),
	}
}
