# METADATA
# title: "Application Gateway has no active WAF"
# custom:
#   id: iac.azure.appgw-waf-disabled
#   severity: medium
#   description: "Application Gateway has no active WAF. Requests are not filtered."
#   resolution: "Set waf_configuration.enabled = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:CM-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "SOC2:CC7.1"]
package bellu.iac.azure.appgw_waf_disabled
import rego.v1

deny contains res if {
	input.type == "azurerm_application_gateway"
	vals := [v |
		c1 := input.attributes["waf_configuration"]
		is_array(c1)
		some e2 in c1
		c3 := e2["enabled"]
		v := c3
		v != null
	]
	not input.unknown_keys["waf_configuration"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Application Gateway has no active WAF"])}
}

deny contains res if {
	input.type == "azurerm_application_gateway"
	vals := [v |
		c1 := input.attributes["waf_configuration"]
		is_array(c1)
		some e2 in c1
		c3 := e2["enabled"]
		v := c3
		v != null
	]
	not input.unknown_keys["waf_configuration"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "Application Gateway has no active WAF"])}
}
