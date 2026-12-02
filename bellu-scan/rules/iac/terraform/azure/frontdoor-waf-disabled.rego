# METADATA
# title: "Front Door WAF policy is disabled"
# custom:
#   id: iac.azure.frontdoor-waf-disabled
#   severity: medium
#   description: "Front Door WAF policy is disabled. Requests are not filtered."
#   resolution: "Set enabled = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:CM-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "SOC2:CC7.1"]
package bellu.iac.azure.frontdoor_waf_disabled
import rego.v1

deny contains res if {
	input.type == "azurerm_frontdoor_firewall_policy"
	vals := [v |
		c1 := input.attributes["enabled"]
		v := c1
		v != null
	]
	some v in vals
	v in {false}
	res := {"msg": sprintf("%s: %s", [input.address, "Front Door WAF policy is disabled"])}
}
