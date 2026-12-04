# METADATA
# title: "App is not HTTPS only"
# custom:
#   id: iac.azure.webapp-https-only-off
#   severity: high
#   description: "App is not HTTPS only. Requests can be sent without TLS."
#   resolution: "Set https_only = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:SC-13", "NIST-800-53:SC-8", "PCI-DSS:4.2", "SOC2:CC6.7"]
package bellu.iac.azure.webapp_https_only_off
import rego.v1

deny contains res if {
	input.type in {"azurerm_linux_web_app", "azurerm_windows_web_app", "azurerm_linux_function_app", "azurerm_windows_function_app", "azurerm_app_service", "azurerm_function_app"}
	vals := [v |
		c1 := input.attributes["https_only"]
		v := c1
		v != null
	]
	not input.unknown_keys["https_only"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "App is not HTTPS only"])}
}

deny contains res if {
	input.type in {"azurerm_linux_web_app", "azurerm_windows_web_app", "azurerm_linux_function_app", "azurerm_windows_function_app", "azurerm_app_service", "azurerm_function_app"}
	vals := [v |
		c1 := input.attributes["https_only"]
		v := c1
		v != null
	]
	not input.unknown_keys["https_only"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "App is not HTTPS only"])}
}
