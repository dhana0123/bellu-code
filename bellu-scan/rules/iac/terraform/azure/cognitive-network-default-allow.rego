# METADATA
# title: "Cognitive account network rules allow by default"
# custom:
#   id: iac.azure.cognitive-network-default-allow
#   severity: low
#   description: "Cognitive account network rules allow by default. Traffic from any network is accepted."
#   resolution: "Set network_acls.default_action = Deny."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "SOC2:CC6.6"]
package bellu.iac.azure.cognitive_network_default_allow
import rego.v1

deny contains res if {
	input.type == "azurerm_cognitive_account"
	vals := [v |
		c1 := input.attributes["network_acls"]
		is_array(c1)
		some e2 in c1
		c3 := e2["default_action"]
		v := c3
		v != null
	]
	some v in vals
	v in {"Allow"}
	res := {"msg": sprintf("%s: %s", [input.address, "Cognitive account network rules allow by default"])}
}
