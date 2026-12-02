# METADATA
# title: "OpenAPI server URL uses plain HTTP"
# custom:
#   id: iac.openapi.http-server
#   severity: medium
#   description: "A server URL starts with `http://` (or a Swagger 2.0 `schemes` list has `http`). Requests and responses cross the network unencrypted."
#   resolution: "Use `https://` server URLs and list only `https` in `schemes`."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [openapi]
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:SC-13", "NIST-800-53:SC-7", "NIST-800-53:SC-8", "PCI-DSS:1.3", "PCI-DSS:1.4", "PCI-DSS:4.2", "SOC2:CC6.6", "SOC2:CC6.7"]
package bellu.iac.openapi.http_server
import rego.v1

deny contains res if {
	some i, s in object.get(input, "servers", [])
	is_string(s.url)
	startswith(lower(s.url), "http://")
	not regex.match(`^http://(localhost|127\.0\.0\.1|\[::1\])([:/]|$)`, lower(s.url))
	res := {
		"msg": sprintf("server %s uses HTTP", [s.url]),
		"path": ["servers", i, "url"],
	}
}

deny contains res if {
	some i, s in object.get(input, "schemes", [])
	lower(s) in {"http", "ws"}
	res := {
		"msg": "the API is offered over plain HTTP",
		"path": ["schemes", i],
	}
}
