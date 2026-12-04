# METADATA
# title: "App does not use HTTP/2"
# custom:
#   id: iac.azure.webapp-no-http2
#   severity: low
#   description: "App does not use HTTP/2. HTTP/2 improves performance and limits some attacks."
#   resolution: "Set site_config.http2_enabled = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:CM-6", "NIST-800-53:CM-7", "NIST-800-53:SC-13", "NIST-800-53:SC-8", "PCI-DSS:2.2", "PCI-DSS:4.2", "SOC2:CC6.7", "SOC2:CC7.1"]
package bellu.iac.azure.webapp_no_http2
import rego.v1

deny contains res if {
	input.type in {"azurerm_linux_web_app", "azurerm_windows_web_app", "azurerm_linux_function_app", "azurerm_windows_function_app", "azurerm_app_service", "azurerm_function_app"}
	vals := [v |
		c1 := input.attributes["site_config"]
		is_array(c1)
		some e2 in c1
		c3 := e2["http2_enabled"]
		v := c3
		v != null
	]
	not input.unknown_keys["site_config"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "App does not use HTTP/2"])}
}

deny contains res if {
	input.type in {"azurerm_linux_web_app", "azurerm_windows_web_app", "azurerm_linux_function_app", "azurerm_windows_function_app", "azurerm_app_service", "azurerm_function_app"}
	vals := [v |
		c1 := input.attributes["site_config"]
		is_array(c1)
		some e2 in c1
		c3 := e2["http2_enabled"]
		v := c3
		v != null
	]
	not input.unknown_keys["site_config"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "App does not use HTTP/2"])}
}
