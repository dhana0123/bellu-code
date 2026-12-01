# METADATA
# title: "Storage network rules allow by default"
# custom:
#   id: iac.azure.storage-rules-default-allow
#   severity: high
#   description: "Storage network rules allow by default. Traffic from any network is accepted."
#   resolution: "Set default_action = Deny."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.azure.storage_rules_default_allow
import rego.v1

deny contains res if {
	input.type == "azurerm_storage_account_network_rules"
	vals := [v |
		c1 := input.attributes["default_action"]
		v := c1
		v != null
	]
	some v in vals
	v in {"Allow"}
	res := {"msg": sprintf("%s: %s", [input.address, "Storage network rules allow by default"])}
}
