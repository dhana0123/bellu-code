# METADATA
# title: "OpenAPI OAuth 2.0 URL does not use HTTPS"
# custom:
#   id: iac.openapi.oauth-url-not-https
#   severity: high
#   description: "An OAuth 2.0 `authorizationUrl`, `tokenUrl` or `refreshUrl` starts with `http://`. Codes, tokens and client secrets cross the network in clear text."
#   resolution: "Use `https://` URLs."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [openapi]
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:IA-2", "NIST-800-53:IA-5", "NIST-800-53:SC-13", "NIST-800-53:SC-7", "NIST-800-53:SC-8", "PCI-DSS:1.3", "PCI-DSS:1.4", "PCI-DSS:4.2", "PCI-DSS:8.3", "SOC2:CC6.1", "SOC2:CC6.6", "SOC2:CC6.7"]
package bellu.iac.openapi.oauth_url_not_https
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
	x.s.type == "oauth2"
	some key in ["authorizationUrl", "tokenUrl", "refreshUrl"]
	u := x.s[key]
	is_string(u)
	startswith(lower(u), "http://")
	res := {
		"msg": sprintf("%s is not HTTPS", [key]),
		"path": array.concat(x.path, [key]),
	}
}

deny contains res if {
	some x in schemes
	x.s.type == "oauth2"
	some flow, f in object.get(x.s, "flows", {})
	some key in ["authorizationUrl", "tokenUrl", "refreshUrl"]
	u := f[key]
	is_string(u)
	startswith(lower(u), "http://")
	res := {
		"msg": sprintf("%s is not HTTPS", [key]),
		"path": array.concat(x.path, ["flows", flow, key]),
	}
}
