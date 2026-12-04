# METADATA
# title: "App allows plain FTP"
# custom:
#   id: iac.azure.webapp-ftps-allowed
#   severity: medium
#   description: "App allows plain FTP. Credentials and files travel unencrypted."
#   resolution: "Set site_config.ftps_state = FtpsOnly or Disabled."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:SC-13", "NIST-800-53:SC-8", "PCI-DSS:4.2", "SOC2:CC6.7"]
package bellu.iac.azure.webapp_ftps_allowed
import rego.v1

deny contains res if {
	input.type in {"azurerm_linux_web_app", "azurerm_windows_web_app", "azurerm_linux_function_app", "azurerm_windows_function_app", "azurerm_app_service", "azurerm_function_app"}
	vals := [v |
		c1 := input.attributes["site_config"]
		is_array(c1)
		some e2 in c1
		c3 := e2["ftps_state"]
		v := c3
		v != null
	]
	some v in vals
	v in {"AllAllowed"}
	res := {"msg": sprintf("%s: %s", [input.address, "App allows plain FTP"])}
}
