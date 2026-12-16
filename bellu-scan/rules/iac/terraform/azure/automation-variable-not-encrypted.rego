# METADATA
# title: "Automation variable is not encrypted"
# custom:
#   id: iac.azure.automation-variable-not-encrypted
#   severity: medium
#   description: "Automation variable is not encrypted. The value is stored in plain text."
#   resolution: "Set encrypted = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:SC-12", "NIST-800-53:SC-28", "PCI-DSS:3.5", "SOC2:CC6.1"]
package bellu.iac.azure.automation_variable_not_encrypted
import rego.v1

deny contains res if {
	input.type in {"azurerm_automation_variable_string", "azurerm_automation_variable_int", "azurerm_automation_variable_bool", "azurerm_automation_variable_datetime"}
	vals := [v |
		c1 := input.attributes["encrypted"]
		v := c1
		v != null
	]
	not input.unknown_keys["encrypted"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Automation variable is not encrypted"])}
}

deny contains res if {
	input.type in {"azurerm_automation_variable_string", "azurerm_automation_variable_int", "azurerm_automation_variable_bool", "azurerm_automation_variable_datetime"}
	vals := [v |
		c1 := input.attributes["encrypted"]
		v := c1
		v != null
	]
	not input.unknown_keys["encrypted"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "Automation variable is not encrypted"])}
}
