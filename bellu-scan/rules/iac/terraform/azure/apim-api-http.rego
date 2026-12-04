# METADATA
# title: "API allows plain HTTP"
# custom:
#   id: iac.azure.apim-api-http
#   severity: medium
#   description: "API allows plain HTTP. Calls can be made without TLS."
#   resolution: "Use only the https protocol."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:SC-13", "NIST-800-53:SC-8", "PCI-DSS:4.2", "SOC2:CC6.7"]
package bellu.iac.azure.apim_api_http
import rego.v1

deny contains res if {
	input.type == "azurerm_api_management_api"
	vals := [v |
		c1 := input.attributes["protocols"]
		is_array(c1)
		some e2 in c1
		v := e2
		v != null
	]
	some v in vals
	v in {"http"}
	res := {"msg": sprintf("%s: %s", [input.address, "API allows plain HTTP"])}
}
