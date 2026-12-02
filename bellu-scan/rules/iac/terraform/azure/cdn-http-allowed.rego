# METADATA
# title: "CDN endpoint allows plain HTTP"
# custom:
#   id: iac.azure.cdn-http-allowed
#   severity: medium
#   description: "CDN endpoint allows plain HTTP. Content can be fetched without TLS."
#   resolution: "Set is_http_allowed = false."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:SC-13", "NIST-800-53:SC-8", "PCI-DSS:4.2", "SOC2:CC6.7"]
package bellu.iac.azure.cdn_http_allowed
import rego.v1

deny contains res if {
	input.type == "azurerm_cdn_endpoint"
	vals := [v |
		c1 := input.attributes["is_http_allowed"]
		v := c1
		v != null
	]
	some v in vals
	v in {true}
	res := {"msg": sprintf("%s: %s", [input.address, "CDN endpoint allows plain HTTP"])}
}
