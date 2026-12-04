# METADATA
# title: "Search service allows key authentication"
# custom:
#   id: iac.azure.search-key-auth
#   severity: low
#   description: "Search service allows key authentication. API keys are long-lived shared secrets."
#   resolution: "Set local_authentication_enabled = false."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:IA-2", "NIST-800-53:IA-5", "PCI-DSS:8.3", "SOC2:CC6.1"]
package bellu.iac.azure.search_key_auth
import rego.v1

deny contains res if {
	input.type == "azurerm_search_service"
	vals := [v |
		c1 := input.attributes["local_authentication_enabled"]
		v := c1
		v != null
	]
	some v in vals
	v in {true}
	res := {"msg": sprintf("%s: %s", [input.address, "Search service allows key authentication"])}
}
