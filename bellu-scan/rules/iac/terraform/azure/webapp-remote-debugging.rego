# METADATA
# title: "App has remote debugging enabled"
# custom:
#   id: iac.azure.webapp-remote-debugging
#   severity: medium
#   description: "App has remote debugging enabled. A debugger port is exposed."
#   resolution: "Set site_config.remote_debugging_enabled = false."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AC-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.azure.webapp_remote_debugging
import rego.v1

deny contains res if {
	input.type in {"azurerm_linux_web_app", "azurerm_windows_web_app", "azurerm_linux_function_app", "azurerm_windows_function_app", "azurerm_app_service", "azurerm_function_app"}
	vals := [v |
		c1 := input.attributes["site_config"]
		is_array(c1)
		some e2 in c1
		c3 := e2["remote_debugging_enabled"]
		v := c3
		v != null
	]
	some v in vals
	v in {true}
	res := {"msg": sprintf("%s: %s", [input.address, "App has remote debugging enabled"])}
}
