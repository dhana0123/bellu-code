# METADATA
# title: "App has no managed identity"
# custom:
#   id: iac.azure.webapp-no-identity
#   severity: low
#   description: "App has no managed identity. The app must keep credentials to reach other services."
#   resolution: "Add an identity block."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:IA-2", "NIST-800-53:IA-5", "PCI-DSS:8.3", "SOC2:CC6.1"]
package bellu.iac.azure.webapp_no_identity
import rego.v1

deny contains res if {
	input.type in {"azurerm_linux_web_app", "azurerm_windows_web_app", "azurerm_linux_function_app", "azurerm_windows_function_app", "azurerm_app_service", "azurerm_function_app"}
	vals := [v |
		c1 := input.attributes["identity"]
		is_array(c1)
		some e2 in c1
		v := e2
		v != null
	]
	not input.unknown_keys["identity"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "App has no managed identity"])}
}
